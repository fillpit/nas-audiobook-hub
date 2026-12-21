package ai

import (
	"context"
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

	// Construct Manager without spawning background workers so enqueue/capabilities
	// state transitions are tested deterministically in-process.
	mgr := &Manager{
		Cfg:        config.Config{},
		Store:      fs,
		BaseCtx:    ctx,
		activeJobs: make(map[string]context.CancelFunc),
		queuedSet:  make(map[string]bool),
		queueCh:    make(chan aiJob, 16),
	}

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
