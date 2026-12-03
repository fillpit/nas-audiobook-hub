package scraper

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"nas-audiobook-hub/internal/config"
)

const defaultBrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"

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

type SourceMeta struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
}

type SearchQuery struct {
	Title    string
	Author   string
	Narrator string
	Limit    int
}

type Provider interface {
	ID() string
	Name() string
	Search(ctx context.Context, q SearchQuery) ([]BookCandidate, error)
}

type SearchReport struct {
	Items          []BookCandidate   `json:"items"`
	QueriedSources []string          `json:"queriedSources"`
	SourceErrors   map[string]string `json:"sourceErrors,omitempty"`
}

var sourceCatalog = []SourceMeta{
	{
		ID:          "ximalaya",
		Name:        "喜马拉雅",
		Description: "综合中文有声书、多人有声剧与知识课程主力源",
		Category:    "audio",
	},
	{
		ID:          "dedao",
		Name:        "得到",
		Description: "得到听书、知识课程与电子书，适合商业/思维/认知内容",
		Category:    "course",
	},
	{
		ID:          "qingting",
		Name:        "蜻蜓 FM",
		Description: "传统中文有声书、评书相声、专栏节目与广播剧",
		Category:    "audio",
	},
	{
		ID:          "fandeng",
		Name:        "樊登读书",
		Description: "讲书解读、经管励志、心理社科类书籍",
		Category:    "course",
	},
	{
		ID:          "maoer",
		Name:        "猫耳 FM",
		Description: "广播剧与二次元有声剧",
		Category:    "drama",
	},
	{
		ID:          "lanren",
		Name:        "懒人听书",
		Description: "网文小说与传统有声书源",
		Category:    "audio",
	},
	{
		ID:          "douban",
		Name:        "豆瓣读书",
		Description: "出版图书原著作者、出版年份元数据补全源",
		Category:    "book",
	},
	{
		ID:          "applebooks",
		Name:        "Apple Books",
		Description: "出版图书与外文有声书元数据补全源",
		Category:    "book",
	},
}

// AllSources returns the metadata catalog of all built-in scraper sources in canonical order.
func AllSources() []SourceMeta {
	out := make([]SourceMeta, len(sourceCatalog))
	copy(out, sourceCatalog)
	return out
}

type Coordinator struct {
	ximalaya   *XimalayaClient
	dedao      *DedaoClient
	qingting   *QingtingClient
	fandeng    *FandengClient
	maoer      *MaoerClient
	lanren     *LanrenClient
	applebooks *AppleBooksClient
	douban     *DoubanClient
	providers  map[string]Provider
	imgHTTP    *http.Client

	enabledMu      sync.RWMutex
	enabledSources []string

	mu       sync.Mutex
	lastCall time.Time
}

func NewCoordinator() *Coordinator {
	xm := NewXimalayaClient()
	dd := NewDedaoClient()
	qt := NewQingtingClient()
	fd := NewFandengClient()
	me := NewMaoerClient()
	lr := NewLanrenClient()
	db := NewDoubanClient()
	ab := NewAppleBooksClient()

	providers := map[string]Provider{
		xm.ID(): xm,
		dd.ID(): dd,
		qt.ID(): qt,
		fd.ID(): fd,
		me.ID(): me,
		lr.ID(): lr,
		db.ID(): db,
		ab.ID(): ab,
	}

	return &Coordinator{
		ximalaya:       xm,
		dedao:          dd,
		qingting:       qt,
		fandeng:        fd,
		maoer:          me,
		lanren:         lr,
		douban:         db,
		applebooks:     ab,
		providers:      providers,
		imgHTTP:        &http.Client{Timeout: 10 * time.Second},
		enabledSources: config.DefaultScraperSources(),
	}
}

// SetEnabledSources updates the active scraper sources in canonical order.
func (c *Coordinator) SetEnabledSources(ids []string) {
	norm := config.NormalizeScraperSources(ids)
	c.enabledMu.Lock()
	c.enabledSources = norm
	c.enabledMu.Unlock()
}

// EnabledSources returns a copy of currently active scraper source IDs.
func (c *Coordinator) EnabledSources() []string {
	c.enabledMu.RLock()
	defer c.enabledMu.RUnlock()
	out := make([]string, len(c.enabledSources))
	copy(out, c.enabledSources)
	return out
}

