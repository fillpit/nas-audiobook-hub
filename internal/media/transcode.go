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
)

const (
	transcodeTimeout   = 2 * time.Minute
	defaultBitRateKbps = 96
)

// AudioDescriptor carries only the audio metadata needed for streaming and transcoding.
type AudioDescriptor struct {
	AbsPath     string
	Duration    int
	BitRate     int
	Suffix      string
	ContentType string
}

// AudioRequest configures local audio streaming with optional transcoding and remote proxy fallback.
type AudioRequest struct {
	Local          AudioDescriptor
	Options        StreamOptions
	RemoteFallback func(w http.ResponseWriter, r *http.Request)
}

// TranscodeTarget describes an output audio format and codec settings for transcoding.
type TranscodeTarget struct {
	Format      string
	Ext         string
	ContentType string
	CodecArgs   []string
}

// TranscodeFunc performs audio transcoding from srcPath into dstPath.
type TranscodeFunc func(ctx context.Context, srcPath, dstPath string, target TranscodeTarget, bitRateKbps int) error

// StreamOptions configures audio streaming and optional transcoding.
type StreamOptions struct {
	Format        string
	MaxBitRate    int
	DefaultFormat string
}

// ParseStreamOptions reads quality, maxBitRate, and format query parameters from r.
func ParseStreamOptions(r *http.Request, defaultFmt string) StreamOptions {
	q := r.URL.Query()
	maxBitRate, _ := strconv.Atoi(q.Get("maxBitRate"))
	return ParseQualityParam(q.Get("quality"), maxBitRate, q.Get("format"), defaultFmt)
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

func resolveTranscodeTarget(reqFmt string, defaultFmt string) TranscodeTarget {
	f := strings.ToLower(strings.TrimSpace(reqFmt))
	if f == "" || f == "raw" || f == "original" {
		f = strings.ToLower(strings.TrimSpace(defaultFmt))
	}
	switch f {
	case "aac", "m4a":
		return TranscodeTarget{
			Format:      "m4a",
			Ext:         ".m4a",
			ContentType: "audio/mp4",
			CodecArgs:   []string{"-c:a", "aac", "-movflags", "+faststart", "-f", "mp4"},
		}
	case "opus":
		return TranscodeTarget{
			Format:      "opus",
			Ext:         ".ogg",
			ContentType: "audio/ogg",
			CodecArgs:   []string{"-c:a", "libopus", "-f", "ogg"},
		}
	default:
		return TranscodeTarget{
			Format:      "mp3",
			Ext:         ".mp3",
			ContentType: "audio/mpeg",
			CodecArgs:   []string{"-c:a", "libmp3lame", "-write_xing", "1", "-f", "mp3"},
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

func effectiveAudioBitRate(desc AudioDescriptor, fileSize int64) int {
	if desc.BitRate > 0 {
		return desc.BitRate
	}
	if desc.Duration > 0 && fileSize > 0 {
		est := int((fileSize * 8) / 1000 / int64(desc.Duration))
		if est > 0 {
			return est
		}
	}
	return 0
}

func shouldTranscode(desc AudioDescriptor, fileSize int64, opts StreamOptions) bool {
	reqFmt := strings.ToLower(strings.TrimSpace(opts.Format))
	srcSuffix := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(desc.Suffix), "."))
	if reqFmt != "" && reqFmt != "raw" && reqFmt != "original" {
		sameContainer := reqFmt == srcSuffix || (reqFmt == "m4a" && (srcSuffix == "aac" || srcSuffix == "m4b")) || (reqFmt == "aac" && srcSuffix == "m4a")
		if !sameContainer {
			if opts.MaxBitRate <= 0 {
				return true
			}
			if isLosslessSuffix(srcSuffix) {
				return true
			}
			eff := effectiveAudioBitRate(desc, fileSize)
			return eff == 0 || eff > opts.MaxBitRate+16
		}
	}

	if opts.MaxBitRate > 0 {
		if isLosslessSuffix(srcSuffix) {
			return true
		}
		eff := effectiveAudioBitRate(desc, fileSize)
		return eff == 0 || eff > opts.MaxBitRate+16
	}
	return false
}

func defaultFFmpegTranscoder(ctx context.Context, srcPath, dstPath string, target TranscodeTarget, bitRateKbps int) error {
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		return err
	}
	args := []string{"-y", "-v", "error", "-i", srcPath, "-vn", "-b:a", fmt.Sprintf("%dk", bitRateKbps)}
	args = append(args, target.CodecArgs...)
	args = append(args, dstPath)

	tCtx, cancel := context.WithTimeout(ctx, transcodeTimeout)
	defer cancel()
	cmd := exec.CommandContext(tCtx, ffmpegPath, args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg transcode failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ServeAudio streams a local audio file (transcoding & disk-caching when requested),
// falling back to req.RemoteFallback if no usable local file exists.
func (m *Manager) ServeAudio(w http.ResponseWriter, r *http.Request, req AudioRequest) {
	if req.Local.AbsPath != "" {
		if info, err := os.Stat(req.Local.AbsPath); err == nil && !info.IsDir() && info.Size() > 0 {
			m.serveLocalAudio(w, r, req.Local, info, req.Options)
			return
		}
	}
	if req.RemoteFallback != nil {
		req.RemoteFallback(w, r)
		return
	}
	http.NotFound(w, r)
}

func (m *Manager) serveLocalAudio(w http.ResponseWriter, r *http.Request, desc AudioDescriptor, info os.FileInfo, opts StreamOptions) {
	if shouldTranscode(desc, info.Size(), opts) && m.transcoder != nil {
		br := opts.MaxBitRate
		if br <= 0 {
			br = defaultBitRateKbps
		}
		target := resolveTranscodeTarget(opts.Format, opts.DefaultFormat)
		cachePath, cacheInfo, tErr := m.getOrTranscode(r.Context(), desc.AbsPath, info, target, br)
		if tErr == nil && cachePath != "" && cacheInfo != nil {
			f, openErr := os.Open(cachePath)
			if openErr == nil {
				defer f.Close()
				touchCacheFile(cachePath, cacheInfo.ModTime())
				w.Header().Set("Content-Type", target.ContentType)
				w.Header().Set("Accept-Ranges", "bytes")
				w.Header().Set("Cache-Control", "private, max-age=604800")
				w.Header().Set("X-StoryHub-Transcoded", "1")
				w.Header().Set("X-StoryHub-BitRate", strconv.Itoa(br))
				baseName := strings.TrimSuffix(filepath.Base(desc.AbsPath), filepath.Ext(desc.AbsPath)) + target.Ext
				http.ServeContent(w, r, baseName, cacheInfo.ModTime(), f)
				return
			}
		}
	}

	m.serveOriginalAudio(w, r, desc, info)
}

func (m *Manager) serveOriginalAudio(w http.ResponseWriter, r *http.Request, desc AudioDescriptor, info os.FileInfo) {
	f, err := os.Open(desc.AbsPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	if desc.ContentType != "" {
		w.Header().Set("Content-Type", desc.ContentType)
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-StoryHub-Transcoded", "0")
	http.ServeContent(w, r, filepath.Base(desc.AbsPath), info.ModTime(), f)
}

func (m *Manager) getOrTranscode(
	ctx context.Context,
	absPath string,
	info os.FileInfo,
	target TranscodeTarget,
	bitRate int,
) (string, os.FileInfo, error) {
	cacheDir := m.cfg.TranscodeCacheDir()
	if err := os.MkdirAll(cacheDir, 0o777); err != nil {
		return "", nil, err
	}

	keyInput := fmt.Sprintf("%s|%d|%d|%s|%d", absPath, info.Size(), info.ModTime().UnixNano(), target.Format, bitRate)
	sum := sha256.Sum256([]byte(keyInput))
	cacheKey := hex.EncodeToString(sum[:12])
	cachePath := filepath.Join(cacheDir, cacheKey+target.Ext)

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

		tmpPath := filepath.Join(cacheDir, fmt.Sprintf("%s.tmp.%s%s", cacheKey, randomHexSuffix(), target.Ext))
		defer func() {
			if _, statErr := os.Stat(tmpPath); statErr == nil {
				_ = os.Remove(tmpPath)
			}
		}()

		if err := m.transcoder(context.Background(), absPath, tmpPath, target, bitRate); err != nil {
			return "", err
		}

		st, err := os.Stat(tmpPath)
		if err != nil || st.Size() == 0 {
			return "", fmt.Errorf("transcoder produced empty output")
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
