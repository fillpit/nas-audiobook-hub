package ai

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
)

type fakeAIStore struct {
	mu       sync.Mutex
	rt       config.RuntimeSettings
	ai       config.AISettings
	episodes map[string]*db.PodcastEpisode
	records  map[string]*db.PodcastEpisodeAI
}

func newFakeAIStore() *fakeAIStore {
	return &fakeAIStore{
		episodes: make(map[string]*db.PodcastEpisode),
		records:  make(map[string]*db.PodcastEpisodeAI),
	}
}

func (f *fakeAIStore) GetRuntimeSettings(context.Context) (config.RuntimeSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rt, nil
}

func (f *fakeAIStore) GetAISettings(context.Context) (config.AISettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ai, nil
}

func (f *fakeAIStore) GetPodcastEpisodeByID(_ context.Context, id, _ string) (*db.PodcastEpisode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ep, ok := f.episodes[id]
	if !ok {
		return nil, nil
	}
	cp := *ep
	return &cp, nil
}

func (f *fakeAIStore) GetPodcastEpisodeAI(_ context.Context, episodeID string) (*db.PodcastEpisodeAI, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.records[episodeID]
	if !ok {
		return nil, nil
	}
	cp := *rec
	return &cp, nil
}

func (f *fakeAIStore) ResetStalePodcastAIJobs(context.Context) error { return nil }

func (f *fakeAIStore) ensureRecLocked(episodeID, podcastID string) *db.PodcastEpisodeAI {
	rec, ok := f.records[episodeID]
	if !ok {
		rec = &db.PodcastEpisodeAI{
			EpisodeID:         episodeID,
			PodcastID:         podcastID,
			TranscriptStatus:  "none",
			SummaryStatus:     "none",
			TranslationStatus: "none",
		}
		f.records[episodeID] = rec
	}
	return rec
}

func (f *fakeAIStore) UpsertPodcastEpisodeAITranscriptState(_ context.Context, episodeID, podcastID, status, stage, errMsg string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec := f.ensureRecLocked(episodeID, podcastID)
	rec.TranscriptStatus = status
	rec.TranscriptStage = stage
	rec.TranscriptError = errMsg
	return nil
}

func (f *fakeAIStore) SavePodcastEpisodeAITranscriptResult(_ context.Context, episodeID, podcastID, provider, model, lang string, durationSec float64, hasDiarization bool, speakerCount int, segments []db.TranscriptSegment, plainText string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec := f.ensureRecLocked(episodeID, podcastID)
	rec.TranscriptStatus = "completed"
	rec.TranscriptProvider = provider
	rec.TranscriptModel = model
	rec.TranscriptLanguage = lang
	rec.TranscriptDurationSec = durationSec
	rec.HasDiarization = hasDiarization
	rec.SpeakerCount = speakerCount
	rec.Segments = segments
	rec.TranscriptText = plainText
	return nil
}

func (f *fakeAIStore) UpdatePodcastEpisodeAISummaryState(_ context.Context, episodeID, podcastID, status, errMsg string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec := f.ensureRecLocked(episodeID, podcastID)
	rec.SummaryStatus = status
	rec.SummaryError = errMsg
	return nil
}

func (f *fakeAIStore) SavePodcastEpisodeAISummaryResult(_ context.Context, episodeID, podcastID, model, overview string, keyPoints []string, chapters []db.AIChapter) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec := f.ensureRecLocked(episodeID, podcastID)
	rec.SummaryStatus = "completed"
	rec.SummaryModel = model
	rec.Overview = overview
	rec.KeyPoints = keyPoints
	rec.Chapters = chapters
	return nil
}

func (f *fakeAIStore) UpdatePodcastEpisodeAITranslationState(_ context.Context, episodeID, podcastID, status, targetLang, errMsg string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec := f.ensureRecLocked(episodeID, podcastID)
	rec.TranslationStatus = status
	rec.TranslationTargetLang = targetLang
	rec.TranslationError = errMsg
	return nil
}

func (f *fakeAIStore) SavePodcastEpisodeAITranslationResult(_ context.Context, episodeID, podcastID, model, targetLang string, _ map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec := f.ensureRecLocked(episodeID, podcastID)
	rec.TranslationStatus = "completed"
	rec.TranslationModel = model
	rec.TranslationTargetLang = targetLang
	return nil
}

func (f *fakeAIStore) DeletePodcastEpisodeAI(_ context.Context, episodeID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.records, episodeID)
	return nil
}

