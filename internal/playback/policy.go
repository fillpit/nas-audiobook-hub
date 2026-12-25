package playback

import (
	"math"
	"strings"
	"time"

	"nas-audiobook-hub/internal/db"
)

const (
	StaleToleranceMs     int64 = 2000
	MaxClientClockSkewMs int64 = 60000
	DefaultSessionTTL          = 24 * time.Hour

	minPlaybackSpeed = 0.5
	maxPlaybackSpeed = 3.5
)

// ResolveClientTimestampMs picks the primary client timestamp, falling back to legacy updatedAt when positive.
func ResolveClientTimestampMs(clientMs, fallbackUpdatedAt *int64) *int64 {
	if clientMs != nil {
		return clientMs
	}
	if fallbackUpdatedAt != nil && *fallbackUpdatedAt > 0 {
		return fallbackUpdatedAt
	}
	return nil
}

// EffectiveTimestampMs selects the authoritative timestamp in milliseconds for stale-write comparison.
func EffectiveTimestampMs(clientMs, updatedAtMs, updatedAtSec int64) int64 {
	if clientMs > 0 {
		return clientMs
	}
	if updatedAtMs > 0 {
		return updatedAtMs
	}
	return updatedAtSec * 1000
}

// ClampClientTimestampMs defaults missing client timestamps to nowMs and caps future clock skew.
func ClampClientTimestampMs(clientMs *int64, nowMs int64) int64 {
	if clientMs == nil || *clientMs <= 0 {
		return nowMs
	}
	if *clientMs > nowMs+MaxClientClockSkewMs {
		return nowMs + MaxClientClockSkewMs
	}
	return *clientMs
}

// IsStaleWrite reports whether an incoming client timestamp falls behind existingMs beyond StaleToleranceMs.
func IsStaleWrite(existingMs int64, clientMs *int64, force bool) bool {
	if force || clientMs == nil || *clientMs <= 0 || existingMs <= 0 {
		return false
	}
	return *clientMs+StaleToleranceMs < existingMs
}

func resolveEpisodeIndex(episodes []db.Episode, episodeID string) int {
	if episodeID == "" {
		return 0
	}
	for _, ep := range episodes {
		if ep.ID == episodeID {
			return ep.IndexNum
		}
	}
	return 0
}

