package podcast

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/media"
)

func TestParseFeedAndHelpers(t *testing.T) {
	rssXML := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd" xmlns:content="http://purl.org/rss/1.0/modules/content/">
  <channel>
    <title>测试独立播客 &amp; 归档</title>
    <link>https://example.com/show</link>
    <description><![CDATA[<p>第一段简介</p><p>第二段简介</p>]]></description>
    <language>zh-cn</language>
    <itunes:author>主播老王</itunes:author>
    <itunes:category text="Technology" />
    <itunes:explicit>yes</itunes:explicit>
    <itunes:image href="https://example.com/cover.jpg" />
    <item>
      <guid>ep-guid-002</guid>
      <title>第 2 期：技术漫谈</title>
      <pubDate>Mon, 02 Dec 2024 10:00:00 +0800</pubDate>
      <itunes:duration>1:02:03</itunes:duration>
      <itunes:season>2</itunes:season>
      <itunes:episode>5</itunes:episode>
      <content:encoded><![CDATA[<p>本期聊 <strong>NAS</strong></p><script>alert(1)</script><p>第二行</p>]]></content:encoded>
      <enclosure url="https://example.com/ep2.mp3?token=abc" length="2048" type="audio/mpeg" />
    </item>
    <item>
      <title>第 1 期：无 GUID 回退</title>
      <pubDate>2024-11-30</pubDate>
      <itunes:duration>45:30</itunes:duration>
      <description>简单文本介绍</description>
      <enclosure url="https://example.com/ep1.m4a" length="1024" type="audio/mp4" />
    </item>
    <item>
      <title>非音频公告</title>
      <description>仅文字</description>
    </item>
  </channel>
</rss>`

	feed, err := ParseFeed(strings.NewReader(rssXML))
	if err != nil {
		t.Fatalf("ParseFeed error: %v", err)
	}
	if feed.Title != "测试独立播客 & 归档" || feed.Author != "主播老王" || !feed.Explicit {
		t.Fatalf("unexpected channel meta: %+v", feed)
	}
	if feed.ImageURL != "https://example.com/cover.jpg" {
		t.Fatalf("unexpected image: %s", feed.ImageURL)
	}
	if len(feed.Episodes) != 2 {
		t.Fatalf("expected 2 audio episodes, got %d", len(feed.Episodes))
	}

	ep2 := feed.Episodes[0]
	if ep2.GUID != "ep-guid-002" || ep2.Duration != 3723 || ep2.Season != 2 || ep2.EpisodeNum != 5 {
		t.Fatalf("unexpected ep2: %+v", ep2)
	}
	if strings.Contains(ep2.Summary, "alert") || !strings.Contains(ep2.Summary, "本期聊 NAS") {
		t.Fatalf("unexpected sanitized summary: %q", ep2.Summary)
	}

	ep1 := feed.Episodes[1]
	if ep1.GUID != "https://example.com/ep1.m4a" || ep1.Duration != 2730 || ep1.PublishedAt == 0 {
		t.Fatalf("unexpected ep1 fallback: %+v", ep1)
	}
}

func TestOPMLRoundTrip(t *testing.T) {
	pods := []db.Podcast{
		{Title: "Pod A", FeedURL: "https://a.example.com/rss.xml", Link: "https://a.example.com"},
		{Title: "Pod B", FeedURL: "https://b.example.com/feed", Link: "https://b.example.com"},
	}
	data, err := BuildOPML(pods)
	if err != nil {
		t.Fatalf("BuildOPML: %v", err)
	}
	outlines, err := ParseOPML(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ParseOPML: %v", err)
	}
	if len(outlines) != 2 || outlines[0].FeedURL != pods[0].FeedURL || outlines[1].Title != pods[1].Title {
		t.Fatalf("unexpected OPML outlines: %+v", outlines)
	}
}

func TestSubscribeArchiveAndPreserveRemovedEpisode(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{
		Port:       "4534",
		BookDir:    filepath.Join(tmp, "audiobooks"),
		PodcastDir: filepath.Join(tmp, "podcasts"),
		DataDir:    filepath.Join(tmp, "data"),
		AdminUser:  "admin",
		AdminPass:  "admin123",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	key, err := crypto.LoadOrCreateKey(cfg.SecretKeyPath())
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	store, err := db.Open(cfg.DBPath(), key, cfg)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	var feedPhase atomic.Int32
	audioPayload := bytes.Repeat([]byte("ID3AUDIOBYTES"), 128)
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rss.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			if feedPhase.Load() == 0 {
				_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>防下架电台</title>
    <itunes:author>测试主播</itunes:author>
    <item>
      <guid>ep-1</guid>
      <title>第一期（即将下架）</title>
      <pubDate>Sun, 01 Dec 2024 10:00:00 +0800</pubDate>
      <enclosure url="%s/ep1.mp3" length="%d" type="audio/mpeg" />
    </item>
  </channel>
</rss>`, srvURL, len(audioPayload))
			} else {
				// Simulate ep-1 removed from remote feed and ep-2 added
				_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>防下架电台</title>
    <itunes:author>测试主播</itunes:author>
    <item>
      <guid>ep-2</guid>
      <title>第二期（新更新）</title>
      <pubDate>Tue, 03 Dec 2024 10:00:00 +0800</pubDate>
      <enclosure url="%s/ep2.mp3" length="%d" type="audio/mpeg" />
    </item>
  </channel>
</rss>`, srvURL, len(audioPayload))
			}
		case "/ep1.mp3", "/ep2.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			http.ServeContent(w, r, "ep.mp3", time.Unix(1700000000, 0), bytes.NewReader(audioPayload))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	bgCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mm := media.NewManager(cfg)
	mgr := NewManager(cfg, store, mm, bgCtx)

	autoDl := true
	pod, already, err := mgr.Subscribe(bgCtx, SubscribeRequest{
		FeedURL:              srv.URL + "/rss.xml",
		AutoDownload:         &autoDl,
		InitialDownloadCount: 1,
	})
	if err != nil || already {
		t.Fatalf("Subscribe failed: err=%v already=%v", err, already)
	}

	// Wait for ep-1 download to complete
	deadline := time.Now().Add(5 * time.Second)
	var ep1 *db.PodcastEpisode
	for time.Now().Before(deadline) {
		eps, _, _ := store.ListPodcastEpisodes(bgCtx, pod.ID, "admin", db.PodcastEpisodeQuery{Limit: 10})
		if len(eps) == 1 && eps[0].DownloadStatus == "downloaded" {
			ep1 = &eps[0]
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if ep1 == nil {
		t.Fatalf("ep-1 did not finish downloading in time")
	}
	ep1Abs := filepath.Join(cfg.EffectivePodcastDir(), filepath.FromSlash(ep1.RelPath))
	if _, err := os.Stat(ep1Abs); err != nil {
		t.Fatalf("archived ep-1 file missing at %s: %v", ep1Abs, err)
	}

	// Phase 2: remote RSS removes ep-1 and publishes ep-2
	feedPhase.Store(1)
	res, err := mgr.RefreshPodcast(bgCtx, pod.ID)
	if err != nil {
		t.Fatalf("RefreshPodcast failed: %v", err)
	}
	if res.NewEpisodes != 1 {
		t.Fatalf("expected 1 new episode, got %d", res.NewEpisodes)
	}

	// Wait for ep-2 download to complete
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		eps, total, _ := store.ListPodcastEpisodes(bgCtx, pod.ID, "admin", db.PodcastEpisodeQuery{Limit: 10})
		if total == 2 && eps[0].DownloadStatus == "downloaded" && eps[1].DownloadStatus == "downloaded" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	eps, total, err := store.ListPodcastEpisodes(bgCtx, pod.ID, "admin", db.PodcastEpisodeQuery{Limit: 10})
	if err != nil || total != 2 {
		t.Fatalf("expected both ep-2 and archived ep-1 preserved, total=%d err=%v", total, err)
	}
	if eps[0].GUID != "ep-2" || eps[1].GUID != "ep-1" {
		t.Fatalf("unexpected episodes order: %+v", eps)
	}
	if _, err := os.Stat(ep1Abs); err != nil {
		t.Fatalf("ep-1 local file should still exist after remote removal: %v", err)
	}

	// Test proxy remote audio with Range header for an undownloaded episode
	proxyEp := &db.PodcastEpisode{
		ID:            "pep-proxy",
		AudioURL:      srv.URL + "/ep2.mp3",
		EnclosureType: "audio/mpeg",
	}
	req := httptest.NewRequest(http.MethodGet, "/stream", nil)
	req.Header.Set("Range", "bytes=0-15")
	rec := httptest.NewRecorder()
	mgr.ProxyRemoteAudio(rec, req, proxyEp)
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("expected 206 from ProxyRemoteAudio, got %d", rec.Code)
	}
	outBody, _ := io.ReadAll(rec.Result().Body)
	if len(outBody) != 16 {
		t.Fatalf("expected 16 bytes from Range proxy, got %d", len(outBody))
	}
}

func TestPreviewFeedAndAnnotateSearchResults(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{
		Port:       "4534",
		BookDir:    filepath.Join(tmp, "audiobooks"),
		PodcastDir: filepath.Join(tmp, "podcasts"),
		DataDir:    filepath.Join(tmp, "data"),
		AdminUser:  "admin",
		AdminPass:  "admin123",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	key, err := crypto.LoadOrCreateKey(cfg.SecretKeyPath())
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	store, err := db.Open(cfg.DBPath(), key, cfg)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/feed.xml":
			w.Header().Set("Content-Type", "application/rss+xml")
			var items strings.Builder
			for i := 12; i >= 1; i-- {
				_, _ = fmt.Fprintf(&items, `
    <item>
      <guid>ep-%02d</guid>
      <title>第 %d 期</title>
      <pubDate>Mon, %02d Dec 2024 10:00:00 +0800</pubDate>
      <enclosure url="%s/ep%d.mp3" length="1024" type="audio/mpeg" />
    </item>`, i, i, i, srvURL, i)
			}
			_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>加州101</title>
    <link>https://example.com/ca101</link>
    <description>加州生活漫谈</description>
    <itunes:author>加州101主播</itunes:author>
    %s
  </channel>
</rss>`, items.String())
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	bgCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr := NewManager(cfg, store, media.NewManager(cfg), bgCtx)

	feedURL := srv.URL + "/feed.xml"
	preview, err := mgr.PreviewFeed(bgCtx, feedURL)
	if err != nil {
		t.Fatalf("PreviewFeed failed: %v", err)
	}
	if preview.Link != "https://example.com/ca101" {
		t.Fatalf("expected Link to be populated, got %q", preview.Link)
	}
	if preview.EpisodeCount != 12 || len(preview.Episodes) != 10 {
		t.Fatalf("expected EpisodeCount=12 and 10 preview episodes, got count=%d len=%d", preview.EpisodeCount, len(preview.Episodes))
	}
	if preview.AlreadyAdded || preview.ExistingID != "" {
		t.Fatalf("expected unsubscribed preview before Subscribe, got already=%v id=%q", preview.AlreadyAdded, preview.ExistingID)
	}

	// Subscribe with InitialDownloadCount=0 so no background download runs.
	autoDl := false
	pod, already, err := mgr.Subscribe(bgCtx, SubscribeRequest{
		FeedURL:              feedURL,
		AutoDownload:         &autoDl,
		InitialDownloadCount: 0,
	})
	if err != nil || already {
		t.Fatalf("Subscribe failed: err=%v already=%v", err, already)
	}

	previewAfter, err := mgr.PreviewFeed(bgCtx, feedURL)
	if err != nil {
		t.Fatalf("PreviewFeed after subscribe failed: %v", err)
	}
	if !previewAfter.AlreadyAdded || previewAfter.ExistingID != pod.ID {
		t.Fatalf("expected AlreadyAdded=true ExistingID=%q, got already=%v id=%q", pod.ID, previewAfter.AlreadyAdded, previewAfter.ExistingID)
	}

	annotated := mgr.annotateSearchResults(bgCtx, []SearchResult{
		{Title: "加州101 (匹配)", FeedURL: strings.ToUpper(feedURL) + "/"},
		{Title: "同名另一个播客", FeedURL: "https://other.example.com/feed.xml"},
	})
	if !annotated[0].AlreadyAdded || annotated[0].ExistingID != pod.ID {
		t.Fatalf("expected first result annotated as subscribed (%q), got %+v", pod.ID, annotated[0])
	}
	if annotated[1].AlreadyAdded || annotated[1].ExistingID != "" {
		t.Fatalf("expected second result unsubscribed, got %+v", annotated[1])
	}
}

