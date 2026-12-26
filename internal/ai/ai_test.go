package ai

import (
	"context"
	"encoding/json"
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
	"nas-audiobook-hub/internal/netutil"
	"strconv"
)

func openTestDB(t *testing.T) (config.Config, *db.Store) {
	t.Helper()
	tmp := t.TempDir()
	cfg := config.Config{
		Port:         "4534",
		DownloadDir:  filepath.Join(tmp, "downloads"),
		DownloadDirs: []string{filepath.Join(tmp, "downloads")},
		TransferMode: config.TransferModeMove,
		BookDir:      filepath.Join(tmp, "audiobooks"),
		PodcastDir:   filepath.Join(tmp, "podcasts"),
		DataDir:      filepath.Join(tmp, "db"),
		AdminUser:    "admin",
		AdminPass:    "admin123",
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	key, err := crypto.LoadOrCreateKey(cfg.SecretKeyPath())
	if err != nil {
		t.Fatalf("LoadOrCreateKey: %v", err)
	}
	st, err := db.Open(cfg.DBPath(), key, cfg)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return cfg, st
}

func TestDeepgramParseAndFallback(t *testing.T) {
	var callIdx atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/listen" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Token dg-test-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if callIdx.Add(1) == 1 {
			// Primary utterances response
			_, _ = w.Write([]byte(`{
				"metadata": {"duration": 25.5},
				"results": {
					"utterances": [
						{"start": 0.5, "end": 4.2, "speaker": 2, "transcript": "大家好"},
						{"start": 4.5, "end": 10.0, "speaker": 0, "transcript": "欢迎收听本期节目"}
					],
					"channels": [{"detected_language": "zh"}]
				}
			}`))
			return
		}
		// Paragraphs fallback when utterances are absent
		_, _ = w.Write([]byte(`{
			"metadata": {"duration": 18.0},
			"results": {
				"channels": [{
					"detected_language": "en",
					"alternatives": [{
						"paragraphs": {
							"paragraphs": [{
								"start": 1.0,
								"end": 6.0,
								"speaker": 1,
								"sentences": [{"text": "First sentence."}, {"text": "Second sentence."}]
							}]
						}
					}]
				}]
			}
		}`))
	}))
	defer srv.Close()

	tmpFile := filepath.Join(t.TempDir(), "sample.mp3")
	if err := os.WriteFile(tmpFile, []byte("ID3-FAKE-AUDIO"), 0o644); err != nil {
		t.Fatal(err)
	}

	st := config.DefaultAISettings()
	st.ASRBaseURL = srv.URL
	st.ASRAPIKey = "dg-test-key"

	res1, err := transcribeDeepgram(context.Background(), srv.Client(), st, audioChunk{
		Path:        tmpFile,
		ContentType: "audio/mpeg",
	})
	if err != nil {
		t.Fatalf("transcribeDeepgram #1: %v", err)
	}
	if !res1.HasDiarization || res1.SpeakerCount != 2 || len(res1.Segments) != 2 {
		t.Fatalf("unexpected utterances result: %+v", res1)
	}
	// First seen speaker (2) should map to Speaker 1, second (0) to Speaker 2.
	if res1.Segments[0].Speaker != "Speaker 1" || res1.Segments[1].Speaker != "Speaker 2" {
		t.Fatalf("unexpected speaker normalization: %+v", res1.Segments)
	}

	res2, err := transcribeDeepgram(context.Background(), srv.Client(), st, audioChunk{
		Path:        tmpFile,
		ContentType: "audio/mpeg",
	})
	if err != nil {
		t.Fatalf("transcribeDeepgram #2: %v", err)
	}
	if len(res2.Segments) != 2 || res2.Segments[0].Text != "First sentence." || res2.Segments[1].Text != "Second sentence." || res2.DetectedLanguage != "en" || res2.Segments[0].StartSec != 1.0 || res2.Segments[1].EndSec != 6.0 {
		t.Fatalf("unexpected paragraphs sentence parsing: %+v", res2)
	}
}