func (c *Coordinator) throttle(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	wait := 250*time.Millisecond - now.Sub(c.lastCall)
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

// SearchCandidates queries enabled scraper sources concurrently for manual picking or auto-matching.
func (c *Coordinator) SearchCandidates(ctx context.Context, title, author, narrator string) ([]BookCandidate, error) {
	rep, err := c.SearchWithReport(ctx, title, author, narrator, nil)
	return rep.Items, err
}

// SearchWithReport queries the specified (or currently enabled) scraper sources concurrently with per-source timeouts.
func (c *Coordinator) SearchWithReport(ctx context.Context, title, author, narrator string, sourceFilter []string) (SearchReport, error) {
	qTitle := strings.TrimSpace(title)
	if qTitle == "" {
		return SearchReport{Items: []BookCandidate{}, QueriedSources: []string{}}, nil
	}

	var activeIDs []string
	if len(sourceFilter) > 0 {
		activeIDs = config.NormalizeScraperSources(sourceFilter)
	} else {
		activeIDs = c.EnabledSources()
	}

	if len(activeIDs) == 0 {
		return SearchReport{Items: []BookCandidate{}, QueriedSources: []string{}}, nil
	}

	if err := c.throttle(ctx); err != nil {
		return SearchReport{}, err
	}

	qAuthor := strings.TrimSpace(author)
	qNarrator := strings.TrimSpace(narrator)
	orderIndex := make(map[string]int, len(activeIDs))
	for i, id := range activeIDs {
		orderIndex[id] = i
	}

	type providerResult struct {
		id    string
		items []BookCandidate
		err   error
	}

	resCh := make(chan providerResult, len(activeIDs))
	var wg sync.WaitGroup
	for _, id := range activeIDs {
		p, ok := c.providers[id]
		if !ok || p == nil {
			continue
		}
		wg.Add(1)
		go func(id string, p Provider) {
			defer wg.Done()
			pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			limit := 6
			if id == "douban" || id == "applebooks" {
				limit = 4
			}
			items, err := p.Search(pCtx, SearchQuery{
				Title:    qTitle,
				Author:   qAuthor,
				Narrator: qNarrator,
				Limit:    limit,
			})
			resCh <- providerResult{id: id, items: items, err: err}
		}(id, p)
	}
	wg.Wait()
	close(resCh)

	var all []BookCandidate
	sourceErrors := make(map[string]string)
	queried := make([]string, 0, len(activeIDs))
	queriedSet := make(map[string]bool, len(activeIDs))

	for res := range resCh {
		if !queriedSet[res.id] {
			queriedSet[res.id] = true
			queried = append(queried, res.id)
		}
		if res.err != nil {
			sourceErrors[res.id] = res.err.Error()
			log.Printf("scraper [%s] search %q failed: %v", res.id, qTitle, res.err)
			continue
		}
		for i := range res.items {
			res.items[i].Confidence = scoreBookCandidate(qTitle, qAuthor, qNarrator, res.items[i])
			all = append(all, res.items[i])
		}
	}

	sort.SliceStable(queried, func(i, j int) bool {
		return orderIndex[queried[i]] < orderIndex[queried[j]]
	})

	sort.SliceStable(all, func(i, j int) bool {
		if all[i].Confidence != all[j].Confidence {
			return all[i].Confidence > all[j].Confidence
		}
		oi, okI := orderIndex[all[i].Source]
		oj, okJ := orderIndex[all[j].Source]
		if okI && okJ && oi != oj {
			return oi < oj
		}
		return false
	})

	if all == nil {
		all = []BookCandidate{}
	}
	rep := SearchReport{
		Items:          all,
		QueriedSources: queried,
	}
	if len(sourceErrors) > 0 {
		rep.SourceErrors = sourceErrors
	}
	return rep, nil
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
	rawURL = normalizeCoverURL(rawURL)
	if rawURL == "" {
		return nil, fmt.Errorf("empty cover url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", defaultBrowserUA)
	switch {
	case strings.Contains(rawURL, "doubanio.com"):
		req.Header.Set("Referer", "https://book.douban.com/")
	case strings.Contains(rawURL, "missevan.com") || strings.Contains(rawURL, "maoercdn.com"):
		req.Header.Set("Referer", "https://www.missevan.com/")
	case strings.Contains(rawURL, "lrts.me"):
		req.Header.Set("Referer", "https://www.lrts.me/")
	}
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
	case len([]rune(nt)) >= 4 && strings.HasPrefix(ct, nt):
		score += 60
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
	reNormPunct  = regexp.MustCompile(`[\s\-_·.,，。！？!?:：;；"'“”‘’\(\)（）\[\]【】《》<>|｜]+`)
	reHTMLTags   = regexp.MustCompile(`<[^>]+>`)
	reMultiSpace = regexp.MustCompile(`\s+`)
)

func normalizeBookTerm(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return reNormPunct.ReplaceAllString(s, "")
}

func stripHTML(s string) string {
	s = reHTMLTags.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = reMultiSpace.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}

func normalizeCoverURL(raw string) string {
	u := strings.TrimSpace(raw)
	if strings.HasPrefix(u, "//") {
		return "https:" + u
	}
	return u
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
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