// ComputeBookProgressTransition applies all audiobook playback progress rules as a pure transition.
func ComputeBookProgressTransition(in BookProgressInput, tx db.BookProgressTx, nowMs int64) (db.PlaybackProgress, bool, bool, error) {
	if tx.Existing != nil {
		existingMs := EffectiveTimestampMs(tx.Existing.ClientUpdatedAtMs, tx.Existing.UpdatedAtMs, tx.Existing.UpdatedAt)
		if IsStaleWrite(existingMs, in.ClientUpdatedAtMs, in.Force) {
			return *tx.Existing, false, true, nil
		}
	}

	p := db.PlaybackProgress{
		Username:      in.Username,
		BookID:        in.BookID,
		PlaybackSpeed: 1.0,
	}
	wasFinished := false
	if tx.Existing != nil {
		p = *tx.Existing
		wasFinished = tx.Existing.IsFinished
	}

	if in.PlaybackSpeed != nil && *in.PlaybackSpeed >= minPlaybackSpeed && *in.PlaybackSpeed <= maxPlaybackSpeed {
		p.PlaybackSpeed = *in.PlaybackSpeed
	}
	if p.PlaybackSpeed <= 0 {
		p.PlaybackSpeed = 1.0
	}

	hasPos := (in.EpisodeID != "" && in.EpisodePositionSec != nil) || in.TotalPositionSec != nil || in.EpisodeID != ""

	if in.EpisodeID != "" && in.EpisodePositionSec != nil {
		p.CurrentEpisodeID = in.EpisodeID
		p.EpisodePositionSec = math.Max(0, *in.EpisodePositionSec)
		ep, found, err := tx.LoadEpisode(in.EpisodeID)
		if err != nil {
			return db.PlaybackProgress{}, false, false, err
		}
		if !found {
			p.TotalPositionSec = p.EpisodePositionSec
			p.CurrentEpisodeIndex = 0
		} else {
			posForTotal := p.EpisodePositionSec
			if ep.Duration > 0 && posForTotal > float64(ep.Duration) {
				posForTotal = float64(ep.Duration)
			}
			p.TotalPositionSec = float64(ep.StartOffset) + posForTotal
			p.CurrentEpisodeIndex = ep.IndexNum
		}
	} else if in.TotalPositionSec != nil {
		eps, err := tx.LoadSpans()
		if err != nil {
			return db.PlaybackProgress{}, false, false, err
		}
		p.TotalPositionSec = math.Max(0, *in.TotalPositionSec)
		epID, epPos := db.ResolvePositionFromTotalSec(eps, p.TotalPositionSec)
		p.CurrentEpisodeID = epID
		p.EpisodePositionSec = epPos
		p.CurrentEpisodeIndex = resolveEpisodeIndex(eps, p.CurrentEpisodeID)
	} else if in.EpisodeID != "" {
		p.CurrentEpisodeID = in.EpisodeID
		p.EpisodePositionSec = 0
		ep, found, err := tx.LoadEpisode(in.EpisodeID)
		if err != nil {
			return db.PlaybackProgress{}, false, false, err
		}
		if !found {
			p.TotalPositionSec = 0
			p.CurrentEpisodeIndex = 0
		} else {
			p.TotalPositionSec = float64(ep.StartOffset)
			p.CurrentEpisodeIndex = ep.IndexNum
		}
	}

	if tx.BookTotalDuration > 0 {
		if p.TotalPositionSec > float64(tx.BookTotalDuration) {
			p.TotalPositionSec = float64(tx.BookTotalDuration)
		}
		p.ProgressRatio = math.Min(1.0, math.Max(0.0, p.TotalPositionSec/float64(tx.BookTotalDuration)))
	}

	if in.IsFinished != nil {
		p.IsFinished = *in.IsFinished
		if p.IsFinished {
			if !wasFinished {
				p.FinishCount++
			} else if p.FinishCount < 1 {
				p.FinishCount = 1
			}
			p.ProgressRatio = 1.0
			if tx.BookTotalDuration > 0 && p.TotalPositionSec == 0 {
				p.TotalPositionSec = float64(tx.BookTotalDuration)
				if p.CurrentEpisodeID == "" && tx.LastEpisode != nil {
					if lastEp, found, err := tx.LastEpisode(); err == nil && found {
						p.CurrentEpisodeID = lastEp.ID
						p.EpisodePositionSec = float64(lastEp.Duration)
						p.CurrentEpisodeIndex = lastEp.IndexNum
					}
				}
			}
		} else {
			if in.UndoFinish && wasFinished && p.FinishCount > 0 {
				p.FinishCount--
			}
			if !hasPos && p.ProgressRatio >= 1.0 {
				p.ProgressRatio = 0
				p.TotalPositionSec = 0
				p.EpisodePositionSec = 0
				if tx.FirstEpisode != nil {
					if firstEp, found, err := tx.FirstEpisode(); err == nil && found {
						p.CurrentEpisodeID = firstEp.ID
						p.CurrentEpisodeIndex = firstEp.IndexNum
					}
				}
			}
		}
	} else if wasFinished && hasPos {
		// Auto-clear sticky is_finished when re-listening at a non-end position.
		if tx.BookTotalDuration <= 0 || p.TotalPositionSec < math.Max(0, float64(tx.BookTotalDuration)-15) {
			p.IsFinished = false
			if p.FinishCount < 1 {
				p.FinishCount = 1
			}
		}
	}

	now := nowMs / 1000
	p.LastPlayedAt = now
	p.UpdatedAt = now
	p.UpdatedAtMs = nowMs
	p.ClientUpdatedAtMs = ClampClientTimestampMs(in.ClientUpdatedAtMs, nowMs)
	if dev := strings.TrimSpace(in.DeviceID); dev != "" {
		p.DeviceID = dev
	}

	return p, true, false, nil
}

// ComputeBookRelistenTransition resets a book to episode 1 @ 0s while preserving finishCount and valid speed.
func ComputeBookRelistenTransition(in RelistenInput, tx db.BookProgressTx, nowMs int64) (db.PlaybackProgress, error) {
	var firstEpID string
	var firstEpIdx int
	if tx.FirstEpisode != nil {
		firstEp, found, err := tx.FirstEpisode()
		if err != nil {
			return db.PlaybackProgress{}, err
		}
		if found {
			firstEpID = firstEp.ID
			firstEpIdx = firstEp.IndexNum
		}
	}

	finishCount := 0
	speed := 1.0
	if tx.Existing != nil {
		finishCount = tx.Existing.FinishCount
		if tx.Existing.IsFinished && finishCount < 1 {
			finishCount = 1
		}
		if tx.Existing.PlaybackSpeed >= minPlaybackSpeed && tx.Existing.PlaybackSpeed <= maxPlaybackSpeed {
			speed = tx.Existing.PlaybackSpeed
		}
	}

	now := nowMs / 1000
	return db.PlaybackProgress{
		Username:            in.Username,
		BookID:              in.BookID,
		CurrentEpisodeID:    firstEpID,
		CurrentEpisodeIndex: firstEpIdx,
		EpisodePositionSec:  0,
		TotalPositionSec:    0,
		ProgressRatio:       0,
		PlaybackSpeed:       speed,
		IsFinished:          false,
		FinishCount:         finishCount,
		LastPlayedAt:        now,
		UpdatedAt:           now,
		UpdatedAtMs:         nowMs,
		ClientUpdatedAtMs:   ClampClientTimestampMs(in.ClientUpdatedAtMs, nowMs),
		DeviceID:            strings.TrimSpace(in.DeviceID),
	}, nil
}

