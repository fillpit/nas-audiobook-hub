package podcast

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/media"
)

func TestExtractCanonicalAndDetectPlatform(t *testing.T) {
	shareText := "推荐你听《随机波动》：https://www.xiaoyuzhoufm.com/episode/65a1b2c3d4e5f60718293a4b?s=eyJ1IjogIjEyMyJ9，真的不错！"
	gotURL, ok := ExtractURLFromText(shareText)
	if !ok || gotURL != "https://www.xiaoyuzhoufm.com/episode/65a1b2c3d4e5f60718293a4b?s=eyJ1IjogIjEyMyJ9" {
		t.Fatalf("ExtractURLFromText unexpected: ok=%v url=%q", ok, gotURL)
	}
	if c := CanonicalizeURL(gotURL); c != "https://www.xiaoyuzhoufm.com/episode/65a1b2c3d4e5f60718293a4b" {
		t.Fatalf("CanonicalizeURL xiaoyuzhou unexpected: %q", c)
	}

	cases := []struct {
		raw      string
		wantCan  string
		wantPlat string
	}{
		{"https://podcasts.apple.com/cn/podcast/foo/id123456789?i=999&mt=2", "https://podcasts.apple.com/cn/podcast/foo/id123456789?i=999", PlatformApple},
		{"https://open.spotify.com/episode/abc123?si=xyz", "https://open.spotify.com/episode/abc123", PlatformSpotify},
		{"https://overcast.fm/+AbCdEf123", "https://overcast.fm/+AbCdEf123", PlatformOvercast},
		{"https://pca.st/abc123", "https://pca.st/abc123", PlatformPocketCasts},
		{"https://castro.fm/episode/xyz", "https://castro.fm/episode/xyz", PlatformCastro},
		{"https://example.substack.com/p/ep-1?utm_source=x", "https://example.substack.com/p/ep-1", PlatformSubstack},
		{"https://www.podbean.com/media/share/pb-123", "https://www.podbean.com/media/share/pb-123", PlatformPodbean},
		{"https://castbox.fm/episode/id1-id2", "https://castbox.fm/episode/id1-id2", PlatformCastbox},
		{"https://share.transistor.fm/s/12345678", "https://share.transistor.fm/s/12345678", PlatformTransistor},
		{"https://www.buzzsprout.com/1234/episodes/5678", "https://www.buzzsprout.com/1234/episodes/5678", PlatformBuzzsprout},
		{"https://share.snipd.com/episode/123", "https://share.snipd.com/episode/123", PlatformSnipd},
		{"https://youtu.be/dQw4w9WgXcQ?si=track", "https://www.youtube.com/watch?v=dQw4w9WgXcQ", PlatformYouTube},
		{"https://www.youtube.com/shorts/dQw4w9WgXcQ", "https://www.youtube.com/watch?v=dQw4w9WgXcQ", PlatformYouTube},
		{"https://www.youtube.com/live/dQw4w9WgXcQ", "https://www.youtube.com/watch?v=dQw4w9WgXcQ", PlatformYouTube},
		{"https://feeds.simplecast.com/abc", "https://feeds.simplecast.com/abc", PlatformRSS},
		{"https://example.com/podcast.xml", "https://example.com/podcast.xml", PlatformRSS},
		{"https://myblog.example.com/show/ep1", "https://myblog.example.com/show/ep1", PlatformWeb},
	}

	for _, tc := range cases {
		can := CanonicalizeURL(tc.raw)
		if can != tc.wantCan {
			t.Errorf("CanonicalizeURL(%q) = %q, want %q", tc.raw, can, tc.wantCan)
		}
		if plat := DetectPlatform(can); plat != tc.wantPlat {
			t.Errorf("DetectPlatform(%q) = %q, want %q", can, plat, tc.wantPlat)
		}
	}
}

