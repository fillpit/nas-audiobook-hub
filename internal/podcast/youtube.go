package podcast

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var (
	ytDlpLookup = findYtDlpBinary
	ytDlpRun    = runYtDlpCommand
)

func findYtDlpBinary() string {
	if p, err := exec.LookPath("yt-dlp"); err == nil && strings.TrimSpace(p) != "" {
		return p
	}
	for _, candidate := range []string{"/opt/homebrew/bin/yt-dlp", "/usr/local/bin/yt-dlp", "/usr/bin/yt-dlp"} {
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate
		}
	}
	return ""
}

// FindYtDlp returns the path to the yt-dlp binary if available on the server.
func FindYtDlp() string {
	return ytDlpLookup()
}

// HasYtDlp reports whether yt-dlp is installed on the server.
func HasYtDlp() bool {
	return FindYtDlp() != ""
}

func runYtDlpCommand(ctx context.Context, bin string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

// IsYouTubeURL reports whether rawURL points to a YouTube domain.
func IsYouTubeURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "youtube.com" || host == "www.youtube.com" || host == "m.youtube.com" || host == "music.youtube.com" || host == "youtu.be" || host == "www.youtu.be"
}

// IsYouTubeVideoURL reports whether canonicalURL is a single YouTube video URL (/watch?v=...).
func IsYouTubeVideoURL(canonicalURL string) bool {
	u, err := url.Parse(strings.TrimSpace(canonicalURL))
	if err != nil {
		return false
	}
	if !IsYouTubeURL(canonicalURL) {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "youtu.be" || host == "www.youtu.be" {
		return strings.Trim(u.Path, "/") != ""
	}
	return u.Path == "/watch" && strings.TrimSpace(u.Query().Get("v")) != ""
}

type ytThumbnail struct {
	URL string `json:"url"`
}

type ytEntry struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Duration    float64       `json:"duration"`
	UploadDate  string        `json:"upload_date"`
	Timestamp   int64         `json:"timestamp"`
	Thumbnail   string        `json:"thumbnail"`
	Thumbnails  []ytThumbnail `json:"thumbnails"`
	Channel     string        `json:"channel"`
	Uploader    string        `json:"uploader"`
	URL         string        `json:"url"`
	WebpageURL  string        `json:"webpage_url"`
}

type ytDumpInfo struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Channel     string        `json:"channel"`
	Uploader    string        `json:"uploader"`
	ChannelURL  string        `json:"channel_url"`
	WebpageURL  string        `json:"webpage_url"`
	Description string        `json:"description"`
	Duration    float64       `json:"duration"`
	UploadDate  string        `json:"upload_date"`
	Timestamp   int64         `json:"timestamp"`
	Thumbnail   string        `json:"thumbnail"`
	Thumbnails  []ytThumbnail `json:"thumbnails"`
	Entries     []ytEntry     `json:"entries"`
}

func ytPickThumbnail(primary string, list []ytThumbnail) string {
	if strings.TrimSpace(primary) != "" {
		return strings.TrimSpace(primary)
	}
	for i := len(list) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(list[i].URL); s != "" {
			return s
		}
	}
	return ""
}

func ytParseUploadTimestamp(ts int64, uploadDate string) int64 {
	if ts > 0 {
		return ts
	}
	s := strings.TrimSpace(uploadDate)
	if len(s) == 8 {
		if t, err := time.Parse("20060102", s); err == nil {
			return t.Unix()
		}
	}
	return 0
}

