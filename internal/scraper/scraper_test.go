package scraper

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAutoMatchAndMergeAcrossSources(t *testing.T) {
	// Valid minimal JPEG header
	fakeJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0xFF, 0xD9}

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/revision/search/main":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{
				"ret": 200,
				"data": {
					"album": {
						"docs": [{
							"albumId": 1001,
							"title": "<em>三体</em>（精品多人有声剧）",
							"intro": "地球往事第一部",
							"coverPath": "%s/cover.jpg",
							"nickname": "王明军",
							"categoryTitle": "科幻"
						}]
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