func TestResolveAppleSpotifyAndWebPlatforms(t *testing.T) {
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lookup":
			id := r.URL.Query().Get("id")
			cc := r.URL.Query().Get("country")
			if id == "111222" && cc == "cn" {
				_, _ = w.Write([]byte(`{"resultCount":0,"results":[]}`))
				return
			}
			_, _ = fmt.Fprintf(w, `{"resultCount":1,"results":[{"collectionId":111222,"collectionName":"Apple Show","artistName":"Host","feedUrl":"%s/apple.xml"}]}`, srvURL)
		case "/search":
			term := r.URL.Query().Get("term")
			if strings.Contains(strings.ToLower(term), "acquired") {
				_, _ = fmt.Fprintf(w, `{"resultCount":1,"results":[{"collectionId":99,"collectionName":"Acquired","artistName":"Ben & David","feedUrl":"%s/acquired.xml","trackCount":150}]}`, srvURL)
				return
			}
			_, _ = w.Write([]byte(`{"resultCount":0,"results":[]}`))
		case "/oembed":
			_, _ = w.Write([]byte(`{"title":"NVIDIA Part II"}`))
		case "/episode/sp1":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head><title>NVIDIA Part II - Acquired | Podcast on Spotify</title></head><body></body></html>`))
		case "/show/sp2":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head><meta property="og:title" content="Acquired"><title>Acquired | Podcast on Spotify</title></head><body></body></html>`))
		case "/rss-alternate":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprintf(w, `<html><head><link type='application/rss+xml' href='/feed/show.rss' rel='alternate'></head></html>`)
		case "/jsonld-lookup":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head><script type="application/ld+json">{"@type":"PodcastEpisode","name":"Ep 1","partOfSeries":{"name":"Acquired"}}</script></head></html>`))
		case "/direct-audio":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head><meta property="og:title" content="Standalone Ep — Indie Show"></head><body><audio src="/media/ep.mp3#t=15" type="audio/mpeg"></audio></body></html>`))
		case "/substack-paywall":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><body><script>window.__DATA={"audience":"only_paid"};</script></body></html>`))
		case "/short-xyz":
			http.Redirect(w, r, srvURL+"/rss-alternate", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	oldItunes := itunesAPIBase
	oldSpotify := spotifyOEmbedBase
	itunesAPIBase = srv.URL
	spotifyOEmbedBase = srv.URL
	defer func() {
		itunesAPIBase = oldItunes
		spotifyOEmbedBase = oldSpotify
	}()

	ctx := context.Background()
	client := srv.Client()

	// Apple fallback across country
	resApple, err := ResolveSource(ctx, client, "", "https://podcasts.apple.com/cn/podcast/apple-show/id111222?i=555")
	if err != nil || resApple.FeedURL != srv.URL+"/apple.xml" {
		t.Fatalf("Apple resolve failed: res=%+v err=%v", resApple, err)
	}

	// Spotify episode -> oEmbed + HTML title -> iTunes RSS
	resSpEp, err := resolveSpotifySource(ctx, client, srv.URL+"/episode/sp1", srv.URL+"/episode/sp1")
	if err != nil || resSpEp.FeedURL != srv.URL+"/acquired.xml" {
		t.Fatalf("Spotify episode resolve failed: res=%+v err=%v", resSpEp, err)
	}

	// Spotify show -> OG title -> iTunes RSS
	resSpShow, err := resolveSpotifySource(ctx, client, srv.URL+"/show/sp2", srv.URL+"/show/sp2")
	if err != nil || resSpShow.FeedURL != srv.URL+"/acquired.xml" {
		t.Fatalf("Spotify show resolve failed: res=%+v err=%v", resSpShow, err)
	}

	// Web <link rel="alternate" type="application/rss+xml">
	resWebRSS, err := resolveWebPodcastSource(ctx, client, srv.URL+"/rss-alternate", srv.URL+"/rss-alternate", PlatformSubstack)
	if err != nil || resWebRSS.FeedURL != srv.URL+"/feed/show.rss" {
		t.Fatalf("Web alternate RSS failed: res=%+v err=%v", resWebRSS, err)
	}

	// Web JSON-LD partOfSeries -> iTunes lookup
	resJSONLD, err := resolveWebPodcastSource(ctx, client, srv.URL+"/jsonld-lookup", srv.URL+"/jsonld-lookup", PlatformPocketCasts)
	if err != nil || resJSONLD.FeedURL != srv.URL+"/acquired.xml" {
		t.Fatalf("Web JSON-LD lookup failed: res=%+v err=%v", resJSONLD, err)
	}

	// Web <audio src> direct fallback with #t= fragment stripping
	resAudio, err := resolveWebPodcastSource(ctx, client, srv.URL+"/direct-audio", srv.URL+"/direct-audio", PlatformOvercast)
	if err != nil || resAudio.ParsedFeed == nil || len(resAudio.ParsedFeed.Episodes) != 1 {
		t.Fatalf("Web direct audio fallback failed: res=%+v err=%v", resAudio, err)
	}
	if resAudio.ParsedFeed.Episodes[0].AudioURL != srv.URL+"/media/ep.mp3" {
		t.Fatalf("expected stripped fragment audio URL, got %q", resAudio.ParsedFeed.Episodes[0].AudioURL)
	}

	// Substack paywall error
	if _, err := resolveWebPodcastSource(ctx, client, srv.URL+"/substack-paywall", srv.URL+"/substack-paywall", PlatformSubstack); err == nil || !strings.Contains(err.Error(), "付费订阅") {
		t.Fatalf("expected paywall error for Substack, got %v", err)
	}

	// ExpandShortURL test with pod.link
	shortURLHosts["127.0.0.1"] = true
	defer delete(shortURLHosts, "127.0.0.1")
	if exp := ExpandShortURL(ctx, client, srv.URL+"/short-xyz"); !strings.HasSuffix(exp, "/rss-alternate") {
		t.Fatalf("ExpandShortURL unexpected: %q", exp)
	}
}

func TestXiaoyuzhouPodcastAndEpisodeParsing(t *testing.T) {
	pid := "601234567890abcdef123456"
	eid := "651234567890abcdef123456"
	eidPaid := "651234567890abcdef999999"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/podcast/" + pid:
			payload := fmt.Sprintf(`{"props":{"pageProps":{"podcast":{"pid":"%s","title":"声东击西","author":"徐涛","description":"一档关注科技与社会变化的播客","image":{"picUrl":"https://img.example.com/pod.jpg"},"episodes":[{"eid":"%s","title":"付费单集","payType":"PAY_EPISODE","isPrivateMedia":true,"duration":1200},{"eid":"%s","title":"免费第100期","description":"聊AI与音频","shownotes":"<p>聊AI与音频</p>","pubDate":"2025-01-10T08:00:00.000Z","duration":3600,"payType":"FREE","enclosure":{"url":"https://media.xyz.com/ep100.m4a"},"media":{"mimeType":"audio/mp4","size":123456}}]}}}}`, pid, eidPaid, eid)
			_, _ = fmt.Fprintf(w, `<html><head></head><body><script id="__NEXT_DATA__" type="application/json">%s</script></body></html>`, payload)
		case "/episode/" + eid:
			payload := fmt.Sprintf(`{"props":{"pageProps":{"episode":{"eid":"%s","pid":"%s","title":"免费第100期","description":"聊AI与音频","pubDate":"2025-01-10T08:00:00.000Z","duration":3600,"payType":"FREE","enclosure":{"url":"https://media.xyz.com/ep100.m4a"},"podcast":{"pid":"%s","title":"声东击西","author":"徐涛"}}}}}`, eid, pid, pid)
			_, _ = fmt.Fprintf(w, `<html><body><script id="__NEXT_DATA__" type="application/json">%s</script></body></html>`, payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldBase := xiaoyuzhouBaseURL
	xiaoyuzhouBaseURL = srv.URL
	defer func() { xiaoyuzhouBaseURL = oldBase }()

	ctx := context.Background()
	resolved, feed, err := FetchXiaoyuzhouFeed(ctx, srv.Client(), "https://www.xiaoyuzhoufm.com/episode/"+eid)
	if err != nil {
		t.Fatalf("FetchXiaoyuzhouFeed error: %v", err)
	}
	if resolved != "https://www.xiaoyuzhoufm.com/podcast/"+pid {
		t.Fatalf("expected canonical podcast URL %q, got %q", "https://www.xiaoyuzhoufm.com/podcast/"+pid, resolved)
	}
	if feed.Title != "声东击西" || len(feed.Episodes) != 1 || feed.Episodes[0].GUID != "xyz:"+eid {
		t.Fatalf("unexpected xiaoyuzhou feed: %+v", feed)
	}
	if feed.Episodes[0].AudioURL != "https://media.xyz.com/ep100.m4a" {
		t.Fatalf("unexpected audio URL: %q", feed.Episodes[0].AudioURL)
	}
}

func TestYouTubeMissingAndMocked(t *testing.T) {
	oldLookup := ytDlpLookup
	oldRun := ytDlpRun
	defer func() {
		ytDlpLookup = oldLookup
		ytDlpRun = oldRun
	}()

	// Missing yt-dlp -> clear Chinese error
	ytDlpLookup = func() string { return "" }
	if _, _, err := FetchYouTubeFeed(context.Background(), "", "https://www.youtube.com/watch?v=dQw4w9WgXcQ"); err == nil || !strings.Contains(err.Error(), "yt-dlp") {
		t.Fatalf("expected yt-dlp missing error, got %v", err)
	}

	// Mocked yt-dlp for single video, channel playlist, stream URL, and download
	ytDlpLookup = func() string { return "/mock/bin/yt-dlp" }
	ytDlpRun = func(ctx context.Context, bin string, args ...string) (string, string, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, " -g ") || (len(args) > 2 && args[2] == "-g") {
			return "https://rr1.googlevideo.com/videoplayback?id=123\n", "", nil
		}
		if strings.Contains(joined, "--flat-playlist") {
			return `{"title":"Tech Channel","channel":"Tech Host","entries":[{"id":"vid001","title":"Ep 1","duration":600,"upload_date":"20250115"},{"id":"vid002","title":"[Private video]"}]}`, "", nil
		}
		if strings.Contains(joined, "--dump-single-json") {
			return `{"id":"dQw4w9WgXcQ","title":"Podcast Video","channel":"Creator","duration":180,"upload_date":"20250120","thumbnail":"https://i.ytimg.com/vi/x/hq.jpg"}`, "", nil
		}
		// Download mode: write dummy audio file to -o path
		for i, a := range args {
			if a == "-o" && i+1 < len(args) {
				outPath := strings.ReplaceAll(args[i+1], "%(ext)s", "m4a")
				if err := os.WriteFile(outPath, []byte("FAKE_M4A_AUDIO_PAYLOAD"), 0o666); err != nil {
					return "", err.Error(), err
				}
				return "100%", "", nil
			}
		}
		return "", "unexpected args", fmt.Errorf("unexpected args")
	}

	ctx := context.Background()
	resVid, feedVid, err := FetchYouTubeFeed(ctx, "", "https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	if err != nil || resVid != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" || len(feedVid.Episodes) != 1 {
		t.Fatalf("FetchYouTubeFeed video failed: res=%q feed=%+v err=%v", resVid, feedVid, err)
	}

	_, feedList, err := FetchYouTubeFeed(ctx, "", "https://www.youtube.com/@TechChannel/videos")
	if err != nil || len(feedList.Episodes) != 1 || feedList.Episodes[0].GUID != "yt:vid001" {
		t.Fatalf("FetchYouTubeFeed playlist failed: feed=%+v err=%v", feedList, err)
	}

	streamURL, err := ResolveYouTubeAudioStreamURL(ctx, "", "https://www.youtube.com/watch?v=dQw4w9WgXcQ")
	if err != nil || !strings.HasPrefix(streamURL, "https://rr1.googlevideo.com/") {
		t.Fatalf("ResolveYouTubeAudioStreamURL failed: url=%q err=%v", streamURL, err)
	}

	tmpDir := t.TempDir()
	dlPath, err := DownloadYouTubeAudio(ctx, "", "https://www.youtube.com/watch?v=dQw4w9WgXcQ", tmpDir, "yt-test")
	if err != nil || filepath.Base(dlPath) != "yt-test.m4a" {
		t.Fatalf("DownloadYouTubeAudio failed: path=%q err=%v", dlPath, err)
	}
}

func TestManagerSearchAcceptsShareURL(t *testing.T) {
	pid := "601234567890abcdef123456"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		payload := fmt.Sprintf(`{"props":{"pageProps":{"podcast":{"pid":"%s","title":"测试小宇宙播客","author":"主播A","episodes":[{"eid":"651234567890abcdef123456","title":"第1期","pubDate":"2025-01-10T08:00:00.000Z","duration":600,"payType":"FREE","enclosure":{"url":"https://media.xyz.com/ep1.mp3"}}]}}}}`, pid)
		_, _ = fmt.Fprintf(w, `<html><body><script id="__NEXT_DATA__" type="application/json">%s</script></body></html>`, payload)
	}))
	defer srv.Close()

	oldBase := xiaoyuzhouBaseURL
	xiaoyuzhouBaseURL = srv.URL
	defer func() { xiaoyuzhouBaseURL = oldBase }()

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
	key, _ := crypto.LoadOrCreateKey(cfg.SecretKeyPath())
	store, err := db.Open(cfg.DBPath(), key, cfg)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr := NewManager(cfg, store, media.NewManager(cfg), ctx)

	items, err := mgr.Search(ctx, "分享播客 https://www.xiaoyuzhoufm.com/podcast/"+pid+"?s=abc 快听", "cn", 20)
	if err != nil {
		t.Fatalf("Manager.Search with share text failed: %v", err)
	}
	if len(items) != 1 || items[0].Title != "测试小宇宙播客" || items[0].Source != PlatformXiaoyuzhou {
		t.Fatalf("unexpected search result: %+v", items)
	}

	caps := GetCapabilities()
	raw, _ := json.Marshal(caps)
	if !strings.Contains(string(raw), `"xiaoyuzhou"`) || !strings.Contains(string(raw), `"youtube"`) {
		t.Fatalf("unexpected capabilities JSON: %s", string(raw))
	}
}
