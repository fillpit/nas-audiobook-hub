package audio

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"go.senan.xyz/taglib"
)

type AudioMeta struct {
	Title       string
	Artist      string
	Album       string
	AlbumArtist string
	TrackNum    int
	DiscNum     int
	Year        int
	Genre       string
	DurationSec int
	BitRate     int
	SampleRate  int
	Channels    int
	CoverBytes  []byte
}

var supportedExts = map[string]string{
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".m4b":  "audio/mp4",
	".flac": "audio/flac",
	".ogg":  "audio/ogg",
	".opus": "audio/opus",
	".aac":  "audio/aac",
	".wav":  "audio/wav",
}

// IsSupportedAudioExt reports whether the file extension is a supported audiobook audio format.
func IsSupportedAudioExt(path string) bool {
	_, ok := supportedExts[strings.ToLower(filepath.Ext(path))]
	return ok
}

// ContentTypeForExt returns the HTTP Content-Type for an audio file extension or path.
func ContentTypeForExt(extOrPath string) string {
	ext := strings.ToLower(extOrPath)
	if !strings.HasPrefix(ext, ".") && strings.Contains(ext, ".") {
		ext = filepath.Ext(ext)
	} else if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if ct, ok := supportedExts[ext]; ok {
		return ct
	}
	return "application/octet-stream"
}

func firstTag(tags map[string][]string, keys ...string) string {
	for _, k := range keys {
		if vals, ok := tags[k]; ok && len(vals) > 0 {
			v := strings.TrimSpace(vals[0])
			if v != "" {
				return v
			}
		}
	}
	return ""
}

func parseTrackInt(s string) int {
	if s == "" {
		return 0
	}
	if idx := strings.Index(s, "/"); idx > 0 {
		s = s[:idx]
	}
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func parseYearInt(s string) int {
	s = strings.TrimSpace(s)
	if len(s) >= 4 {
		s = s[:4]
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1900 || n > 2100 {
		return 0
	}
	return n
}

// ProbeAudioFile reads audio tags and stream properties (and optionally embedded cover) without modifying files.
func ProbeAudioFile(path string, readCover bool) AudioMeta {
	var meta AudioMeta

	if tags, err := taglib.ReadTags(path); err == nil && tags != nil {
		meta.Title = FixMojibake(firstTag(tags, taglib.Title))
		meta.Artist = FixMojibake(firstTag(tags, taglib.Artist, taglib.AlbumArtist))
		meta.Album = FixMojibake(firstTag(tags, taglib.Album))
		meta.AlbumArtist = FixMojibake(firstTag(tags, taglib.AlbumArtist))
		meta.TrackNum = parseTrackInt(firstTag(tags, taglib.TrackNumber))
		meta.DiscNum = parseTrackInt(firstTag(tags, taglib.DiscNumber))
		meta.Year = parseYearInt(firstTag(tags, taglib.Date, taglib.ReleaseDate))
		meta.Genre = FixMojibake(firstTag(tags, taglib.Genre))
	}

	if props, err := taglib.ReadProperties(path); err == nil {
		meta.DurationSec = int(props.Length.Seconds())
		meta.BitRate = int(props.BitRate)
		meta.SampleRate = int(props.SampleRate)
		meta.Channels = int(props.Channels)
	}

	if meta.DurationSec <= 0 {
		if d := ffprobeDuration(path); d > 0 {
			meta.DurationSec = d
		}
	}

	if readCover {
		if img, err := taglib.ReadImage(path); err == nil && len(img) > 0 {
			meta.CoverBytes = img
		}
	}

	return meta
}

func ffprobeDuration(path string) int {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return 0
	}
	cmd := exec.Command("ffprobe", "-v", "quiet", "-print_format", "json", "-show_format", path)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	var parsed struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
	}
	if json.Unmarshal(out, &parsed) != nil {
		return 0
	}
	if f, err := strconv.ParseFloat(parsed.Format.Duration, 64); err == nil && f > 0 {
		return int(f + 0.5)
	}
	return 0
}