func TestOpenAITranscribeWith400Fallback(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		rf := r.FormValue("response_format")
		n := attempts.Add(1)
		if n == 1 && rf == "diarized_json" {
			http.Error(w, `{"error":"unsupported diarized_json"}`, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"language": "zh",
			"duration": 15.0,
			"segments": [
				{"start": 1.0, "end": 5.0, "speaker": "A", "text": "第一句"},
				{"start": 6.0, "end": 12.0, "speaker": "B", "text": "第二句"}
			]
		}`))
	}))
	defer srv.Close()

	chunk1 := filepath.Join(t.TempDir(), "c1.mp3")
	chunk2 := filepath.Join(t.TempDir(), "c2.mp3")
	_ = os.WriteFile(chunk1, []byte("MP3DATA1"), 0o644)
	_ = os.WriteFile(chunk2, []byte("MP3DATA2"), 0o644)

	st := config.DefaultAISettings()
	st.ASRProvider = config.ASRProviderOpenAI
	st.ASRBaseURL = srv.URL + "/v1"
	st.ASRAPIKey = "sk-test"
	st.ASRModel = "gpt-4o-transcribe-diarize"

	res, err := transcribeOpenAI(context.Background(), srv.Client(), st, []audioChunk{
		{Path: chunk1, ContentType: "audio/mpeg", OffsetSec: 0, DurationSec: 15},
		{Path: chunk2, ContentType: "audio/mpeg", OffsetSec: 1200.5, DurationSec: 15},
	})
	if err != nil {
		t.Fatalf("transcribeOpenAI: %v", err)
	}
	if len(res.Segments) != 4 {
		t.Fatalf("expected 4 merged segments, got %d", len(res.Segments))
	}
	if res.Segments[2].StartSec != 1201.5 || res.Segments[3].EndSec != 1212.5 {
		t.Fatalf("expected offset applied to chunk 2, got %+v", res.Segments[2:])
	}
	if !res.HasDiarization || res.SpeakerCount != 2 {
		t.Fatalf("expected diarization with 2 speakers, got %+v", res)
	}
}

func TestLLMSummaryJSONParsing(t *testing.T) {
	raw := "```json\n" + `{
		"overview": "这是一期关于系统架构的深度对谈。",
		"keyPoints": ["要点一", "要点二"],
		"chapters": [
			{"title": "结尾回顾", "startSec": "12:30", "endSec": "0", "summary": "总结展望"},
			{"title": "开场", "startSec": 0, "endSec": "05:20", "summary": "嘉宾介绍"}
		]
	}` + "\n```"

	res, err := parseLLMSummaryJSON(raw, 900)
	if err != nil {
		t.Fatalf("parseLLMSummaryJSON: %v", err)
	}
	if len(res.Chapters) != 2 || len(res.KeyPoints) != 2 {
		t.Fatalf("unexpected parsed summary: %+v", res)
	}
	// Should be sorted ascending by startSec, with endSec auto-filled to 900 for last chapter.
	if res.Chapters[0].Title != "开场" || res.Chapters[0].StartSec != 0 || res.Chapters[0].EndSec != 320 {
		t.Fatalf("unexpected first chapter: %+v", res.Chapters[0])
	}
	if res.Chapters[1].Title != "结尾回顾" || res.Chapters[1].StartSec != 750 || res.Chapters[1].EndSec != 900 {
		t.Fatalf("unexpected second chapter: %+v", res.Chapters[1])
	}
}

