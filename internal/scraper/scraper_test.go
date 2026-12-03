package scraper

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAutoMatchAndMergeAcrossSources(t *testing.T) {
	// Valid minimal JPEG header
	fakeJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0xFF, 0xD9}

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/revision/time":
			_, _ = fmt.Fprint(w, "1700000000000")
		case "/revision/search":
			if r.Header.Get("xm-sign") == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{
				"ret": 200,
				"data": {
					"result": {
						"response": {
							"docs": [{
								"id": 1001,
								"title": "<em>三体</em>（精品多人有声剧）",
								"intro": "地球往事第一部",
								"cover_path": "%s/cover.jpg",
								"nickname": "王明军",
								"category_title": "科幻"
							}]
						}
					}
				}
			}`, srvURL)
		case "/search":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{
				"resultCount": 1,
				"results": [{
					"trackId": 2002,
					"trackName": "三体",
					"artistName": "刘慈欣",
					"releaseDate": "2008-01-01T00:00:00Z",
					"primaryGenreName": "科幻小说",
					"artworkUrl100": "https://example.com/100x100bb.jpg"
				}]
			}`)
		case "/j/subject_suggest":
			// Simulate anti-bot 403 degradation
			w.WriteHeader(http.StatusForbidden)
		case "/cover.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(fakeJPEG)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	coord := NewCoordinator()
	coord.ximalaya.baseURL = srv.URL
	coord.applebooks.baseURL = srv.URL
	coord.douban.baseURL = srv.URL
	coord.SetEnabledSources([]string{"ximalaya", "applebooks", "douban"})

	res := coord.AutoMatch(context.Background(), "三体", "", "王明军")
	if !res.Matched {
		t.Fatalf("expected AutoMatch to succeed, got %+v", res)
	}
	if res.Candidate.Narrator != "王明军" {
		t.Fatalf("expected narrator 王明军, got %q", res.Candidate.Narrator)
	}
	if res.Candidate.Author != "刘慈欣" {
		t.Fatalf("expected merged author 刘慈欣 from applebooks, got %q", res.Candidate.Author)
	}
	if res.Candidate.Year != 2008 {
		t.Fatalf("expected merged year 2008, got %d", res.Candidate.Year)
	}
	if len(res.CoverBytes) != len(fakeJPEG) {
		t.Fatalf("expected downloaded cover bytes (%d), got %d", len(fakeJPEG), len(res.CoverBytes))
	}
}