func TestPodcastDownloadCountsAndFailedFilter(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{
		Port:       "4534",
		BookDir:    filepath.Join(tmp, "audiobooks"),
		PodcastDir: filepath.Join(tmp, "podcasts"),
		DataDir:    filepath.Join(tmp, "data"),
		AdminUser:  "admin",
		AdminPass:  "admin123",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	key, err := crypto.LoadOrCreateKey(cfg.SecretKeyPath())
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	store, err := db.Open(cfg.DBPath(), key, cfg)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	pod := &db.Podcast{
		ID:      "pod_counts_test",
		FeedURL: "https://example.com/counts.xml",
		Title:   "状态计数播客",
	}
	if err := store.UpsertPodcast(ctx, pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}

	eps := []db.PodcastEpisode{
		{GUID: "g1", Title: "Ep 1", AudioURL: "https://example.com/1.mp3", PublishedAt: 100},
		{GUID: "g2", Title: "Ep 2", AudioURL: "https://example.com/2.mp3", PublishedAt: 200},
		{GUID: "g3", Title: "Ep 3", AudioURL: "https://example.com/3.mp3", PublishedAt: 300},
		{GUID: "g4", Title: "Ep 4", AudioURL: "https://example.com/4.mp3", PublishedAt: 400},
	}
	if _, err := store.UpsertPodcastEpisodes(ctx, pod.ID, eps); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	listed, total, err := store.ListPodcastEpisodes(ctx, pod.ID, "admin", db.PodcastEpisodeQuery{Limit: 10, Order: "asc"})
	if err != nil || total != 4 {
		t.Fatalf("ListPodcastEpisodes: err=%v total=%d", err, total)
	}

	if err := store.UpdatePodcastEpisodeDownloadState(ctx, listed[0].ID, "downloading", ""); err != nil {
		t.Fatalf("set downloading: %v", err)
	}
	if err := store.UpdatePodcastEpisodeDownloadState(ctx, listed[1].ID, "queued", ""); err != nil {
		t.Fatalf("set queued 1: %v", err)
	}
	if err := store.UpdatePodcastEpisodeDownloadState(ctx, listed[2].ID, "queued", ""); err != nil {
		t.Fatalf("set queued 2: %v", err)
	}
	if err := store.UpdatePodcastEpisodeDownloadState(ctx, listed[3].ID, "failed", "HTTP 403 Forbidden"); err != nil {
		t.Fatalf("set failed: %v", err)
	}

	pods, err := store.ListPodcasts(ctx, db.PodcastFilter{})
	if err != nil || len(pods) != 1 {
		t.Fatalf("ListPodcasts: err=%v len=%d", err, len(pods))
	}
	if pods[0].DownloadingCount != 1 || pods[0].QueuedCount != 2 || pods[0].FailedCount != 1 {
		t.Fatalf("unexpected ListPodcasts counts: downloading=%d queued=%d failed=%d",
			pods[0].DownloadingCount, pods[0].QueuedCount, pods[0].FailedCount)
	}

	gotPod, err := store.GetPodcastByID(ctx, pod.ID)
	if err != nil || gotPod == nil {
		t.Fatalf("GetPodcastByID: err=%v pod=%v", err, gotPod)
	}
	if gotPod.DownloadingCount != 1 || gotPod.QueuedCount != 2 || gotPod.FailedCount != 1 {
		t.Fatalf("unexpected GetPodcastByID counts: downloading=%d queued=%d failed=%d",
			gotPod.DownloadingCount, gotPod.QueuedCount, gotPod.FailedCount)
	}

	failedEps, failedTotal, err := store.ListPodcastEpisodes(ctx, pod.ID, "admin", db.PodcastEpisodeQuery{
		Status: "failed",
		Limit:  10,
	})
	if err != nil || failedTotal != 1 || len(failedEps) != 1 {
		t.Fatalf("ListPodcastEpisodes(failed): err=%v total=%d len=%d", err, failedTotal, len(failedEps))
	}
	if failedEps[0].ID != listed[3].ID || failedEps[0].DownloadError != "HTTP 403 Forbidden" {
		t.Fatalf("unexpected failed episode: %+v", failedEps[0])
	}

	mgr := &Manager{
		Cfg:             cfg,
		Store:           store,
		Media:           media.NewManager(cfg),
		BaseCtx:         ctx,
		activeDownloads: make(map[string]*ActiveDownload),
		queuedSet:       make(map[string]bool),
	}
	snap := mgr.GetDownloadStatus(ctx)
	if snap.QueuedCount != 2 || snap.QueuedByPodcast[pod.ID] != 2 {
		t.Fatalf("unexpected QueuedByPodcast snapshot: queued=%d map=%+v", snap.QueuedCount, snap.QueuedByPodcast)
	}
}

func TestParseFeedCommaEpisodeAndTruncatedCDATA(t *testing.T) {
	// 1. Comma-formatted itunes:episode/season and truncated CDATA after at least one complete episode.
	truncatedRSS := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
  <channel>
    <title>商界早知道测试</title>
    <item>
      <guid>ep-1403</guid>
      <title>第 1403 期</title>
      <itunes:episode>1,403</itunes:episode>
      <itunes:season>1,002</itunes:season>
      <enclosure url="https://example.com/1403.m4a" type="audio/x-m4a" length="1234" />
    </item>
    <item>
      <guid>ep-1402</guid>
      <title>第 1402 期（尾部被截断）</title>
      <enclosure url="https://example.com/1402.m4a" type="audio/x-m4a" length="1234" />
      <description><![CDATA[<p>这段 CDATA 在闭合前被截断了`

	feed, err := ParseFeed(strings.NewReader(truncatedRSS))
	if err != nil {
		t.Fatalf("expected truncated RSS with complete episode to recover, got error: %v", err)
	}
	if len(feed.Episodes) != 1 {
		t.Fatalf("expected 1 complete episode and discarded incomplete tail, got %d", len(feed.Episodes))
	}
	if feed.Episodes[0].EpisodeNum != 1403 || feed.Episodes[0].Season != 1002 {
		t.Fatalf("expected EpisodeNum=1403 Season=1002, got EpisodeNum=%d Season=%d",
			feed.Episodes[0].EpisodeNum, feed.Episodes[0].Season)
	}

	// 2. Truncated CDATA before any complete episode must still fail.
	noEpTruncated := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>空单集截断</title>
    <item>
      <title>第一期未闭合</title>
      <enclosure url="https://example.com/1.mp3" type="audio/mpeg" />
      <description><![CDATA[没有结束`
	if _, err := ParseFeed(strings.NewReader(noEpTruncated)); err == nil {
		t.Fatalf("expected error when RSS truncates before any complete episode")
	}
}

func TestFetchLargeRSSFeedOver16MiB(t *testing.T) {
	// Build a valid RSS feed larger than the previous 16 MiB cap (~18 MiB).
	padding := strings.Repeat("商界早知道测试内容填充文本。", 300)
	itemTpl := fmt.Sprintf(`    <item>
      <guid>ep-%%d</guid>
      <title>单集 %%d</title>
      <description><![CDATA[<p>%s</p>]]></description>
      <enclosure url="https://example.com/ep-%%d.m4a" type="audio/x-m4a" length="1024" />
    </item>
`, padding)

	var body bytes.Buffer
	body.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>超大播客源</title>`)
	const totalItems = 1500
	for i := 1; i <= totalItems; i++ {
		fmt.Fprintf(&body, itemTpl, i, i, i)
	}
	body.WriteString(`</channel></rss>`)

	if body.Len() <= 16*1024*1024 {
		t.Fatalf("expected test RSS > 16 MiB, got %d bytes", body.Len())
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		_, _ = w.Write(body.Bytes())
	}))
	defer srv.Close()

	mgr := &Manager{BaseCtx: context.Background()}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client := mgr.BuildHTTPClient(ctx, feedFetchTimeout)
	_, parsed, _, _, _, err := mgr.fetchRSSFeed(ctx, client, srv.URL+"/feed.xml", "", "")
	if err != nil {
		t.Fatalf("fetchRSSFeed failed on >16MiB feed: %v", err)
	}
	if len(parsed.Episodes) != totalItems {
		t.Fatalf("expected %d episodes, got %d", totalItems, len(parsed.Episodes))
	}
}

func TestSubscribeMarksOlderEpisodesFinished(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{
		Port:       "4534",
		BookDir:    filepath.Join(tmp, "audiobooks"),
		PodcastDir: filepath.Join(tmp, "podcasts"),
		DataDir:    filepath.Join(tmp, "data"),
		AdminUser:  "admin",
		AdminPass:  "admin123",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	key, err := crypto.LoadOrCreateKey(cfg.SecretKeyPath())
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	store, err := db.Open(cfg.DBPath(), key, cfg)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	buildRSS := func(title string) string {
		var b bytes.Buffer
		fmt.Fprintf(&b, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd"><channel><title>%s</title>`, title)
		pubDates := []string{
			"Fri, 05 Dec 2025 10:00:00 +0800",
			"Thu, 04 Dec 2025 10:00:00 +0800",
			"Wed, 03 Dec 2025 10:00:00 +0800",
			"Tue, 02 Dec 2025 10:00:00 +0800",
			"Mon, 01 Dec 2025 10:00:00 +0800",
		}
		for i, pd := range pubDates {
			num := 5 - i
			fmt.Fprintf(&b, `<item><guid>ep-%d</guid><title>第%d期</title><pubDate>%s</pubDate><itunes:duration>05:00</itunes:duration><enclosure url="https://example.com/%s-%d.mp3" length="1024" type="audio/mpeg" /></item>`,
				num, num, pd, title, num)
		}
		b.WriteString(`</channel></rss>`)
		return b.String()
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		switch r.URL.Path {
		case "/feed1.xml":
			_, _ = w.Write([]byte(buildRSS("测试播客1")))
		case "/feed2.xml":
			_, _ = w.Write([]byte(buildRSS("测试播客2")))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	bgCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr := NewManager(cfg, store, media.NewManager(cfg), bgCtx)

	autoDl := false
	keep2 := 2
	pod1, already, err := mgr.Subscribe(bgCtx, SubscribeRequest{
		FeedURL:              srv.URL + "/feed1.xml",
		AutoDownload:         &autoDl,
		InitialDownloadCount: 0,
		InitialUnplayedCount: &keep2,
		Username:             "admin",
	})
	if err != nil || already {
		t.Fatalf("Subscribe feed1 failed: err=%v already=%v", err, already)
	}

	unplayed, unplayedTotal, err := store.ListLatestPodcastEpisodes(bgCtx, "admin", db.PodcastLatestFilter{
		Filter: "unplayed",
		Limit:  20,
	})
	if err != nil {
		t.Fatalf("ListLatestPodcastEpisodes failed: %v", err)
	}
	if unplayedTotal != 2 || len(unplayed) != 2 {
		t.Fatalf("expected 2 unplayed episodes, got total=%d len=%d", unplayedTotal, len(unplayed))
	}
	if unplayed[0].GUID != "ep-5" || unplayed[1].GUID != "ep-4" {
		t.Fatalf("expected newest 2 episodes unplayed (ep-5, ep-4), got %s, %s", unplayed[0].GUID, unplayed[1].GUID)
	}

	finished, finishedTotal, err := store.ListPodcastEpisodes(bgCtx, pod1.ID, "admin", db.PodcastEpisodeQuery{
		Status: "finished",
		Limit:  20,
	})
	if err != nil {
		t.Fatalf("ListPodcastEpisodes finished failed: %v", err)
	}
	if finishedTotal != 3 || len(finished) != 3 {
		t.Fatalf("expected 3 finished episodes, got total=%d len=%d", finishedTotal, len(finished))
	}

	keepAll := -1
	pod2, already2, err := mgr.Subscribe(bgCtx, SubscribeRequest{
		FeedURL:              srv.URL + "/feed2.xml",
		AutoDownload:         &autoDl,
		InitialDownloadCount: 0,
		InitialUnplayedCount: &keepAll,
		Username:             "admin",
	})
	if err != nil || already2 {
		t.Fatalf("Subscribe feed2 failed: err=%v already=%v", err, already2)
	}
	fin2, fin2Total, err := store.ListPodcastEpisodes(bgCtx, pod2.ID, "admin", db.PodcastEpisodeQuery{
		Status: "finished",
		Limit:  20,
	})
	if err != nil {
		t.Fatalf("ListPodcastEpisodes feed2 finished failed: %v", err)
	}
	if fin2Total != 0 || len(fin2) != 0 {
		t.Fatalf("expected 0 finished episodes when InitialUnplayedCount=-1, got total=%d", fin2Total)
	}
}

func TestAcquireEpisodeAudioLocalYouTubeAndRemote(t *testing.T) {
	tmp := t.TempDir()
	podDir := filepath.Join(tmp, "podcasts")
	if err := os.MkdirAll(filepath.Join(podDir, "show"), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	cfg := config.Config{PodcastDir: podDir}
	mgr := NewManager(cfg, nil, media.NewManager(cfg), context.Background(), WithWorkers(0))
	t.Cleanup(mgr.Close)

	// 1. Local archived file returned zero-copy
	localRel := "show/ep1.mp3"
	localAbs := filepath.Join(podDir, localRel)
	if err := os.WriteFile(localAbs, []byte("local-mp3-data"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	gotPath, gotCT, err := mgr.AcquireEpisodeAudio(context.Background(), &db.PodcastEpisode{
		ID:             "ep-local",
		DownloadStatus: "downloaded",
		RelPath:        localRel,
		ContentType:    "audio/mpeg",
	}, filepath.Join(tmp, "dst-local"))
	if err != nil || gotPath != localAbs || gotCT != "audio/mpeg" {
		t.Fatalf("expected local zero-copy path=%s ct=audio/mpeg, got path=%s ct=%s err=%v", localAbs, gotPath, gotCT, err)
	}

	// 2. Undownloaded YouTube episode fetched via yt-dlp seam
	origLookup, origRun := ytDlpLookup, ytDlpRun
	t.Cleanup(func() {
		ytDlpLookup = origLookup
		ytDlpRun = origRun
	})
	ytDlpLookup = func() string { return "/mock/bin/yt-dlp" }
	ytDlpRun = func(_ context.Context, _ string, args ...string) (string, string, error) {
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "-o" {
				outPath := strings.Replace(args[i+1], "%(ext)s", "m4a", 1)
				if err := os.WriteFile(outPath, []byte("yt-m4a-bytes"), 0o600); err != nil {
					return "", "", err
				}
			}
		}
		return "", "", nil
	}
	ytPath, ytCT, err := mgr.AcquireEpisodeAudio(context.Background(), &db.PodcastEpisode{
		ID:             "ep-yt",
		DownloadStatus: "none",
		AudioURL:       "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
	}, filepath.Join(tmp, "dst-yt"))
	if err != nil || !strings.HasSuffix(ytPath, ".m4a") || ytCT != "audio/mp4" {
		t.Fatalf("expected youtube m4a audio, got path=%s ct=%s err=%v", ytPath, ytCT, err)
	}

	// 3. Undownloaded remote HTTP audio downloaded into dstDir
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg; charset=utf-8")
		_, _ = w.Write([]byte("remote-mp3-bytes"))
	}))
	defer srv.Close()
	remPath, remCT, err := mgr.AcquireEpisodeAudio(context.Background(), &db.PodcastEpisode{
		ID:             "ep-remote",
		DownloadStatus: "none",
		AudioURL:       srv.URL + "/ep.mp3",
	}, filepath.Join(tmp, "dst-rem"))
	if err != nil || !strings.HasSuffix(remPath, ".mp3") || remCT != "audio/mpeg" {
		t.Fatalf("expected remote mp3 audio, got path=%s ct=%s err=%v", remPath, remCT, err)
	}
	data, _ := os.ReadFile(remPath)
	if string(data) != "remote-mp3-bytes" {
		t.Fatalf("unexpected remote bytes: %q", string(data))
	}
}

func TestManagerCloseLifecycle(t *testing.T) {
	cfg := config.Config{PodcastDir: t.TempDir()}
	mgr := NewManager(cfg, nil, media.NewManager(cfg), context.Background(), WithWorkers(2))
	mgr.Close()
	mgr.Close() // idempotent
}

func TestDownloadEpisodeParityHTTPAndYouTube(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Config{
		Port:       "4534",
		BookDir:    filepath.Join(tmp, "books"),
		PodcastDir: filepath.Join(tmp, "podcasts"),
		DataDir:    filepath.Join(tmp, "data"),
		AdminUser:  "admin",
		AdminPass:  "admin123",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	key, err := crypto.LoadOrCreateKey(cfg.SecretKeyPath())
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	store, err := db.Open(cfg.DBPath(), key, cfg)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	ctx := context.Background()
	mgr := NewManager(cfg, store, media.NewManager(cfg), ctx, WithWorkers(0))
	t.Cleanup(mgr.Close)

	pod := &db.Podcast{
		ID:      "pod-parity",
		FeedURL: "https://example.com/parity.xml",
		Title:   "一致性测试播客",
		RelDir:  "parity-show",
	}
	if err := store.UpsertPodcast(ctx, pod); err != nil {
		t.Fatalf("UpsertPodcast: %v", err)
	}

	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("fake-webm-bytes"))
	}))
	defer httpSrv.Close()

	httpEp := db.PodcastEpisode{
		ID:          "ep-http-webm",
		PodcastID:   pod.ID,
		GUID:        "g-http-webm",
		Title:       "HTTP WebM 单集",
		AudioURL:    httpSrv.URL + "/episode.webm",
		Duration:    420,
		PublishedAt: 1700000001,
	}
	ytEp := db.PodcastEpisode{
		ID:          "ep-yt-webm",
		PodcastID:   pod.ID,
		GUID:        "g-yt-webm",
		Title:       "YouTube WebM 单集",
		AudioURL:    "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		Duration:    420,
		PublishedAt: 1700000002,
	}
	if _, err := store.UpsertPodcastEpisodes(ctx, pod.ID, []db.PodcastEpisode{httpEp, ytEp}); err != nil {
		t.Fatalf("UpsertPodcastEpisodes: %v", err)
	}

	origLookup, origRun := ytDlpLookup, ytDlpRun
	t.Cleanup(func() {
		ytDlpLookup = origLookup
		ytDlpRun = origRun
	})
	ytDlpLookup = func() string { return "/mock/bin/yt-dlp" }
	ytDlpRun = func(_ context.Context, _ string, args ...string) (string, string, error) {
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "-o" {
				outPath := strings.Replace(args[i+1], "%(ext)s", "webm", 1)
				if err := os.WriteFile(outPath, []byte("fake-yt-webm-bytes"), 0o600); err != nil {
					return "", "", err
				}
			}
		}
		return "", "", nil
	}

	// 1. Both HTTP and YouTube .webm archives yield identical MIME, suffix, and duration fallback.
	if err := mgr.downloadEpisode(ctx, pod, &httpEp); err != nil {
		t.Fatalf("downloadEpisode HTTP .webm: %v", err)
	}
	if err := mgr.downloadEpisode(ctx, pod, &ytEp); err != nil {
		t.Fatalf("downloadEpisode YouTube .webm: %v", err)
	}

	gotHTTP, err := store.GetPodcastEpisodeByID(ctx, httpEp.ID, "")
	if err != nil || gotHTTP == nil {
		t.Fatalf("GetPodcastEpisodeByID http: %+v err=%v", gotHTTP, err)
	}
	gotYT, err := store.GetPodcastEpisodeByID(ctx, ytEp.ID, "")
	if err != nil || gotYT == nil {
		t.Fatalf("GetPodcastEpisodeByID yt: %+v err=%v", gotYT, err)
	}
	for label, ep := range map[string]*db.PodcastEpisode{"http": gotHTTP, "yt": gotYT} {
		if ep.DownloadStatus != "downloaded" || ep.Suffix != "webm" || ep.ContentType != "audio/webm" || ep.Duration != 420 {
			t.Fatalf("%s parity mismatch: status=%s suffix=%s ct=%s dur=%d",
				label, ep.DownloadStatus, ep.Suffix, ep.ContentType, ep.Duration)
		}
	}

	// 2. fetchRemoteAudioToFile enforces maxBytes and cleans up temp files on overflow.
	limitDir := filepath.Join(tmp, "limit-dst")
	if _, err := mgr.fetchRemoteAudioToFile(ctx, &httpEp, httpSrv.URL+"/episode.webm", fetchAudioOptions{
		dstDir:     limitDir,
		tempPrefix: "lim-test",
		maxBytes:   4,
	}); err == nil {
		t.Fatalf("expected error when response exceeds maxBytes")
	}
	entries, err := os.ReadDir(limitDir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("expected no leaked temp files in %s, got %v err=%v", limitDir, entries, err)
	}
}