// ComputePodcastProgressTransition applies all podcast episode playback progress rules as a pure transition.
func ComputePodcastProgressTransition(in PodcastProgressInput, tx db.PodcastProgressTx, nowMs int64) (db.PodcastProgress, bool, bool) {
	if tx.Existing != nil {
		existingMs := EffectiveTimestampMs(tx.Existing.ClientUpdatedAtMs, tx.Existing.UpdatedAtMs, tx.Existing.UpdatedAt)
		if IsStaleWrite(existingMs, in.ClientUpdatedAtMs, in.Force) {
			return *tx.Existing, false, true
		}
	}

	p := db.PodcastProgress{
		Username:      in.Username,
		PodcastID:     tx.PodcastID,
		EpisodeID:     in.EpisodeID,
		PlaybackSpeed: 1.0,
	}
	if tx.Existing != nil {
		p = *tx.Existing
	}

	if in.PositionSec >= 0 {
		p.PositionSec = in.PositionSec
	}
	if in.DurationSec > 0 {
		p.DurationSec = in.DurationSec
	} else if p.DurationSec <= 0 && tx.EpisodeDuration > 0 {
		p.DurationSec = float64(tx.EpisodeDuration)
	}
	if in.PlaybackSpeed >= minPlaybackSpeed && in.PlaybackSpeed <= maxPlaybackSpeed {
		p.PlaybackSpeed = in.PlaybackSpeed
	}
	if p.PlaybackSpeed <= 0 {
		p.PlaybackSpeed = 1.0
	}

	if p.DurationSec > 0 {
		if p.PositionSec > p.DurationSec {
			p.PositionSec = p.DurationSec
		}
		p.ProgressRatio = math.Min(1.0, math.Max(0.0, p.PositionSec/p.DurationSec))
	}

	if in.IsFinished != nil {
		p.IsFinished = *in.IsFinished
		if p.IsFinished {
			p.ProgressRatio = 1.0
			if p.DurationSec > 0 && p.PositionSec == 0 {
				p.PositionSec = p.DurationSec
			}
		} else if in.PositionSec == 0 && p.ProgressRatio >= 1.0 {
			p.ProgressRatio = 0
			p.PositionSec = 0
		}
	} else if p.DurationSec > 30 && p.PositionSec >= p.DurationSec-10 {
		p.IsFinished = true
		p.ProgressRatio = 1.0
	}

	now := nowMs / 1000
	p.LastPlayedAt = now
	p.UpdatedAt = now
	p.UpdatedAtMs = nowMs
	p.ClientUpdatedAtMs = ClampClientTimestampMs(in.ClientUpdatedAtMs, nowMs)
	if dev := strings.TrimSpace(in.DeviceID); dev != "" {
		p.DeviceID = dev
	}

	return p, true, false
}

// ComputeListeningDeltaSec estimates real listened seconds from consecutive progress updates,
// normalizing by playback speed and ignoring large seeks.
func ComputeListeningDeltaSec(
	prevPos, nextPos, prevMs, nowMs float64,
	speed float64,
	isFirstRecord, force, undoFinish bool,
	explicitTimeListened *float64,
) int {
	if explicitTimeListened != nil && *explicitTimeListened > 0 {
		v := int(math.Round(*explicitTimeListened))
		if v < 1 {
			return 1
		}
		if v > 1800 {
			return 1800
		}
		return v
	}
	if undoFinish {
		return 0
	}
	deltaPos := nextPos - prevPos
	if deltaPos < 2 {
		return 0
	}
	effSpeed := speed
	if effSpeed < minPlaybackSpeed {
		effSpeed = 1.0
	}
	if isFirstRecord {
		if !force && nextPos > 0 && nextPos <= 60 {
			v := int(math.Round(nextPos))
			if v > 1800 {
				return 1800
			}
			return v
		}
		return 0
	}
	wallSec := (nowMs - prevMs) / 1000.0
	if wallSec <= 0 || wallSec > 3600 {
		return 0
	}
	maxAllowedDelta := wallSec*math.Max(1.0, effSpeed) + 15.0
	if deltaPos > maxAllowedDelta {
		return 0
	}
	est := math.Min(wallSec, deltaPos/effSpeed)
	v := int(math.Round(est))
	if v < 1 {
		return 0
	}
	if v > 1800 {
		return 1800
	}
	return v
}