func TestManagerTranscribeAndAutoSummarize(t *testing.T) {
	cfg, store := openTestDB(t)
	ctx := context.Background()

	// Mock remote audio + Deepgram + LLM OpenAI servers
	var audioReqCount atomic.Int32
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/audio/ep1.mp3":
			audioReqCount.Add(1)
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte("FAKE-MP3-CONTENT-FOR-TEST"))
		case "/v1/listen":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"metadata": {"duration": 120},
				"results": {
					"utterances": [
						{"start": 0, "end": 40, "speaker": 0, "transcript": "今天我们来聊聊播客与知识管理。"},
						{"start": 40, "end": 120, "speaker": 1, "transcript": "带时间戳的转写能极大提升检索效率。"}
					],
					"channels": [{"detected_language": "zh"}]
				}
			}`))
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"models":[]}`))
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "application/json")
			var reqBody map[string]any
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			content := `{"overview":"讨论了播客知识管理。","keyPoints":["时间戳提升效率"],"chapters":[{"title":"播客与知识管理","startSec":0,"endSec":40,"summary":"开场引入"},{"title":"时间戳检索","startSec":40,"endSec":120,"summary":"核心价值"}]}`
			if msgs, ok := reqBody["messages"].([]any); ok && len(msgs) > 1 {
				if m, ok := msgs[1].(map[string]any); ok {
					if mc, ok := m["content"].(string); ok {
						if mc == "ping" {
							content = "OK"
						} else if strings.Contains(mc, `"items"`) {
							content = `{"translations":[{"id":1,"text":"今天我们来聊聊播客与知识管理。"},{"id":2,"text":"带时间戳的转写能极大提升检索效率。"}]}`
						}
					}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]string{"content": content}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockSrv.Close()

	// Create local podcast file so test does not depend on ffmpeg decoding fake MP3 bytes.
	podRelDir := "TestPod"
	podDir := filepath.Join(cfg.EffectivePodcastDir(), podRelDir)
	_ = os.MkdirAll(podDir, 0o777)
	localFile := filepath.Join(podDir, "ep1.mp3")
	if err := os.WriteFile(localFile, []byte("ID3-FAKE"), 0o644); err != nil {
		t.Fatal(err)
	}
	// If ffmpeg is installed in environment, a fake file causes ffmpeg error; so use remote/fake only if ffmpeg absent or create a tiny valid wav via ffmpeg when available!
	// Even better: check if ffmpeg is installed, generate 1s silent wav/mp3 so ffmpeg succeeds cleanly!
	_ = os.Remove(localFile)

	// Build a valid tiny WAV header (1s 8kHz mono PCM) so both ffmpeg (if present) and raw upload work seamlessly!
	wavBytes := buildSilentWAV(8000)
	if err := os.WriteFile(localFile, wavBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := store.SaveAISettings(ctx, config.AISettings{
		Enabled:         true,
		UseProxy:        false,
		ASRProvider:     config.ASRProviderDeepgram,
		ASRBaseURL:      mockSrv.URL,
		ASRAPIKey:       "dg-key",
		ASRModel:        "nova-3",
		ASRLanguage:     "auto",
		ASRDiarize:      true,
		LLMBaseURL:      mockSrv.URL + "/v1",
		LLMAPIKey:       "llm-key",
		LLMModel:        "gpt-4o-mini",
		SummaryLanguage: "zh-CN",
	}); err != nil {
		t.Fatal(err)
	}

	pod := &db.Podcast{ID: "pod-m1", FeedURL: "https://example.com/rss", Title: "极客电台", RelDir: podRelDir}
	if err := store.UpsertPodcast(ctx, pod); err != nil {
		t.Fatal(err)
	}
	_, err := store.UpsertPodcastEpisodes(ctx, pod.ID, []db.PodcastEpisode{{
		ID:             "pep-m1",
		GUID:           "g1",
		Title:          "第一期",
		AudioURL:       mockSrv.URL + "/audio/ep1.mp3",
		DownloadStatus: "downloaded",
		RelPath:        podRelDir + "/ep1.wav",
		ContentType:    "audio/wav",
		Duration:       120,
	}})
	if err != nil {
		t.Fatal(err)
	}
	// Rename file to ep1.wav matching RelPath
	_ = os.Rename(localFile, filepath.Join(podDir, "ep1.wav"))

	mgrCtx, mgrCancel := context.WithCancel(context.Background())
	defer mgrCancel()
	mgr := NewManager(cfg, store, mgrCtx)

	// TestConnection checks
	if res := mgr.TestConnection(ctx, "asr", nil); !res.OK {
		t.Fatalf("expected ASR test ok, got %+v", res)
	}
	if res := mgr.TestConnection(ctx, "llm", nil); !res.OK {
		t.Fatalf("expected LLM test ok, got %+v", res)
	}

	_, started, err := mgr.EnqueueTranscribe(ctx, "pep-m1", true, true, false)
	if err != nil || !started {
		t.Fatalf("EnqueueTranscribe failed: started=%v err=%v", started, err)
	}

	deadline := time.Now().Add(15 * time.Second)
	var finalAI *db.PodcastEpisodeAI
	for time.Now().Before(deadline) {
		rec, gErr := store.GetPodcastEpisodeAI(ctx, "pep-m1")
		if gErr == nil && rec != nil && rec.TranscriptStatus == "completed" && rec.SummaryStatus == "completed" && rec.TranslationStatus == "completed" {
			finalAI = rec
			break
		}
		if rec != nil && (rec.TranscriptStatus == "failed" || rec.SummaryStatus == "failed" || rec.TranslationStatus == "failed") {
			t.Fatalf("AI job failed unexpectedly: transcript=%s summary=%s translation=%s", rec.TranscriptError, rec.SummaryError, rec.TranslationError)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if finalAI == nil {
		rec, _ := store.GetPodcastEpisodeAI(ctx, "pep-m1")
		t.Fatalf("timed out waiting for AI completion, last=%+v", rec)
	}
	if len(finalAI.Segments) != 2 || len(finalAI.Chapters) != 2 || !strings.Contains(finalAI.Overview, "播客") || finalAI.Segments[0].TranslatedText == "" {
		t.Fatalf("unexpected final AI data: %+v", finalAI)
	}
}

func TestSplitLongSegmentsAndBatchTranslate(t *testing.T) {
	longText := "Grab a spoon at the store and start on your way home right now. Also imagine the look on his face when the clerk told him something wild! Wait really?"
	split := splitLongSegmentsToSentences([]rawTranscriptSegment{
		{StartSec: 10, EndSec: 40, Speaker: "0", Text: longText},
		{StartSec: 40, EndSec: 44, Speaker: "1", Text: "Short sentence."},
	})
	if len(split) != 4 {
		t.Fatalf("expected 4 sentence segments after splitting, got %d: %+v", len(split), split)
	}
	if split[0].StartSec != 10 || split[2].EndSec != 40 || split[3].Text != "Short sentence." {
		t.Fatalf("unexpected split timestamps: %+v", split)
	}

	// Build 40 segments so translateSegments spans 2 batches with context carryover.
	segs := make([]db.TranscriptSegment, 40)
	for i := range segs {
		segs[i] = db.TranscriptSegment{
			ID:       i + 1,
			StartSec: float64(i * 3),
			EndSec:   float64((i + 1) * 3),
			Text:     "Line number " + strconv.Itoa(i+1),
		}
	}

	var batchCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		batchCalls.Add(1)
		var reqBody struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		var promptData struct {
			Context []translatePromptItem `json:"context"`
			Items   []translatePromptItem `json:"items"`
		}
		_ = json.Unmarshal([]byte(reqBody.Messages[1].Content), &promptData)

		type trOut struct {
			ID   any    `json:"id"`
			Text string `json:"text"`
		}
		outs := make([]trOut, 0, len(promptData.Items))
		for idx, it := range promptData.Items {
			// Mix string and int IDs to verify flexInt decoding
			var idVal any = it.ID
			if idx%2 == 0 {
				idVal = strconv.Itoa(it.ID)
			}
			outs = append(outs, trOut{ID: idVal, Text: "译文-" + strconv.Itoa(it.ID)})
		}
		payload, _ := json.Marshal(map[string]any{"translations": outs})
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": string(payload)}},
			},
		})
	}))
	defer srv.Close()

	st := config.DefaultAISettings()
	st.LLMBaseURL = srv.URL + "/v1"
	st.LLMAPIKey = "sk-tr"
	st.LLMModel = "gpt-4o-mini"

	trMap, err := translateSegments(context.Background(), srv.Client(), st, &db.PodcastEpisode{Title: "Ep"}, "Pod", segs, "zh-CN")
	if err != nil {
		t.Fatalf("translateSegments: %v", err)
	}
	if batchCalls.Load() != 2 || len(trMap) != 40 || trMap["1"] != "译文-1" || trMap["40"] != "译文-40" {
		t.Fatalf("unexpected batch translation result: calls=%d len=%d sample=%q/%q", batchCalls.Load(), len(trMap), trMap["1"], trMap["40"])
	}
}

