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
