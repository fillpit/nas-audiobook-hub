package scraper

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type BookCandidate struct {
	Source      string `json:"source"`
	SourceID    string `json:"sourceId"`
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle"`
	Author      string `json:"author"`
	Narrator    string `json:"narrator"`
	Series      string `json:"series"`
	Year        int    `json:"year"`
	Genre       string `json:"genre"`
	Description string `json:"description"`
	CoverURL    string `json:"coverUrl"`
	Confidence  int    `json:"confidence"`
}

type ScrapeResult struct {
	Matched    bool
	Candidate  BookCandidate
	CoverBytes []byte
}

type Coordinator struct {
	ximalaya   *XimalayaClient
	applebooks *AppleBooksClient
	douban     *DoubanClient
	imgHTTP    *http.Client

	mu       sync.Mutex
	lastCall time.Time
}

func NewCoordinator() *Coordinator {
	return &Coordinator{
		ximalaya:   NewXimalayaClient(),
		applebooks: NewAppleBooksClient(),
		douban:     NewDoubanClient(),
		imgHTTP:    &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Coordinator) throttle(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	wait := 400*time.Millisecond - now.Sub(c.lastCall)
	if wait > 0 {
		c.lastCall = now.Add(wait)
	} else {
		c.lastCall = now
	}
	c.mu.Unlock()

	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// SearchCandidates queries Ximalaya, Apple Books, and Douban Book for manual picking or auto-matching.
func (c *Coordinator) SearchCandidates(ctx context.Context, title, author, narrator string) ([]BookCandidate, error) {
	qTitle := strings.TrimSpace(title)
	if qTitle == "" {
		return nil, nil
	}
	if err := c.throttle(ctx); err != nil {
		return nil, err
	}

	var all []BookCandidate

	if xList, err := c.ximalaya.Search(ctx, qTitle, 6); err == nil {
		for i := range xList {
			xList[i].Confidence = scoreBookCandidate(qTitle, author, narrator, xList[i])
			all = append(all, xList[i])
		}
	}

	abQuery := qTitle
	if author != "" {
		abQuery = author + " " + qTitle
	}
	if aList, err := c.applebooks.Search(ctx, abQuery, 4); err == nil {
		for i := range aList {
			aList[i].Confidence = scoreBookCandidate(qTitle, author, narrator, aList[i])
			all = append(all, aList[i])
		}
	}

	if dList, err := c.douban.Search(ctx, qTitle, 4); err == nil {
		for i := range dList {
			dList[i].Confidence = scoreBookCandidate(qTitle, author, narrator, dList[i])
			all = append(all, dList[i])
		}
	}

	sort.SliceStable(all, func(i, j int) bool {
		return all[i].Confidence > all[j].Confidence
	})
	return all, nil
}

// AutoMatch aggregates metadata across sources (merging author/year from book sources with narrator from audio sources).
func (c *Coordinator) AutoMatch(ctx context.Context, title, author, narrator string) ScrapeResult {
	cands, err := c.SearchCandidates(ctx, title, author, narrator)
	if err != nil || len(cands) == 0 {
		return ScrapeResult{Matched: false}
	}

	best := cands[0]
	if best.Confidence < 65 {
		return ScrapeResult{Matched: false}
	}

	// Merge missing fields from other high-confidence hits of the same book
	for _, other := range cands[1:] {
		if other.Confidence < 60 {
			continue
		}
		if best.Author == "" && other.Author != "" {
			best.Author = other.Author
		}
		if best.Narrator == "" && other.Narrator != "" {
			best.Narrator = other.Narrator
		}
		if best.Year == 0 && other.Year > 0 {
			best.Year = other.Year
		}
		if best.Genre == "" && other.Genre != "" {
			best.Genre = other.Genre
		}
		if best.Description == "" && other.Description != "" {
			best.Description = other.Description
		}
		if best.CoverURL == "" && other.CoverURL != "" {
			best.CoverURL = other.CoverURL
		}
	}

	var coverBytes []byte
	if best.CoverURL != "" {
		if img, dlErr := c.DownloadCover(ctx, best.CoverURL); dlErr == nil {
			coverBytes = img
		}
	}

	return ScrapeResult{
		Matched:    true,
		Candidate:  best,
		CoverBytes: coverBytes,
	}
}

// DownloadCover downloads a cover image up to 10 MB and verifies image magic bytes.
func (c *Coordinator) DownloadCover(ctx context.Context, rawURL string) ([]byte, error) {
	if strings.TrimSpace(rawURL) == "" {
		return nil, fmt.Errorf("empty cover url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "StoryHub/1.0")
	resp, err := c.imgHTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cover status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, err
	}
	if !IsValidImageBytes(data) {
		return nil, fmt.Errorf("invalid image payload")
	}
	return data, nil
}

// IsValidImageBytes checks magic headers for JPEG, PNG, GIF, or WebP.
func IsValidImageBytes(data []byte) bool {
	if len(data) < 12 {
		return false
	}
	if bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
		return true // JPEG
	}
	if bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}) {
		return true // PNG
	}
	if bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")) {
		return true // GIF
	}
	if bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")) {
		return true // WebP
	}
	return false
}

func scoreBookCandidate(qTitle, qAuthor, qNarrator string, cand BookCandidate) int {
	nt := normalizeBookTerm(qTitle)
	ct := normalizeBookTerm(cand.Title)
	if nt == "" || ct == "" {
		return 0
	}

	score := 0
	switch {
	case nt == ct:
		score += 68
	case strings.Contains(ct, nt) || strings.Contains(nt, ct):
		score += 50
	default:
		sim := diceSimilarity(nt, ct)
		score += int(sim * 55.0)
	}

	if qNarrator != "" && cand.Narrator != "" {
		qn := normalizeBookTerm(qNarrator)
		cn := normalizeBookTerm(cand.Narrator)
		if qn == cn || strings.Contains(cn, qn) || strings.Contains(qn, cn) {
			score += 15
		}
	}

	if qAuthor != "" && cand.Author != "" {
		qa := normalizeBookTerm(qAuthor)
		ca := normalizeBookTerm(cand.Author)
		if qa == ca || strings.Contains(ca, qa) || strings.Contains(qa, ca) {
			score += 15
		}
	}

	if cand.CoverURL != "" {
		score += 4
	}
	if cand.Description != "" {
		score += 3
	}
	if score > 100 {
		score = 100
	}
	if score < 0 {
		score = 0
	}
	return score
}

var (
	reNormPunct = regexp.MustCompile(`[\s\-_·.,，。！？!?:：;；"'“”‘’\(\)（）\[\]【】《》<>]+`)
	reHTMLTags  = regexp.MustCompile(`<[^>]+>`)
)

func normalizeBookTerm(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return reNormPunct.ReplaceAllString(s, "")
}

func stripHTML(s string) string {
	s = reHTMLTags.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

func diceSimilarity(a, b string) float64 {
	ra := []rune(a)
	rb := []rune(b)
	if len(ra) < 2 || len(rb) < 2 {
		if a == b {
			return 1
		}
		return 0
	}
	bigramsA := make(map[string]int, len(ra)-1)
	for i := 0; i < len(ra)-1; i++ {
		bg := string(ra[i : i+2])
		bigramsA[bg]++
	}
	var intersection int
	for i := 0; i < len(rb)-1; i++ {
		bg := string(rb[i : i+2])
		if cnt := bigramsA[bg]; cnt > 0 {
			bigramsA[bg] = cnt - 1
			intersection++
		}
	}
	return float64(2*intersection) / float64((len(ra)-1)+(len(rb)-1))
}