func TestAISettingsConfiguredWithoutKeyForCustomBaseURL(t *testing.T) {
	def := config.DefaultAISettings()
	if def.IsASRConfigured() || def.IsLLMConfigured() {
		t.Fatalf("expected default empty-key settings not configured: %+v", def)
	}

	officialOpenAI := config.DefaultAISettings()
	officialOpenAI.ASRProvider = config.ASRProviderOpenAI
	officialOpenAI.ASRBaseURL = config.DefaultOpenAIBaseURL + "/"
	officialOpenAI.LLMBaseURL = config.DefaultOpenAIBaseURL + "/"
	if officialOpenAI.IsASRConfigured() || officialOpenAI.IsLLMConfigured() {
		t.Fatalf("expected official OpenAI base URL without key to remain unconfigured: %+v", officialOpenAI)
	}

	officialDeepgram := config.DefaultAISettings()
	officialDeepgram.ASRProvider = config.ASRProviderDeepgram
	officialDeepgram.ASRBaseURL = config.DefaultDeepgramBaseURL
	if officialDeepgram.IsASRConfigured() {
		t.Fatalf("expected official Deepgram base URL without key to remain unconfigured")
	}

	custom := config.DefaultAISettings()
	custom.ASRProvider = config.ASRProviderOpenAI
	custom.ASRBaseURL = "http://192.168.1.50:17493/v1"
	custom.LLMBaseURL = "http://localhost:11434/v1"
	if !custom.IsASRConfigured() || !custom.IsLLMConfigured() {
		t.Fatalf("expected custom ASR/LLM base URLs without keys to be considered configured: %+v", custom)
	}
}

