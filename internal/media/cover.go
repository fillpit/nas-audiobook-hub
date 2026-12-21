package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// CoverKind selects the base directory and fallback filenames for cover resolution.
type CoverKind string

const (
	CoverKindBook    CoverKind = "book"
	CoverKindPodcast CoverKind = "podcast"
)

// CoverRequest describes a cover image lookup across cached coverArtId and entity directory fallbacks.
type CoverRequest struct {
	Kind       CoverKind
	EntityID   string
	CoverArtID string
	RelDir     string
	Size       int
}

var (
	bookCoverFallbacks    = []string{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp", "folder.jpg", "folder.png"}
	podcastCoverFallbacks = []string{"cover.jpg", "cover.jpeg", "cover.png", "cover.webp", "cover.gif"}
)

// ParseCoverSize extracts the requested cover pixel size from ?width= or ?size=.
func ParseCoverSize(r *http.Request) int {
	q := r.URL.Query()
	size, _ := strconv.Atoi(q.Get("width"))
	if size <= 0 {
		size, _ = strconv.Atoi(q.Get("size"))
	}
	return size
}

// IsVersionedCoverRequest reports whether the request includes a cache-busting version query parameter.
func IsVersionedCoverRequest(r *http.Request) bool {
	q := r.URL.Query()
	return q.Get("cid") != "" || q.Get("v") != "" || q.Get("ts") != "" || q.Get("updatedAt") != ""
}

// ServeCover resolves a book or podcast cover (cached coverArtId first, then entity folder fallback)
// and serves it with consistent cache headers across protocols.
func (m *Manager) ServeCover(w http.ResponseWriter, r *http.Request, req CoverRequest) {
	size := req.Size
	if size <= 0 {
		size = ParseCoverSize(r)
	}
	if req.CoverArtID != "" {
		if cp := m.FindCoverFile(req.CoverArtID); cp != "" {
			m.ServeCoverFile(w, r, cp, req.CoverArtID, size, IsVersionedCoverRequest(r))
			return
		}
	}
	if req.RelDir != "" {
		var baseDir string
		var candidates []string
		if req.Kind == CoverKindPodcast {
			baseDir = m.cfg.EffectivePodcastDir()
			candidates = podcastCoverFallbacks
		} else {
			baseDir = m.cfg.BookDir
			candidates = bookCoverFallbacks
		}
		entityDir := filepath.Join(baseDir, filepath.FromSlash(req.RelDir))
		for _, name := range candidates {
			p := filepath.Join(entityDir, name)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				m.ServeCoverFile(w, r, p, req.EntityID, size, false)
				return
			}
		}
	}
	http.NotFound(w, r)
}

const (
	coverJpegQuality    = 82
	coverReencodeThresh = 80 * 1024
)

// NormalizeCoverSize maps an arbitrary requested pixel size into bounded thumbnail buckets.
func NormalizeCoverSize(raw int) int {
	switch {
	case raw <= 0:
		return 0
	case raw <= 160:
		return 128
	case raw <= 320:
		return 256
	case raw <= 640:
		return 512
	default:
		return 0
	}
}

// DetectCoverExt returns a safe file extension (.jpg, .png, .gif, .webp) for image bytes.
func DetectCoverExt(data []byte) string {
	if len(data) >= 8 && bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}) {
		return ".png"
	}
	if len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a"))) {
		return ".gif"
	}
	if len(data) >= 12 && bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return ".webp"
	}
	return ".jpg"
}

// SaveBookCover stores the cover bytes into DATA_DIR/covers and returns a content-hashed coverArtID and extension.
func (m *Manager) SaveBookCover(bookID string, data []byte) (string, string, error) {
	if len(data) == 0 {
		return "", "", fmt.Errorf("empty cover bytes")
	}
	if err := os.MkdirAll(m.cfg.CoversDir(), 0o777); err != nil {
		return "", "", err
	}
	ext := DetectCoverExt(data)
	sum := sha256.Sum256(data)
	coverID := sanitizeKey(bookID) + "-" + hex.EncodeToString(sum[:6])
	dst := filepath.Join(m.cfg.CoversDir(), coverID+ext)
	tmp := dst + ".tmp." + randomHexSuffix()
	if err := os.WriteFile(tmp, data, 0o666); err != nil {
		_ = os.Remove(tmp)
		return "", "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", "", err
	}
	return coverID, ext, nil
}

// FindCoverFile resolves a coverArtID to its cached path inside DATA_DIR/covers.
func (m *Manager) FindCoverFile(coverArtID string) string {
	if strings.TrimSpace(coverArtID) == "" {
		return ""
	}
	safe := sanitizeKey(coverArtID)
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".gif"} {
		p := filepath.Join(m.cfg.CoversDir(), safe+ext)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() > 0 {
			return p
		}
	}
	return ""
}

func sanitizeKey(raw string) string {
	base := filepath.Base(strings.TrimSpace(raw))
	if base == "" || base == "." || base == "/" {
		return "cover"
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "cover"
	}
	return b.String()
}

func coverCacheControl(immutable bool) string {
	if immutable {
		return "private, max-age=31536000, immutable"
	}
	return "private, no-cache"
}

