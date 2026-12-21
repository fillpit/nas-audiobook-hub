package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"nas-audiobook-hub/internal/audio"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/netutil"
)

const (
	maxRemoteAudioBytes = 512 * 1024 * 1024 // 512 MB safety cap
	openAIMaxSingleSize = 20 * 1024 * 1024  // 20 MB safe threshold under 25 MB limit
	openAINoFFmpegMax   = 24 * 1024 * 1024  // 24 MB raw limit when ffmpeg is missing
	openAIChunkSeconds  = 1200              // 20 minutes per chunk (under ~1400s diarize limit)
	ffmpegPrepTimeout   = 10 * time.Minute
)

type audioChunk struct {
	Path        string
	ContentType string
	OffsetSec   float64
	DurationSec float64
}

func prepareAudioChunks(
	ctx context.Context,
	httpClient *http.Client,
	cfg config.Config,
	ep *db.PodcastEpisode,
	provider string,
	jobDir string,
	audioProvider EpisodeAudioProvider,
) ([]audioChunk, func(), error) {
	if err := os.MkdirAll(jobDir, 0o777); err != nil {
		return nil, func() {}, err
	}
	cleanup := func() {
		_ = os.RemoveAll(jobDir)
	}

	srcPath := ""
	srcContentType := strings.TrimSpace(ep.ContentType)

	if audioProvider != nil {
		acquiredPath, detectedCT, err := audioProvider.AcquireEpisodeAudio(ctx, ep, jobDir)
		if err != nil {
			cleanup()
			return nil, func() {}, err
		}
		srcPath = acquiredPath
		if strings.TrimSpace(detectedCT) != "" {
			srcContentType = strings.TrimSpace(detectedCT)
		}
	} else {
		if ep.DownloadStatus == "downloaded" && strings.TrimSpace(ep.RelPath) != "" {
			candidate := filepath.Join(cfg.EffectivePodcastDir(), filepath.FromSlash(ep.RelPath))
			if st, err := os.Stat(candidate); err == nil && !st.IsDir() && st.Size() > 0 {
				srcPath = candidate
			}
		}

		if srcPath == "" {
			downloadedPath, detectedCT, err := downloadRemoteAudio(ctx, httpClient, ep, jobDir)
			if err != nil {
				cleanup()
				return nil, func() {}, err
			}
			srcPath = downloadedPath
			if srcContentType == "" {
				srcContentType = detectedCT
			}
		}
	}

	if srcContentType == "" {
		srcContentType = audio.ContentTypeForExt(filepath.Ext(srcPath))
		if srcContentType == "application/octet-stream" {
			srcContentType = "audio/mpeg"
		}
	}

	ffmpegPath, lookErr := exec.LookPath("ffmpeg")
	if lookErr != nil {
		st, err := os.Stat(srcPath)
		if err != nil {
			cleanup()
			return nil, func() {}, err
		}
		if provider == config.ASRProviderOpenAI && st.Size() > openAINoFFmpegMax {
			cleanup()
			return nil, func() {}, fmt.Errorf("音频体积超过 24MB，且系统未检测到 ffmpeg，无法压缩分片后上传至 OpenAI 兼容接口")
		}
		dur := probeDurationFloat(srcPath, float64(ep.Duration))
		return []audioChunk{{
			Path:        srcPath,
			ContentType: srcContentType,
			OffsetSec:   0,
			DurationSec: dur,
		}}, cleanup, nil
	}

	// Compress to mono 16kHz 32kbps MP3 to minimize NAS upload bandwidth and stay under API size caps.
	compressedPath := filepath.Join(jobDir, "normalized.mp3")
	ffCtx, ffCancel := context.WithTimeout(ctx, ffmpegPrepTimeout)
	defer ffCancel()
	cmd := exec.CommandContext(
		ffCtx,
		ffmpegPath,
		"-y", "-v", "error",
		"-i", srcPath,
		"-vn",
		"-ac", "1",
		"-ar", "16000",
		"-b:a", "32k",
		"-f", "mp3",
		compressedPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		cleanup()
		return nil, func() {}, fmt.Errorf("ffmpeg 音频预处理失败: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	compInfo, err := os.Stat(compressedPath)
	if err != nil || compInfo.Size() == 0 {
		cleanup()
		return nil, func() {}, fmt.Errorf("ffmpeg 预处理未生成有效音频")
	}

	totalDur := probeDurationFloat(compressedPath, float64(ep.Duration))

	if provider != config.ASRProviderOpenAI || (compInfo.Size() <= openAIMaxSingleSize && (totalDur <= 0 || totalDur <= openAIChunkSeconds)) {
		return []audioChunk{{
			Path:        compressedPath,
			ContentType: "audio/mpeg",
			OffsetSec:   0,
			DurationSec: totalDur,
		}}, cleanup, nil
	}

	// Split into <= 20-minute chunks for OpenAI compatible Audio APIs.
	segPattern := filepath.Join(jobDir, "chunk_%03d.mp3")
	segCtx, segCancel := context.WithTimeout(ctx, ffmpegPrepTimeout)
	defer segCancel()
	segCmd := exec.CommandContext(
		segCtx,
		ffmpegPath,
		"-y", "-v", "error",
		"-i", compressedPath,
		"-f", "segment",
		"-segment_time", strconv.Itoa(openAIChunkSeconds),
		"-c", "copy",
		segPattern,
	)
	if out, err := segCmd.CombinedOutput(); err != nil {
		cleanup()
		return nil, func() {}, fmt.Errorf("ffmpeg 音频分片失败: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	matches, err := filepath.Glob(filepath.Join(jobDir, "chunk_*.mp3"))
	if err != nil || len(matches) == 0 {
		cleanup()
		return nil, func() {}, fmt.Errorf("未生成有效音频分片")
	}
	sort.Strings(matches)

	chunks := make([]audioChunk, 0, len(matches))
	var offset float64
	for _, p := range matches {
		st, stErr := os.Stat(p)
		if stErr != nil || st.Size() == 0 {
			continue
		}
		dur := probeDurationFloat(p, float64(openAIChunkSeconds))
		chunks = append(chunks, audioChunk{
			Path:        p,
			ContentType: "audio/mpeg",
			OffsetSec:   offset,
			DurationSec: dur,
		})
		offset += dur
	}
	if len(chunks) == 0 {
		cleanup()
		return nil, func() {}, fmt.Errorf("音频分片结果为空")
	}
	return chunks, cleanup, nil
}

func downloadRemoteAudio(ctx context.Context, httpClient *http.Client, ep *db.PodcastEpisode, jobDir string) (string, string, error) {
	rawURL, err := netutil.ValidateHTTPURL(ep.AudioURL)
	if err != nil {
		return "", "", fmt.Errorf("单集音频链接无效: %w", err)
	}
	u, _ := url.Parse(rawURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", "", err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("下载播客音频失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("下载播客音频失败：远端返回 HTTP %d", resp.StatusCode)
	}

	ext := strings.ToLower(path.Ext(u.Path))
	if ext == "" || len(ext) > 6 {
		ext = ".mp3"
	}
	dstPath := filepath.Join(jobDir, "source"+ext)
	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
	if err != nil {
		return "", "", err
	}
	defer f.Close()

	limited := io.LimitReader(resp.Body, maxRemoteAudioBytes+1)
	n, err := io.Copy(f, limited)
	if err != nil {
		return "", "", fmt.Errorf("写入音频缓存失败: %w", err)
	}
	if n == 0 {
		return "", "", fmt.Errorf("远端音频内容为空")
	}
	if n > maxRemoteAudioBytes {
		return "", "", fmt.Errorf("远端音频超过 512MB 上限")
	}

	ct := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if semi := strings.Index(ct, ";"); semi > 0 {
		ct = strings.TrimSpace(ct[:semi])
	}
	return dstPath, ct, nil
}

func probeDurationFloat(filePath string, fallback float64) float64 {
	if ffprobePath, err := exec.LookPath("ffprobe"); err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, ffprobePath, "-v", "quiet", "-print_format", "json", "-show_format", filePath)
		if out, cmdErr := cmd.Output(); cmdErr == nil {
			var parsed struct {
				Format struct {
					Duration string `json:"duration"`
				} `json:"format"`
			}
			if json.Unmarshal(out, &parsed) == nil {
				if f, pErr := strconv.ParseFloat(strings.TrimSpace(parsed.Format.Duration), 64); pErr == nil && f > 0 {
					return f
				}
			}
		}
	}
	meta := audio.ProbeAudioFile(filePath, false)
	if meta.DurationSec > 0 {
		return float64(meta.DurationSec)
	}
	if fallback > 0 {
		return fallback
	}
	return 0
}