func TestManagerWithFakeStore(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	fs := newFakeAIStore()
	fs.episodes["ep-1"] = &db.PodcastEpisode{
		ID:        "ep-1",
		PodcastID: "pod-1",
		Title:     "Test Episode",
		AudioURL:  "https://example.com/ep1.mp3",
	}

	// Construct Manager via NewManager with WithWorkers(0) so enqueue/capabilities
	// state transitions are tested deterministically in-process without background workers.
	mgr := NewManager(config.Config{}, fs, ctx, WithWorkers(0))
	t.Cleanup(mgr.Close)

	// 1. Capabilities reflect disabled / ASR-only / ASR+LLM states without SQLite.
	capsOff := mgr.Capabilities(context.Background())
	if capsOff.Enabled || capsOff.ASRConfigured || capsOff.LLMConfigured {
		t.Fatalf("expected all capabilities false, got %+v", capsOff)
	}
	if _, _, err := mgr.EnqueueTranscribe(context.Background(), "ep-1", false, false, false); err == nil {
		t.Fatal("expected error when AI is disabled")
	}

	fs.ai = config.AISettings{
		Enabled:     true,
		ASRProvider: "openai",
		ASRBaseURL:  "http://127.0.0.1:9999/v1",
		ASRModel:    "whisper-1",
		LLMBaseURL:  "http://127.0.0.1:9999/v1",
		LLMModel:    "gpt-4o-mini",
	}
	capsOn := mgr.Capabilities(context.Background())
	if !capsOn.Enabled || !capsOn.ASRConfigured || !capsOn.LLMConfigured {
		t.Fatalf("expected keyless local ASR+LLM configured, got %+v", capsOn)
	}

	// 2. Missing episode rejected
	if _, _, err := mgr.EnqueueTranscribe(context.Background(), "missing", false, false, false); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("expected missing episode error, got %v", err)
	}

	// 3. Valid transcribe enqueues & deduplicates repeat calls
	rec, started, err := mgr.EnqueueTranscribe(context.Background(), "ep-1", false, false, false)
	if err != nil || !started || rec == nil || rec.TranscriptStatus != "queued" {
		t.Fatalf("expected queued transcribe job, rec=%+v started=%v err=%v", rec, started, err)
	}
	_, startedDup, err := mgr.EnqueueTranscribe(context.Background(), "ep-1", false, false, false)
	if err != nil || startedDup {
		t.Fatalf("expected duplicate transcribe deduplicated, started=%v err=%v", startedDup, err)
	}

	// 4. Summarize & translate require completed transcript
	if _, _, err := mgr.EnqueueSummarize(context.Background(), "ep-1", false); err == nil {
		t.Fatal("expected summarize rejected before transcript completes")
	}
	if _, _, err := mgr.EnqueueTranslate(context.Background(), "ep-1", "zh", false); err == nil {
		t.Fatal("expected translate rejected before transcript completes")
	}
}

type fakeAudioProvider struct {
	called bool
	epID   string
	path   string
	ct     string
	err    error
}

func (f *fakeAudioProvider) AcquireEpisodeAudio(_ context.Context, ep *db.PodcastEpisode, dstDir string) (string, string, error) {
	f.called = true
	f.epID = ep.ID
	if f.err != nil {
		return "", "", f.err
	}
	if f.path != "" {
		return f.path, f.ct, nil
	}
	out := filepath.Join(dstDir, "provider.m4a")
	if err := os.WriteFile(out, []byte("fake-audio"), 0o600); err != nil {
		return "", "", err
	}
	return out, f.ct, nil
}

func TestPrepareAudioChunksUsesAudioProviderSeam(t *testing.T) {
	jobDir := filepath.Join(t.TempDir(), "job")
	ep := &db.PodcastEpisode{
		ID:             "ep-yt-1",
		PodcastID:      "pod-yt",
		AudioURL:       "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		DownloadStatus: "none",
	}
	prov := &fakeAudioProvider{ct: "audio/mp4"}

	// Using a nil httpClient proves prepareAudioChunks delegates to EpisodeAudioProvider
	// instead of attempting to HTTP GET the YouTube watch HTML page.
	chunks, cleanup, err := prepareAudioChunks(context.Background(), nil, config.Config{}, ep, config.ASRProviderDeepgram, jobDir, prov)
	if err != nil {
		// ffmpeg may fail on dummy bytes; assert provider was invoked first.
		if !prov.called || prov.epID != "ep-yt-1" {
			t.Fatalf("expected audio provider to be invoked, called=%v epID=%q err=%v", prov.called, prov.epID, err)
		}
		return
	}
	defer cleanup()
	if !prov.called || prov.epID != "ep-yt-1" {
		t.Fatalf("expected audio provider to be invoked, called=%v epID=%q", prov.called, prov.epID)
	}
	if len(chunks) == 0 {
		t.Fatal("expected at least one audio chunk")
	}
}

func TestEnqueueJobQueueFullRollback(t *testing.T) {
	fs := newFakeAIStore()
	fs.ai = config.AISettings{
		Enabled:     true,
		ASRProvider: "openai",
		ASRBaseURL:  "http://127.0.0.1:9999/v1",
		ASRModel:    "whisper-1",
	}
	fs.episodes["ep-full"] = &db.PodcastEpisode{
		ID:        "ep-full",
		PodcastID: "pod-1",
		Title:     "Full Queue Episode",
		AudioURL:  "https://example.com/ep.mp3",
	}

	mgr := NewManager(config.Config{}, fs, context.Background(), WithWorkers(0))
	t.Cleanup(mgr.Close)
	mgr.queueCh = make(chan aiJob, 1)
	mgr.queueCh <- aiJob{episodeID: "blocker", kind: "transcribe"}

	if _, started, err := mgr.EnqueueTranscribe(context.Background(), "ep-full", false, false, false); err == nil || started {
		t.Fatalf("expected queue full error, started=%v err=%v", started, err)
	}
	mgr.mu.Lock()
	stillQueued := mgr.queuedSet[jobKey("ep-full", "transcribe")]
	mgr.mu.Unlock()
	if stillQueued {
		t.Fatal("expected queuedSet marker rolled back when queue is full")
	}
	rec, _ := fs.GetPodcastEpisodeAI(context.Background(), "ep-full")
	if rec == nil || rec.TranscriptStatus != "failed" || !strings.Contains(rec.TranscriptError, "已满") {
		t.Fatalf("expected failed state with queue-full message, got %+v", rec)
	}
}

func TestManagerLifecycleClose(t *testing.T) {
	fs := newFakeAIStore()
	mgr := NewManager(config.Config{DataDir: t.TempDir()}, fs, context.Background(), WithWorkers(1))
	mgr.Close()
	mgr.Close() // idempotent
}