// FetchYouTubeFeed extracts video, channel, or playlist metadata via yt-dlp into a ParsedFeed.
func FetchYouTubeFeed(ctx context.Context, proxyURL, canonicalURL string) (string, *ParsedFeed, error) {
	bin := FindYtDlp()
	if bin == "" {
		return "", nil, fmt.Errorf("未检测到 yt-dlp，暂不支持解析 YouTube 链接；请在服务端宿主机或容器中安装 yt-dlp 后重试")
	}

	isVideo := IsYouTubeVideoURL(canonicalURL)
	var args []string
	if isVideo {
		args = []string{"--dump-single-json", "--no-playlist", "--skip-download"}
	} else {
		args = []string{"--flat-playlist", "--dump-single-json", "--playlist-end", "30"}
	}
	if p := strings.TrimSpace(proxyURL); p != "" {
		args = append(args, "--proxy", p)
	}
	args = append(args, canonicalURL)

	stdout, stderr, err := ytDlpRun(ctx, bin, args...)
	if err != nil {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = strings.TrimSpace(stdout)
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", nil, fmt.Errorf("yt-dlp 解析 YouTube 失败: %s", msg)
	}

	var info ytDumpInfo
	if err := json.Unmarshal([]byte(stdout), &info); err != nil {
		return "", nil, fmt.Errorf("解析 yt-dlp 输出失败: %w", err)
	}

	if isVideo || len(info.Entries) == 0 {
		vid := strings.TrimSpace(info.ID)
		if vid == "" {
			return "", nil, fmt.Errorf("未在 YouTube 响应中获取到视频或列表内容")
		}
		watchURL := "https://www.youtube.com/watch?v=" + vid
		title := strings.TrimSpace(info.Title)
		if title == "" {
			title = vid
		}
		author := strings.TrimSpace(info.Channel)
		if author == "" {
			author = strings.TrimSpace(info.Uploader)
		}
		feedTitle := author
		if feedTitle == "" {
			feedTitle = title
		}
		cover := ytPickThumbnail(info.Thumbnail, info.Thumbnails)
		desc := strings.TrimSpace(info.Description)
		link := strings.TrimSpace(info.ChannelURL)
		if link == "" {
			link = watchURL
		}

		return watchURL, &ParsedFeed{
			Title:       feedTitle,
			Author:      author,
			Description: desc,
			Link:        link,
			ImageURL:    cover,
			Episodes: []ParsedEpisode{
				{
					GUID:          "yt:" + vid,
					Title:         title,
					Summary:       desc,
					Link:          watchURL,
					AudioURL:      watchURL,
					ImageURL:      cover,
					PublishedAt:   ytParseUploadTimestamp(info.Timestamp, info.UploadDate),
					Duration:      int(info.Duration + 0.5),
					EnclosureType: "audio/mp4",
				},
			},
		}, nil
	}

	resolvedURL := canonicalURL
	if strings.TrimSpace(info.WebpageURL) != "" {
		resolvedURL = CanonicalizeURL(info.WebpageURL)
	}
	feedTitle := strings.TrimSpace(info.Title)
	author := strings.TrimSpace(info.Channel)
	if author == "" {
		author = strings.TrimSpace(info.Uploader)
	}
	if feedTitle == "" {
		feedTitle = author
	}
	if feedTitle == "" {
		feedTitle = "YouTube 频道"
	}
	cover := ytPickThumbnail(info.Thumbnail, info.Thumbnails)
	eps := make([]ParsedEpisode, 0, len(info.Entries))
	for _, entry := range info.Entries {
		eid := strings.TrimSpace(entry.ID)
		if eid == "" {
			continue
		}
		epTitle := strings.TrimSpace(entry.Title)
		if epTitle == "" || epTitle == "[Deleted video]" || epTitle == "[Private video]" {
			continue
		}
		watchURL := "https://www.youtube.com/watch?v=" + eid
		epCover := ytPickThumbnail(entry.Thumbnail, entry.Thumbnails)
		if epCover == "" {
			epCover = cover
		}
		eps = append(eps, ParsedEpisode{
			GUID:          "yt:" + eid,
			Title:         epTitle,
			Summary:       strings.TrimSpace(entry.Description),
			Link:          watchURL,
			AudioURL:      watchURL,
			ImageURL:      epCover,
			PublishedAt:   ytParseUploadTimestamp(entry.Timestamp, entry.UploadDate),
			Duration:      int(entry.Duration + 0.5),
			EnclosureType: "audio/mp4",
		})
	}
	if len(eps) == 0 {
		return "", nil, fmt.Errorf("未在该 YouTube 频道或播放列表中检测到可解析的视频")
	}

	return resolvedURL, &ParsedFeed{
		Title:       feedTitle,
		Author:      author,
		Description: strings.TrimSpace(info.Description),
		Link:        resolvedURL,
		ImageURL:    cover,
		Episodes:    eps,
	}, nil
}

// DownloadYouTubeAudio downloads the best audio track of watchURL into dstDir with tempPrefix.<ext>.
func DownloadYouTubeAudio(ctx context.Context, proxyURL, watchURL, dstDir, tempPrefix string) (string, error) {
	bin := FindYtDlp()
	if bin == "" {
		return "", fmt.Errorf("未检测到 yt-dlp，无法下载 YouTube 音频")
	}
	outTpl := filepath.Join(dstDir, tempPrefix+".%(ext)s")
	args := []string{
		"--no-playlist",
		"--no-part",
		"--newline",
		"-f", "bestaudio[ext=m4a]/bestaudio[ext=mp4]/bestaudio[ext=mp3]/bestaudio[ext=webm]/bestaudio",
		"-o", outTpl,
	}
	if p := strings.TrimSpace(proxyURL); p != "" {
		args = append(args, "--proxy", p)
	}
	args = append(args, watchURL)

	stdout, stderr, err := ytDlpRun(ctx, bin, args...)
	if err != nil {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = strings.TrimSpace(stdout)
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("yt-dlp 下载 YouTube 音频失败: %s", msg)
	}

	matches, err := filepath.Glob(filepath.Join(dstDir, tempPrefix+".*"))
	if err != nil {
		return "", err
	}
	for _, p := range matches {
		if st, stErr := os.Stat(p); stErr == nil && !st.IsDir() && st.Size() > 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("yt-dlp 未生成有效的音频文件")
}

// ResolveYouTubeAudioStreamURL extracts a temporary direct audio stream URL for watchURL via yt-dlp.
func ResolveYouTubeAudioStreamURL(ctx context.Context, proxyURL, watchURL string) (string, error) {
	bin := FindYtDlp()
	if bin == "" {
		return "", fmt.Errorf("未检测到 yt-dlp，无法播放未下载的 YouTube 音频")
	}
	args := []string{"-f", "bestaudio[ext=m4a]/bestaudio", "-g", "--no-playlist"}
	if p := strings.TrimSpace(proxyURL); p != "" {
		args = append(args, "--proxy", p)
	}
	args = append(args, watchURL)

	stdout, stderr, err := ytDlpRun(ctx, bin, args...)
	if err != nil {
		msg := strings.TrimSpace(stderr)
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("yt-dlp 获取音频直链失败: %s", msg)
	}
	for _, line := range strings.Split(stdout, "\n") {
		s := strings.TrimSpace(line)
		if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
			return s, nil
		}
	}
	return "", fmt.Errorf("yt-dlp 未返回有效的音频流地址")
}