func TestLocalOrLANHostAndProxyBypass(t *testing.T) {
	proxyFn := netutil.BuildProxyFunc("http://127.0.0.1:7890")

	directURLs := []string{
		"http://localhost:17493/v1/models",
		"http://127.0.0.1:17493/v1/audio/transcriptions",
		"http://[::1]:11434/v1/chat/completions",
		"http://192.168.1.50:17493/v1/models",
		"http://10.0.0.5:8000/v1/models",
		"http://172.16.0.2:8000/v1/models",
		"http://100.64.1.2:17493/v1/models",
		"http://macbook.local:17493/v1/models",
		"http://host.docker.internal:17493/v1/models",
		"http://voicebox:17493/v1/models",
	}
	for _, raw := range directURLs {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatalf("NewRequest(%s): %v", raw, err)
		}
		p, err := proxyFn(req)
		if err != nil {
			t.Fatalf("proxyFn(%s) error: %v", raw, err)
		}
		if p != nil {
			t.Fatalf("expected direct connection (nil proxy) for %s, got %s", raw, p.String())
		}
	}

	proxiedURLs := []string{
		"https://api.openai.com/v1/models",
		"https://api.deepgram.com/v1/listen",
		"https://8.8.8.8/",
	}
	for _, raw := range proxiedURLs {
		req, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatalf("NewRequest(%s): %v", raw, err)
		}
		p, err := proxyFn(req)
		if err != nil {
			t.Fatalf("proxyFn(%s) error: %v", raw, err)
		}
		if p == nil || p.String() != "http://127.0.0.1:7890" {
			t.Fatalf("expected configured proxy for %s, got %v", raw, p)
		}
	}
}

