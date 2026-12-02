package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"nas-audiobook-hub/internal/db"
)

const (
	transcodeTimeout   = 2 * time.Minute
	defaultBitRateKbps = 96
)

// StreamOptions configures audio streaming and optional transcoding.
type StreamOptions struct {
	Format        string
	MaxBitRate    int
	DefaultFormat string
}

// ParseQualityParam translates quality presets or maxBitRate/format params into StreamOptions.
func ParseQualityParam(quality string, maxBitRate int, format string, defaultFmt string) StreamOptions {
	q := strings.ToLower(strings.TrimSpace(quality))
	fmtVal := strings.ToLower(strings.TrimSpace(format))
	br := maxBitRate

	switch q {
	case "", "original", "raw":
	case "64k", "64":
		br = 64
		if fmtVal == "" || fmtVal == "raw" || fmtVal == "original" {
			fmtVal = defaultFmt
		}
	case "96k", "96":
		br = 96
		if fmtVal == "" || fmtVal == "raw" || fmtVal == "original" {
			fmtVal = defaultFmt
		}
	case "128k", "128":
		br = 128
		if fmtVal == "" || fmtVal == "raw" || fmtVal == "original" {
			fmtVal = defaultFmt
		}
	default:
		trimmed := strings.TrimSuffix(q, "k")
		if parsed, err := strconv.Atoi(trimmed); err == nil && parsed > 0 {
			br = parsed
			if fmtVal == "" || fmtVal == "raw" || fmtVal == "original" {
				fmtVal = defaultFmt
			}
		}
	}

	if br > 0 {
		if br < 32 {
			br = 32
		} else if br > 320 {
			br = 320
		}
	}

	return StreamOptions{
		Format:        fmtVal,
		MaxBitRate:    br,
		DefaultFormat: defaultFmt,
	}
}

type transcodeTarget struct {
	format      string
	ext         string
	contentType string
	codecArgs   []string
}

func resolveTranscodeTarget(reqFmt string, defaultFmt string) transcodeTarget {
	f := strings.ToLower(strings.TrimSpace(reqFmt))
	if f == "" || f == "raw" || f == "original" {
		f = strings.ToLower(strings.TrimSpace(defaultFmt))
	}
	switch f {
	case "aac", "m4a":
		return transcodeTarget{
			format:      "m4a",
			ext:         ".m4a",
			contentType: "audio/mp4",
			codecArgs:   []string{"-c:a", "aac", "-movflags", "+faststart", "-f", "mp4"},
		}
	case "opus":
		return transcodeTarget{
			format:      "opus",
			ext:         ".ogg",
			contentType: "audio/ogg",
			codecArgs:   []string{"-c:a", "libopus", "-f", "ogg"},
		}
	default:
		return transcodeTarget{
			format:      "mp3",
			ext:         ".mp3",
			contentType: "audio/mpeg",
			codecArgs:   []string{"-c:a", "libmp3lame", "-write_xing", "1", "-f", "mp3"},
		}
	}
}

func isLosslessSuffix(suffix string) bool {
	switch strings.ToLower(strings.TrimPrefix(strings.TrimSpace(suffix), ".")) {
	case "flac", "wav", "alac", "aiff", "aif", "ape", "wv", "dsf", "dff", "wma":
		return true
	default:
		return false
	}
}

func effectiveEpisodeBitRate(ep *db.Episode, fileSize int64) int {
	if ep != nil && ep.BitRate > 0 {
		return ep.BitRate
	}
	if ep != nil && ep.Duration > 0 && fileSize > 0 {
		est := int((fileSize * 8) / 1000 / int64(ep.Duration))
		if est > 0 {
			return est
		}
	}
	return 0
}

func shouldTranscode(ep *db.Episode, info os.FileInfo, opts StreamOptions) bool {
	if ep == nil {
		return false
	}
	reqFmt := strings.ToLower(strings.TrimSpace(opts.Format))
	srcSuffix := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ep.Suffix), "."))
	if reqFmt != "" && reqFmt != "raw" && reqFmt != "original" {
		sameContainer := reqFmt == srcSuffix || (reqFmt == "m4a" && (srcSuffix == "aac" || srcSuffix == "m4b")) || (reqFmt == "aac" && srcSuffix == "m4a")
		if !sameContainer {
			if opts.MaxBitRate <= 0 {
				return true
			}
			if isLosslessSuffix(srcSuffix) {
				return true
			}
			eff := effectiveEpisodeBitRate(ep, info.Size())
			return eff == 0 || eff > opts.MaxBitRate+16
		}
	}

	if opts.MaxBitRate > 0 {
		if isLosslessSuffix(srcSuffix) {
			return true
		}
		eff := effectiveEpisodeBitRate(ep, info.Size())
		return eff == 0 || eff > opts.MaxBitRate+16
	}
	return false
}