// ServeCoverFile serves a cover image file, resizing and disk-caching JPEG thumbnails when size > 0.
func (m *Manager) ServeCoverFile(w http.ResponseWriter, r *http.Request, origPath string, cacheKey string, size int, immutable bool) {
	origInfo, err := os.Stat(origPath)
	if err != nil || origInfo.IsDir() {
		http.NotFound(w, r)
		return
	}

	cc := coverCacheControl(immutable)
	bucket := NormalizeCoverSize(size)
	if bucket == 0 {
		w.Header().Set("Cache-Control", cc)
		http.ServeFile(w, r, origPath)
		return
	}

	if cacheKey == "" {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", origPath, origInfo.Size(), origInfo.ModTime().UnixNano())))
		cacheKey = "cov-" + hex.EncodeToString(sum[:8])
	}
	thumbPath, thumbErr := m.ensureThumbFromFile(origPath, origInfo, cacheKey, bucket)
	if thumbErr == nil && thumbPath != "" {
		w.Header().Set("Cache-Control", cc)
		http.ServeFile(w, r, thumbPath)
		return
	}

	w.Header().Set("Cache-Control", cc)
	http.ServeFile(w, r, origPath)
}

func (m *Manager) ensureThumbFromFile(origPath string, origInfo os.FileInfo, cacheKey string, bucket int) (string, error) {
	thumbsDir := m.cfg.CoverThumbsDir()
	if err := os.MkdirAll(thumbsDir, 0o777); err != nil {
		return "", err
	}
	safe := sanitizeKey(cacheKey)
	thumbPath := filepath.Join(thumbsDir, fmt.Sprintf("%s_%d.jpg", safe, bucket))

	if st, err := os.Stat(thumbPath); err == nil && st.Size() > 0 && !st.ModTime().Before(origInfo.ModTime()) {
		return thumbPath, nil
	}

	return m.runSingleflight(fmt.Sprintf("thumb:%s:%d", safe, bucket), func() (string, error) {
		if st, err := os.Stat(thumbPath); err == nil && st.Size() > 0 && !st.ModTime().Before(origInfo.ModTime()) {
			return thumbPath, nil
		}
		raw, err := os.ReadFile(origPath)
		if err != nil {
			return "", err
		}
		return m.buildAndStoreThumb(raw, thumbPath, bucket)
	})
}

func (m *Manager) buildAndStoreThumb(raw []byte, thumbPath string, bucket int) (string, error) {
	src, formatName, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return "", fmt.Errorf("invalid image dimensions")
	}

	needsResize := w > bucket || h > bucket
	if !needsResize && formatName == "jpeg" && len(raw) <= coverReencodeThresh {
		return "", fmt.Errorf("source already compact jpeg")
	}

	outImg := src
	if needsResize {
		dstW, dstH := fitBoxDimensions(w, h, bucket)
		outImg = downscaleArea(src, dstW, dstH)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, outImg, &jpeg.Options{Quality: coverJpegQuality}); err != nil {
		return "", err
	}

	dir := filepath.Dir(thumbPath)
	tmpPath := filepath.Join(dir, fmt.Sprintf("%s.tmp.%s.jpg", filepath.Base(thumbPath), randomHexSuffix()))
	if err := os.WriteFile(tmpPath, buf.Bytes(), 0o666); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := os.Rename(tmpPath, thumbPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return thumbPath, nil
}

func fitBoxDimensions(w, h, maxSide int) (int, int) {
	if w <= maxSide && h <= maxSide {
		return w, h
	}
	if w >= h {
		dstW := maxSide
		dstH := (h * maxSide) / w
		if dstH < 1 {
			dstH = 1
		}
		return dstW, dstH
	}
	dstH := maxSide
	dstW := (w * maxSide) / h
	if dstW < 1 {
		dstW = 1
	}
	return dstW, dstH
}

func downscaleArea(src image.Image, dstW, dstH int) *image.RGBA {
	sb := src.Bounds()
	srcW := sb.Dx()
	srcH := sb.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))

	for dy := 0; dy < dstH; dy++ {
		sy0 := sb.Min.Y + (dy*srcH)/dstH
		sy1 := sb.Min.Y + ((dy+1)*srcH)/dstH
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		if sy1 > sb.Max.Y {
			sy1 = sb.Max.Y
		}

		for dx := 0; dx < dstW; dx++ {
			sx0 := sb.Min.X + (dx*srcW)/dstW
			sx1 := sb.Min.X + ((dx+1)*srcW)/dstW
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			if sx1 > sb.Max.X {
				sx1 = sb.Max.X
			}

			var sumR, sumG, sumB, count uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					r, g, b, a := src.At(sx, sy).RGBA()
					if a < 0xffff {
						r = (r * a) / 0xffff
						g = (g * a) / 0xffff
						b = (b * a) / 0xffff
					}
					sumR += uint64(r >> 8)
					sumG += uint64(g >> 8)
					sumB += uint64(b >> 8)
					count++
				}
			}
			if count == 0 {
				count = 1
			}
			dst.SetRGBA(dx, dy, color.RGBA{
				R: uint8(sumR / count),
				G: uint8(sumG / count),
				B: uint8(sumB / count),
				A: 255,
			})
		}
	}
	return dst
}