func TestAllNewProvidersAndSourceToggle(t *testing.T) {
	var maoerHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/revision/time":
			_, _ = fmt.Fprint(w, "1700000000000")
		case r.URL.Path == "/revision/search":
			// Simulate risk control failure for ximalaya
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"ret":200,"data":{"reason":"risk invalid"}}`)
		case r.URL.Path == "/api/search/pc/tophits":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{
				"c": {
					"status": {"code": 200, "msg": "成功"},
					"data": {
						"moduleList": [{
							"headModule": {"module": "storytell"},
							"layerDataList": [{
								"id": 4566,
								"Title": "<hl>打破穷人思维100讲</hl>",
								"author": "怀沙",
								"describeTitle": "思维升级好书 &amp; 音频解读",
								"image": "//cdn.example.com/dedao.jpg"
							}]
						}]
					}
				}
			}`)
		case r.URL.Path == "/www":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{
				"data": {
					"searchResultsPage": {
						"searchData": [{
							"id": 461047,
							"id_str": "461047",
							"title": "《打破穷人思维100讲》",
							"podcaster": "蜻蜓主播",
							"cover": "http://pic.qtfm.cn/test.jpg",
							"description": "蜻蜓专辑简介"
						}]
					}
				}
			}`)
		case r.URL.Path == "/search-orchestration-system/search/v103/search":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{
				"status": "0000",
				"data": {
					"book": {
						"books": [{
							"id": "400134412",
							"title": "<em>打破穷人思维</em>",
							"author": "[美] 保罗",
							"speakName": "樊登",
							"intro": "樊登讲书简介",
							"coverImage": "https://cdn.example.com/fd.jpg",
							"publishTime": 1704067200000
						}]
					}
				}
			}`)
		case r.URL.Path == "/dramaapi/search":
			maoerHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{
				"success": true,
				"info": {
					"Datas": [{
						"id": 62806,
						"name": "打破穷人思维广播剧",
						"cover": "https://static.maoercdn.com/test.jpg",
						"abstract": "猫耳广播剧简介",
						"author": "猫耳作者",
						"type_name": "广播剧"
					}]
				}
			}`)
		case strings.HasPrefix(r.URL.Path, "/search/book/"):
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprint(w, `<ul>
				<li class="book-item">
					<a href="/book/50678018"><img src="https://bookpic.lrts.me/cover.png" /></a>
					<a class="book-item-name" href="/book/50678018">打破穷人思维100讲</a>
					<div class="book-item-info">
						<span class="weaken">原著：</span><a class="author">张三</a>
						<span class="weaken">主播：</span><a>李四</a>
					</div>
					<p class="book-item-desc weaken">懒人有声书 &lt;精品&gt;</p>
				</li>
			</ul>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	coord := NewCoordinator()
	coord.ximalaya.baseURL = srv.URL
	coord.dedao.baseURL = srv.URL
	coord.qingting.baseURL = srv.URL
	coord.fandeng.baseURL = srv.URL
	coord.maoer.baseURL = srv.URL
	coord.lanren.baseURL = srv.URL

	// Disable maoer, douban, applebooks and verify maoer is never called
	coord.SetEnabledSources([]string{"ximalaya", "dedao", "qingting", "fandeng", "lanren"})

	rep, err := coord.SearchWithReport(context.Background(), "打破穷人思维100讲", "", "", nil)
	if err != nil {
		t.Fatalf("SearchWithReport failed: %v", err)
	}
	if maoerHits.Load() != 0 {
		t.Fatalf("expected disabled maoer not to be called, got %d hits", maoerHits.Load())
	}
	if rep.SourceErrors["ximalaya"] == "" {
		t.Fatalf("expected ximalaya risk control error recorded, got %+v", rep.SourceErrors)
	}

	bySource := map[string]BookCandidate{}
	for _, item := range rep.Items {
		bySource[item.Source] = item
	}
	if got := bySource["dedao"]; got.Title != "打破穷人思维100讲" || got.Narrator != "怀沙" || got.CoverURL != "https://cdn.example.com/dedao.jpg" {
		t.Fatalf("unexpected dedao candidate: %+v", got)
	}
	if got := bySource["qingting"]; got.Narrator != "蜻蜓主播" || got.SourceID != "461047" {
		t.Fatalf("unexpected qingting candidate: %+v", got)
	}
	if got := bySource["fandeng"]; got.Title != "打破穷人思维" || got.Author != "[美] 保罗" || got.Narrator != "樊登" || got.Year != 2024 {
		t.Fatalf("unexpected fandeng candidate: %+v", got)
	}
	if got := bySource["lanren"]; got.Author != "张三" || got.Narrator != "李四" || got.Description != "懒人有声书 <精品>" {
		t.Fatalf("unexpected lanren candidate: %+v", got)
	}

	// Enable maoer explicitly via sourceFilter
	repMaoer, err := coord.SearchWithReport(context.Background(), "打破穷人思维100讲", "", "", []string{"maoer"})
	if err != nil {
		t.Fatalf("SearchWithReport maoer failed: %v", err)
	}
	if maoerHits.Load() != 1 || len(repMaoer.Items) != 1 || repMaoer.Items[0].Source != "maoer" {
		t.Fatalf("expected maoer result when filtered, hits=%d items=%+v", maoerHits.Load(), repMaoer.Items)
	}

	// Empty enabled sources returns empty without error
	coord.SetEnabledSources([]string{})
	repEmpty, err := coord.SearchWithReport(context.Background(), "打破穷人思维100讲", "", "", nil)
	if err != nil {
		t.Fatalf("expected nil error for empty sources, got %v", err)
	}
	if len(repEmpty.Items) != 0 || len(repEmpty.QueriedSources) != 0 {
		t.Fatalf("expected empty report when all sources disabled, got %+v", repEmpty)
	}
}