func TestKeylessCustomOpenAIASRAndLLMFlow(t *testing.T) {
	cfg, store := openTestDB(t)
	ctx := context.Background()

	var authSawHeader atomic.Bool
	mockVoicebox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			authSawHeader.Store(true)
			http.Error(w, "unexpected authorization header", http.StatusBadRequest)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"id":"whisper-large-v3-turbo"}]}`))
		case "/v1/audio/transcriptions":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"language": "zh",
				"duration": 10.0,
				"segments": [{"start": 0.0, "end": 5.0, "text": "本地无密钥转写成功。"}]
			}`))
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "application/json")
			var reqBody map[string]any
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			content := `{"overview":"本地大模型摘要。","keyPoints":["免鉴权直连"],"chapters":[{"title":"开篇","startSec":0,"endSec":10,"summary":"本地转写测试"}]}`
			if msgs, ok := reqBody["messages"].([]any); ok && len(msgs) > 1 {
				if m, ok := msgs[1].(map[string]any); ok && m["content"] == "ping" {
					content = "OK"
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{
					{"message": map[string]string{"content": content}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockVoicebox.Close()

	// Configure an unreachable proxy and enable UseProxy to verify loopback/LAN auto-bypass.
	rt := config.DefaultRuntimeSettings()
	rt.DownloadDirs = cfg.DefaultDownloadDirs()
	rt.PodcastProxyURL = "http://127.0.0.1:1"
	if err := store.SaveRuntimeSettings(ctx, rt); err != nil {
		t.Fatalf("SaveRuntimeSettings: %v", err)
	}

	if err := store.SaveAISettings(ctx, config.AISettings{
		Enabled:         true,
		UseProxy:        true,
		ASRProvider:     config.ASRProviderOpenAI,
		ASRBaseURL:      mockVoicebox.URL + "/v1",
		ASRAPIKey:       "",
		ASRModel:        "whisper-large-v3-turbo",
		ASRLanguage:     "auto",
		ASRDiarize:      false,
		LLMBaseURL:      mockVoicebox.URL + "/v1",
		LLMAPIKey:       "",
		LLMModel:        "qwen2.5:7b",
		SummaryLanguage: "zh-CN",
	}); err != nil {
		t.Fatalf("SaveAISettings: %v", err)
	}

	podRelDir := "VoiceboxPod"
	podDir := filepath.Join(cfg.EffectivePodcastDir(), podRelDir)
	_ = os.MkdirAll(podDir, 0o777)
	wavPath := filepath.Join(podDir, "ep1.wav")
	if err := os.WriteFile(wavPath, buildSilentWAV(8000), 0o644); err != nil {
		t.Fatal(err)
	}

	pod := &db.Podcast{ID: "pod-keyless", FeedURL: "https://example.com/rss", Title: "本地电台", RelDir: podRelDir}
	if err := store.UpsertPodcast(ctx, pod); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpsertPodcastEpisodes(ctx, pod.ID, []db.PodcastEpisode{{
		ID:             "pep-keyless-1",
		GUID:           "g-keyless-1",
		Title:          "无 Key 测试集",
		DownloadStatus: "downloaded",
		RelPath:        podRelDir + "/ep1.wav",
		ContentType:    "audio/wav",
		Duration:       10,
	}}); err != nil {
		t.Fatal(err)
	}

	mgrCtx, mgrCancel := context.WithCancel(context.Background())
	defer mgrCancel()
	mgr := NewManager(cfg, store, mgrCtx)

	caps := mgr.Capabilities(ctx)
	if !caps.Enabled || !caps.ASRConfigured || !caps.LLMConfigured {
		t.Fatalf("expected capabilities configured without API keys, got %+v", caps)
	}
	if res := mgr.TestConnection(ctx, "asr", nil); !res.OK {
		t.Fatalf("expected keyless local ASR TestConnection ok, got %+v", res)
	}
	if res := mgr.TestConnection(ctx, "llm", nil); !res.OK {
		t.Fatalf("expected keyless local LLM TestConnection ok, got %+v", res)
	}

	_, started, err := mgr.EnqueueTranscribe(ctx, "pep-keyless-1", true, false, false)
	if err != nil || !started {
		t.Fatalf("EnqueueTranscribe failed: started=%v err=%v", started, err)
	}

	deadline := time.Now().Add(15 * time.Second)
	var finalAI *db.PodcastEpisodeAI
	for time.Now().Before(deadline) {
		rec, gErr := store.GetPodcastEpisodeAI(ctx, "pep-keyless-1")
		if gErr == nil && rec != nil && rec.TranscriptStatus == "completed" && rec.SummaryStatus == "completed" {
			finalAI = rec
			break
		}
		if rec != nil && (rec.TranscriptStatus == "failed" || rec.SummaryStatus == "failed") {
			t.Fatalf("keyless AI job failed: transcript=%s summary=%s", rec.TranscriptError, rec.SummaryError)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if finalAI == nil || len(finalAI.Segments) == 0 || !strings.Contains(finalAI.Overview, "本地") {
		t.Fatalf("unexpected keyless AI result: %+v", finalAI)
	}

	// Verify ClearASRAPIKey in patch clears a previously saved key instead of sending it.
	if err := store.SaveAISettings(ctx, config.AISettings{
		Enabled:     true,
		UseProxy:    true,
		ASRProvider: config.ASRProviderOpenAI,
		ASRBaseURL:  mockVoicebox.URL + "/v1",
		ASRAPIKey:   "stale-secret-key",
		ASRModel:    "whisper-large-v3-turbo",
	}); err != nil {
		t.Fatal(err)
	}
	if res := mgr.TestConnection(ctx, "asr", &config.AISettingsPatch{ClearASRAPIKey: true}); !res.OK {
		t.Fatalf("expected ClearASRAPIKey TestConnection ok without sending stale key, got %+v", res)
	}
	if authSawHeader.Load() {
		t.Fatalf("expected no Authorization header to be sent to keyless server")
	}
}

func buildSilentWAV(sampleCount int) []byte {
	dataSize := sampleCount * 2
	fileSize := 36 + dataSize
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	putLE32(buf[4:8], uint32(fileSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	putLE32(buf[16:20], 16)
	putLE16(buf[20:22], 1)     // PCM
	putLE16(buf[22:24], 1)     // Mono
	putLE32(buf[24:28], 16000) // 16kHz
	putLE32(buf[28:32], 32000) // ByteRate
	putLE16(buf[32:34], 2)     // BlockAlign
	putLE16(buf[34:36], 16)    // BitsPerSample
	copy(buf[36:40], "data")
	putLE32(buf[40:44], uint32(dataSize))
	return buf
}

func putLE32(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
	b[3] = byte(v >> 24)
}

func putLE16(b []byte, v uint16) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
}