// ServeAudioFile streams the episode audio, transcoding and caching to disk with Range support when needed.
func (m *Manager) ServeAudioFile(w http.ResponseWriter, r *http.Request, absPath string, ep *db.Episode, opts StreamOptions) {
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}

	if shouldTranscode(ep, info, opts) {
		if ffmpegPath, lookErr := exec.LookPath("ffmpeg"); lookErr == nil {
			br := opts.MaxBitRate
			if br <= 0 {
				br = defaultBitRateKbps
			}
			target := resolveTranscodeTarget(opts.Format, opts.DefaultFormat)
			cachePath, cacheInfo, tErr := m.getOrTranscode(r.Context(), ffmpegPath, absPath, info, target, br)
			if tErr == nil && cachePath != "" && cacheInfo != nil {
				f, openErr := os.Open(cachePath)
				if openErr == nil {
					defer f.Close()
					touchCacheFile(cachePath, cacheInfo.ModTime())
					w.Header().Set("Content-Type", target.contentType)
					w.Header().Set("Accept-Ranges", "bytes")
					w.Header().Set("Cache-Control", "private, max-age=604800")
					w.Header().Set("X-StoryHub-Transcoded", "1")
					w.Header().Set("X-StoryHub-BitRate", strconv.Itoa(br))
					baseName := strings.TrimSuffix(filepath.Base(absPath), filepath.Ext(absPath)) + target.ext
					http.ServeContent(w, r, baseName, cacheInfo.ModTime(), f)
					return
				}
			}
		}
	}

	m.serveOriginalAudio(w, r, absPath, info, ep)
}

func (m *Manager) serveOriginalAudio(w http.ResponseWriter, r *http.Request, absPath string, info os.FileInfo, ep *db.Episode) {
	f, err := os.Open(absPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	if ep != nil && ep.ContentType != "" {
		w.Header().Set("Content-Type", ep.ContentType)
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-StoryHub-Transcoded", "0")
	http.ServeContent(w, r, filepath.Base(absPath), info.ModTime(), f)
}

func (m *Manager) getOrTranscode(
	ctx context.Context,
	ffmpegPath string,
	absPath string,
	info os.FileInfo,
	target transcodeTarget,
	bitRate int,
) (string, os.FileInfo, error) {
	cacheDir := m.cfg.TranscodeCacheDir()
	if err := os.MkdirAll(cacheDir, 0o777); err != nil {
		return "", nil, err
	}

	keyInput := fmt.Sprintf("%s|%d|%d|%s|%d", absPath, info.Size(), info.ModTime().UnixNano(), target.format, bitRate)
	sum := sha256.Sum256([]byte(keyInput))
	cacheKey := hex.EncodeToString(sum[:12])
	cachePath := filepath.Join(cacheDir, cacheKey+target.ext)

	if st, err := os.Stat(cachePath); err == nil && st.Size() > 0 {
		return cachePath, st, nil
	}

	job := m.joinOrStartJob("tx:"+cacheKey, func() (string, error) {
		if st, err := os.Stat(cachePath); err == nil && st.Size() > 0 {
			return cachePath, nil
		}

		m.transcodeSem <- struct{}{}
		defer func() { <-m.transcodeSem }()

		if st, err := os.Stat(cachePath); err == nil && st.Size() > 0 {
			return cachePath, nil
		}

		tmpPath := filepath.Join(cacheDir, fmt.Sprintf("%s.tmp.%s%s", cacheKey, randomHexSuffix(), target.ext))
		defer func() {
			if _, statErr := os.Stat(tmpPath); statErr == nil {
				_ = os.Remove(tmpPath)
			}
		}()

		args := []string{"-y", "-v", "error", "-i", absPath, "-vn", "-b:a", fmt.Sprintf("%dk", bitRate)}
		args = append(args, target.codecArgs...)
		args = append(args, tmpPath)

		tCtx, cancel := context.WithTimeout(context.Background(), transcodeTimeout)
		defer cancel()
		cmd := exec.CommandContext(tCtx, ffmpegPath, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("ffmpeg transcode failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}

		st, err := os.Stat(tmpPath)
		if err != nil || st.Size() == 0 {
			return "", fmt.Errorf("ffmpeg produced empty output")
		}

		if err := os.Rename(tmpPath, cachePath); err != nil {
			return "", err
		}

		m.triggerEvictionAsync()
		return cachePath, nil
	})

	select {
	case <-job.done:
		if job.err != nil {
			return "", nil, job.err
		}
		st, err := os.Stat(job.path)
		if err != nil || st.Size() == 0 {
			return "", nil, fmt.Errorf("cached file unavailable: %v", err)
		}
		return job.path, st, nil
	case <-ctx.Done():
		return "", nil, ctx.Err()
	}
}
