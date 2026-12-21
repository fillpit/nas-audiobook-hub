package ai

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/netutil"
)

const (
	aiWorkerCount         = 2
	asrRespHeaderTimeout  = 5 * time.Minute
	asrTotalTimeout       = 15 * time.Minute
	llmTotalTimeout       = 3 * time.Minute
	testConnectionTimeout = 30 * time.Second
)

type Capabilities struct {
	Enabled       bool   `json:"enabled"`
	ASRConfigured bool   `json:"asrConfigured"`
	LLMConfigured bool   `json:"llmConfigured"`
	ASRProvider   string `json:"asrProvider"`
	ASRModel      string `json:"asrModel"`
	LLMModel      string `json:"llmModel"`
}

type TestOverride struct {
	UseProxy       *bool
	ASRProvider    *string
	ASRBaseURL     *string
	ASRAPIKey      *string
	ClearASRAPIKey bool
	ASRModel       *string
	LLMBaseURL     *string
	LLMAPIKey      *string
	ClearLLMAPIKey bool
	LLMModel       *string
}

type TestResult struct {
	OK        bool   `json:"ok"`
	Message   string `json:"message"`
	LatencyMs int64  `json:"latencyMs"`
}

type aiJob struct {
	episodeID     string
	kind          string // "transcribe" | "summarize" | "translate"
	autoSummarize bool
	autoTranslate bool
	targetLang    string
}

func jobKey(episodeID, kind string) string {
	return episodeID + ":" + kind
}

// Option configures an AI Manager created by NewManager.
type Option func(*Manager)

// WithAudioProvider injects an EpisodeAudioProvider (typically *podcast.Manager)
// so undownloaded YouTube and remote episodes reuse podcast download logic.
func WithAudioProvider(p EpisodeAudioProvider) Option {
	return func(m *Manager) {
		m.audioProvider = p
	}
}

// WithTransportPool injects a shared netutil.TransportPool that is not closed when Manager.Close runs.
func WithTransportPool(pool *netutil.TransportPool) Option {
	return func(m *Manager) {
		if pool != nil {
			m.pool = pool
			m.ownsPool = false
		}
	}
}

// WithWorkers overrides the number of background AI worker goroutines (0 disables workers).
func WithWorkers(n int) Option {
	return func(m *Manager) {
		if n < 0 {
			n = 0
		}
		m.workerCount = n
	}
}

type Manager struct {
	Cfg     config.Config
	Store   Store
	BaseCtx context.Context

	mu            sync.Mutex
	activeJobs    map[string]context.CancelFunc
	queuedSet     map[string]bool
	queueCh       chan aiJob
	cancel        context.CancelFunc
	wg            sync.WaitGroup
	closeOnce     sync.Once
	pool          *netutil.TransportPool
	ownsPool      bool
	poolMu        sync.Mutex
	workerCount   int
	audioProvider EpisodeAudioProvider
}

func NewManager(cfg config.Config, store Store, baseCtx context.Context, opts ...Option) *Manager {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(baseCtx)
	m := &Manager{
		Cfg:         cfg,
		Store:       store,
		BaseCtx:     ctx,
		cancel:      cancel,
		activeJobs:  make(map[string]context.CancelFunc),
		queuedSet:   make(map[string]bool),
		queueCh:     make(chan aiJob, 512),
		workerCount: aiWorkerCount,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	if m.pool == nil {
		m.pool = netutil.NewTransportPool()
		m.ownsPool = true
	}
	m.initAndStart()
	return m
}

// Close cancels active jobs and background workers, waits for them to exit, and closes
// idle connections if this Manager owns its TransportPool. Close is idempotent.
func (m *Manager) Close() {
	m.closeOnce.Do(func() {
		if m.cancel != nil {
			m.cancel()
		}
		m.mu.Lock()
		for _, cancelFn := range m.activeJobs {
			if cancelFn != nil {
				cancelFn()
			}
		}
		m.mu.Unlock()
		m.wg.Wait()
		if m.ownsPool && m.pool != nil {
			m.pool.CloseIdleConnections()
		}
	})
}

func (m *Manager) transportPool() *netutil.TransportPool {
	m.poolMu.Lock()
	defer m.poolMu.Unlock()
	if m.pool == nil {
		m.pool = netutil.NewTransportPool()
		m.ownsPool = true
	}
	return m.pool
}

func (m *Manager) initAndStart() {
	if tmpDir := m.Cfg.AITmpDir(); tmpDir != "" {
		if entries, err := os.ReadDir(tmpDir); err == nil {
			for _, ent := range entries {
				_ = os.RemoveAll(filepath.Join(tmpDir, ent.Name()))
			}
		}
	}
	if m.Store != nil {
		ctx, cancel := context.WithTimeout(m.BaseCtx, 10*time.Second)
		_ = m.Store.ResetStalePodcastAIJobs(ctx)
		cancel()
	}
	for i := 0; i < m.workerCount; i++ {
		m.wg.Add(1)
		go m.worker()
	}
}

func (m *Manager) worker() {
	defer m.wg.Done()
	for {
		select {
		case <-m.BaseCtx.Done():
			return
		case job := <-m.queueCh:
			m.runJob(job)
		}
	}
}

func (m *Manager) Capabilities(ctx context.Context) Capabilities {
	st, err := m.Store.GetAISettings(ctx)
	if err != nil {
		return Capabilities{}
	}
	return Capabilities{
		Enabled:       st.Enabled,
		ASRConfigured: st.IsASRConfigured(),
		LLMConfigured: st.IsLLMConfigured(),
		ASRProvider:   st.ASRProvider,
		ASRModel:      st.ASRModel,
		LLMModel:      st.LLMModel,
	}
}

func (m *Manager) prepareEnabledEpisode(ctx context.Context, episodeID string, needASR, needLLM bool) (config.AISettings, *db.PodcastEpisode, error) {
	st, err := m.Store.GetAISettings(ctx)
	if err != nil {
		return config.AISettings{}, nil, err
	}
	if !st.Enabled {
		return config.AISettings{}, nil, fmt.Errorf("AI 功能尚未开启，请先前往「系统设置」启用")
	}
	if needASR && !st.IsASRConfigured() {
		return config.AISettings{}, nil, fmt.Errorf("请先在「系统设置」配置 ASR API Key 或自定义 ASR Base URL")
	}
	if needLLM && !st.IsLLMConfigured() {
		return config.AISettings{}, nil, fmt.Errorf("请先在「系统设置」配置 LLM API Key 或自定义 LLM Base URL")
	}
	ep, err := m.Store.GetPodcastEpisodeByID(ctx, episodeID, "")
	if err != nil {
		return config.AISettings{}, nil, err
	}
	if ep == nil {
		return config.AISettings{}, nil, fmt.Errorf("播客单集不存在")
	}
	return st, ep, nil
}

func (m *Manager) enqueueJob(
	ctx context.Context,
	job aiJob,
	markQueued func() error,
	markQueueFull func(msg string) error,
) (*db.PodcastEpisodeAI, bool, error) {
	key := jobKey(job.episodeID, job.kind)
	m.mu.Lock()
	if m.queuedSet[key] || m.activeJobs[key] != nil {
		m.mu.Unlock()
		cur, _ := m.Store.GetPodcastEpisodeAI(ctx, job.episodeID)
		return cur, false, nil
	}
	m.queuedSet[key] = true
	m.mu.Unlock()

	if err := markQueued(); err != nil {
		m.mu.Lock()
		delete(m.queuedSet, key)
		m.mu.Unlock()
		return nil, false, err
	}

	select {
	case m.queueCh <- job:
	default:
		m.mu.Lock()
		delete(m.queuedSet, key)
		m.mu.Unlock()
		const fullMsg = "AI 任务队列已满，请稍后再试"
		_ = markQueueFull(fullMsg)
		return nil, false, fmt.Errorf("%s", fullMsg)
	}

	updated, err := m.Store.GetPodcastEpisodeAI(ctx, job.episodeID)
	return updated, true, err
}

func (m *Manager) EnqueueTranscribe(ctx context.Context, episodeID string, autoSummarize, autoTranslate, force bool) (*db.PodcastEpisodeAI, bool, error) {
	st, ep, err := m.prepareEnabledEpisode(ctx, episodeID, true, false)
	if err != nil {
		return nil, false, err
	}
	if ep.DownloadStatus != "downloaded" && strings.TrimSpace(ep.AudioURL) == "" {
		return nil, false, fmt.Errorf("该单集没有可用音频文件或远程音频链接")
	}

	existing, err := m.Store.GetPodcastEpisodeAI(ctx, episodeID)
	if err != nil {
		return nil, false, err
	}
	if existing != nil && (existing.TranscriptStatus == "queued" || existing.TranscriptStatus == "processing") {
		return existing, false, nil
	}
	if existing != nil && existing.TranscriptStatus == "completed" && !force {
		if autoTranslate && st.IsLLMConfigured() && existing.TranslationStatus != "completed" && existing.TranslationStatus != "queued" && existing.TranslationStatus != "processing" {
			_, _, _ = m.EnqueueTranslate(ctx, episodeID, "", false)
		}
		if autoSummarize && st.IsLLMConfigured() && existing.SummaryStatus != "completed" && existing.SummaryStatus != "queued" && existing.SummaryStatus != "processing" {
			return m.EnqueueSummarize(ctx, episodeID, false)
		}
		cur, _ := m.Store.GetPodcastEpisodeAI(ctx, episodeID)
		return cur, false, nil
	}

	return m.enqueueJob(
		ctx,
		aiJob{
			episodeID:     episodeID,
			kind:          "transcribe",
			autoSummarize: autoSummarize,
			autoTranslate: autoTranslate,
		},
		func() error {
			return m.Store.UpsertPodcastEpisodeAITranscriptState(ctx, episodeID, ep.PodcastID, "queued", "queued", "")
		},
		func(msg string) error {
			return m.Store.UpsertPodcastEpisodeAITranscriptState(ctx, episodeID, ep.PodcastID, "failed", "", msg)
		},
	)
}

func (m *Manager) EnqueueSummarize(ctx context.Context, episodeID string, force bool) (*db.PodcastEpisodeAI, bool, error) {
	_, ep, err := m.prepareEnabledEpisode(ctx, episodeID, false, true)
	if err != nil {
		return nil, false, err
	}

	existing, err := m.Store.GetPodcastEpisodeAI(ctx, episodeID)
	if err != nil {
		return nil, false, err
	}
	if existing == nil || existing.TranscriptStatus != "completed" || (len(existing.Segments) == 0 && strings.TrimSpace(existing.TranscriptText) == "") {
		return nil, false, fmt.Errorf("请先完成单集转写后再生成章节摘要")
	}
	if existing.SummaryStatus == "queued" || existing.SummaryStatus == "processing" {
		return existing, false, nil
	}
	if existing.SummaryStatus == "completed" && !force {
		return existing, false, nil
	}

	return m.enqueueJob(
		ctx,
		aiJob{episodeID: episodeID, kind: "summarize"},
		func() error {
			return m.Store.UpdatePodcastEpisodeAISummaryState(ctx, episodeID, ep.PodcastID, "queued", "")
		},
		func(msg string) error {
			return m.Store.UpdatePodcastEpisodeAISummaryState(ctx, episodeID, ep.PodcastID, "failed", msg)
		},
	)
}

func (m *Manager) EnqueueTranslate(ctx context.Context, episodeID, targetLang string, force bool) (*db.PodcastEpisodeAI, bool, error) {
	st, ep, err := m.prepareEnabledEpisode(ctx, episodeID, false, true)
	if err != nil {
		return nil, false, err
	}

	existing, err := m.Store.GetPodcastEpisodeAI(ctx, episodeID)
	if err != nil {
		return nil, false, err
	}
	if existing == nil || existing.TranscriptStatus != "completed" || len(existing.Segments) == 0 {
		return nil, false, fmt.Errorf("请先完成单集转写后再生成双语翻译")
	}
	if existing.TranslationStatus == "queued" || existing.TranslationStatus == "processing" {
		return existing, false, nil
	}
	if existing.TranslationStatus == "completed" && !force {
		return existing, false, nil
	}

	resolvedLang := resolveTargetLanguage(targetLang, st.SummaryLanguage)
	return m.enqueueJob(
		ctx,
		aiJob{episodeID: episodeID, kind: "translate", targetLang: resolvedLang},
		func() error {
			return m.Store.UpdatePodcastEpisodeAITranslationState(ctx, episodeID, ep.PodcastID, "queued", resolvedLang, "")
		},
		func(msg string) error {
			return m.Store.UpdatePodcastEpisodeAITranslationState(ctx, episodeID, ep.PodcastID, "failed", resolvedLang, msg)
		},
	)
}

func (m *Manager) CancelAndDelete(ctx context.Context, episodeID string) error {
	prefix := episodeID + ":"
	m.mu.Lock()
	for k := range m.queuedSet {
		if strings.HasPrefix(k, prefix) {
			delete(m.queuedSet, k)
		}
	}
	for k, cancel := range m.activeJobs {
		if strings.HasPrefix(k, prefix) && cancel != nil {
			cancel()
		}
	}
	m.mu.Unlock()

	return m.Store.DeletePodcastEpisodeAI(ctx, episodeID)
}

func (m *Manager) runJob(job aiJob) {
	key := jobKey(job.episodeID, job.kind)
	jobCtx, cancel := context.WithCancel(m.BaseCtx)
	m.mu.Lock()
	if !m.queuedSet[key] {
		m.mu.Unlock()
		cancel()
		return
	}
	delete(m.queuedSet, key)
	m.activeJobs[key] = cancel
	m.mu.Unlock()

	defer func() {
		cancel()
		m.mu.Lock()
		delete(m.activeJobs, key)
		m.mu.Unlock()
	}()

	switch job.kind {
	case "transcribe":
		m.executeTranscribeJob(jobCtx, job.episodeID, job.autoSummarize, job.autoTranslate)
	case "summarize":
		m.executeSummarizeJob(jobCtx, job.episodeID)
	case "translate":
		m.executeTranslateJob(jobCtx, job.episodeID, job.targetLang)
	}
}

func (m *Manager) executeTranscribeJob(ctx context.Context, episodeID string, autoSummarize, autoTranslate bool) {
	ep, err := m.Store.GetPodcastEpisodeByID(ctx, episodeID, "")
	if err != nil || ep == nil {
		return
	}
	st, err := m.Store.GetAISettings(ctx)
	if err != nil {
		_ = m.Store.UpsertPodcastEpisodeAITranscriptState(m.BaseCtx, episodeID, ep.PodcastID, "failed", "", err.Error())
		return
	}
	if !st.Enabled || !st.IsASRConfigured() {
		_ = m.Store.UpsertPodcastEpisodeAITranscriptState(m.BaseCtx, episodeID, ep.PodcastID, "failed", "", "AI 未启用或未配置 ASR 服务")
		return
	}

	_ = m.Store.UpsertPodcastEpisodeAITranscriptState(ctx, episodeID, ep.PodcastID, "processing", "preparing", "")

	asrCtx, asrCancel := context.WithTimeout(ctx, asrTotalTimeout)
	defer asrCancel()
	httpClient := m.buildHTTPClient(asrCtx, st.UseProxy, asrRespHeaderTimeout, asrTotalTimeout)

	jobDir := filepath.Join(m.Cfg.AITmpDir(), episodeID)
	chunks, cleanup, err := prepareAudioChunks(asrCtx, httpClient, m.Cfg, ep, st.ASRProvider, jobDir, m.audioProvider)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		log.Printf("AI 音频准备失败 [%s]: %v", ep.Title, err)
		_ = m.Store.UpsertPodcastEpisodeAITranscriptState(m.BaseCtx, episodeID, ep.PodcastID, "failed", "", err.Error())
		return
	}
	defer cleanup()

	_ = m.Store.UpsertPodcastEpisodeAITranscriptState(ctx, episodeID, ep.PodcastID, "processing", "transcribing", "")

	var res *asrResult
	if st.ASRProvider == config.ASRProviderOpenAI {
		res, err = transcribeOpenAI(asrCtx, httpClient, st, chunks)
	} else {
		res, err = transcribeDeepgram(asrCtx, httpClient, st, chunks[0])
	}
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		log.Printf("AI 语音转写失败 [%s]: %v", ep.Title, err)
		_ = m.Store.UpsertPodcastEpisodeAITranscriptState(m.BaseCtx, episodeID, ep.PodcastID, "failed", "", err.Error())
		return
	}

	if err := m.Store.SavePodcastEpisodeAITranscriptResult(
		m.BaseCtx,
		episodeID,
		ep.PodcastID,
		st.ASRProvider,
		st.ASRModel,
		res.DetectedLanguage,
		res.DurationSec,
		res.HasDiarization,
		res.SpeakerCount,
		res.Segments,
		res.PlainText,
	); err != nil {
		_ = m.Store.UpsertPodcastEpisodeAITranscriptState(m.BaseCtx, episodeID, ep.PodcastID, "failed", "", err.Error())
		return
	}

	if autoTranslate && st.IsLLMConfigured() {
		m.executeTranslateJob(ctx, episodeID, "")
	}
	if autoSummarize && st.IsLLMConfigured() {
		m.executeSummarizeJob(ctx, episodeID)
	}
}

func (m *Manager) executeTranslateJob(ctx context.Context, episodeID, targetLang string) {
	ep, err := m.Store.GetPodcastEpisodeByID(ctx, episodeID, "")
	if err != nil || ep == nil {
		return
	}
	aiRec, err := m.Store.GetPodcastEpisodeAI(ctx, episodeID)
	if err != nil || aiRec == nil {
		return
	}
	st, err := m.Store.GetAISettings(ctx)
	if err != nil {
		_ = m.Store.UpdatePodcastEpisodeAITranslationState(m.BaseCtx, episodeID, ep.PodcastID, "failed", targetLang, err.Error())
		return
	}
	resolvedLang := resolveTargetLanguage(targetLang, st.SummaryLanguage)
	if !st.Enabled || !st.IsLLMConfigured() {
		_ = m.Store.UpdatePodcastEpisodeAITranslationState(m.BaseCtx, episodeID, ep.PodcastID, "failed", resolvedLang, "AI 未启用或未配置 LLM 服务")
		return
	}

	_ = m.Store.UpdatePodcastEpisodeAITranslationState(ctx, episodeID, ep.PodcastID, "processing", resolvedLang, "")

	llmCtx, llmCancel := context.WithTimeout(ctx, asrTotalTimeout)
	defer llmCancel()
	httpClient := m.buildHTTPClient(llmCtx, st.UseProxy, llmTotalTimeout, llmTotalTimeout)

	translations, err := translateSegments(llmCtx, httpClient, st, ep, ep.PodcastTitle, aiRec.Segments, resolvedLang)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		log.Printf("AI 双语翻译失败 [%s]: %v", ep.Title, err)
		_ = m.Store.UpdatePodcastEpisodeAITranslationState(m.BaseCtx, episodeID, ep.PodcastID, "failed", resolvedLang, err.Error())
		return
	}

	if err := m.Store.SavePodcastEpisodeAITranslationResult(
		m.BaseCtx,
		episodeID,
		ep.PodcastID,
		st.LLMModel,
		resolvedLang,
		translations,
	); err != nil {
		_ = m.Store.UpdatePodcastEpisodeAITranslationState(m.BaseCtx, episodeID, ep.PodcastID, "failed", resolvedLang, err.Error())
	}
}

func (m *Manager) executeSummarizeJob(ctx context.Context, episodeID string) {
	ep, err := m.Store.GetPodcastEpisodeByID(ctx, episodeID, "")
	if err != nil || ep == nil {
		return
	}
	aiRec, err := m.Store.GetPodcastEpisodeAI(ctx, episodeID)
	if err != nil || aiRec == nil {
		return
	}
	st, err := m.Store.GetAISettings(ctx)
	if err != nil {
		_ = m.Store.UpdatePodcastEpisodeAISummaryState(m.BaseCtx, episodeID, ep.PodcastID, "failed", err.Error())
		return
	}
	if !st.Enabled || !st.IsLLMConfigured() {
		_ = m.Store.UpdatePodcastEpisodeAISummaryState(m.BaseCtx, episodeID, ep.PodcastID, "failed", "AI 未启用或未配置 LLM 服务")
		return
	}

	_ = m.Store.UpdatePodcastEpisodeAISummaryState(ctx, episodeID, ep.PodcastID, "processing", "")

	llmCtx, llmCancel := context.WithTimeout(ctx, llmTotalTimeout)
	defer llmCancel()
	httpClient := m.buildHTTPClient(llmCtx, st.UseProxy, llmTotalTimeout, llmTotalTimeout)

	sumRes, err := summarizeTranscript(
		llmCtx,
		httpClient,
		st,
		ep,
		ep.PodcastTitle,
		aiRec.Segments,
		aiRec.TranscriptText,
		aiRec.SpeakerNames,
		aiRec.TranscriptDurationSec,
	)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		log.Printf("AI 章节摘要生成失败 [%s]: %v", ep.Title, err)
		_ = m.Store.UpdatePodcastEpisodeAISummaryState(m.BaseCtx, episodeID, ep.PodcastID, "failed", err.Error())
		return
	}

	if err := m.Store.SavePodcastEpisodeAISummaryResult(
		m.BaseCtx,
		episodeID,
		ep.PodcastID,
		st.LLMModel,
		sumRes.Overview,
		sumRes.KeyPoints,
		sumRes.Chapters,
	); err != nil {
		_ = m.Store.UpdatePodcastEpisodeAISummaryState(m.BaseCtx, episodeID, ep.PodcastID, "failed", err.Error())
	}
}

func (m *Manager) TestConnection(ctx context.Context, target string, override *TestOverride) TestResult {
	started := time.Now()
	st, err := m.Store.GetAISettings(ctx)
	if err != nil {
		return TestResult{OK: false, Message: err.Error(), LatencyMs: time.Since(started).Milliseconds()}
	}
	if override != nil {
		if override.UseProxy != nil {
			st.UseProxy = *override.UseProxy
		}
		if override.ASRProvider != nil {
			st.ASRProvider = config.NormalizeASRProvider(*override.ASRProvider)
		}
		if override.ASRBaseURL != nil {
			v, vErr := config.ValidateHTTPBaseURL(*override.ASRBaseURL)
			if vErr != nil {
				return TestResult{OK: false, Message: vErr.Error(), LatencyMs: time.Since(started).Milliseconds()}
			}
			st.ASRBaseURL = v
		}
		if override.ClearASRAPIKey {
			st.ASRAPIKey = ""
		} else if override.ASRAPIKey != nil && strings.TrimSpace(*override.ASRAPIKey) != "" {
			st.ASRAPIKey = strings.TrimSpace(*override.ASRAPIKey)
		}
		if override.ASRModel != nil && strings.TrimSpace(*override.ASRModel) != "" {
			st.ASRModel = strings.TrimSpace(*override.ASRModel)
		}
		if override.LLMBaseURL != nil {
			v, vErr := config.ValidateHTTPBaseURL(*override.LLMBaseURL)
			if vErr != nil {
				return TestResult{OK: false, Message: vErr.Error(), LatencyMs: time.Since(started).Milliseconds()}
			}
			if v != "" {
				st.LLMBaseURL = v
			} else {
				st.LLMBaseURL = config.DefaultOpenAIBaseURL
			}
		}
		if override.ClearLLMAPIKey {
			st.LLMAPIKey = ""
		} else if override.LLMAPIKey != nil && strings.TrimSpace(*override.LLMAPIKey) != "" {
			st.LLMAPIKey = strings.TrimSpace(*override.LLMAPIKey)
		}
		if override.LLMModel != nil && strings.TrimSpace(*override.LLMModel) != "" {
			st.LLMModel = strings.TrimSpace(*override.LLMModel)
		}
	}

	testCtx, cancel := context.WithTimeout(ctx, testConnectionTimeout)
	defer cancel()
	client := m.buildHTTPClient(testCtx, st.UseProxy, testConnectionTimeout, testConnectionTimeout)

	switch strings.ToLower(strings.TrimSpace(target)) {
	case "asr":
		if !st.IsASRConfigured() {
			return TestResult{OK: false, Message: "请先填写 ASR API Key（或配置自定义 ASR Base URL）", LatencyMs: time.Since(started).Milliseconds()}
		}
		if st.ASRProvider == config.ASRProviderOpenAI {
			base := strings.TrimRight(strings.TrimSpace(st.ASRBaseURL), "/")
			if base == "" {
				base = config.DefaultOpenAIBaseURL
			}
			base = strings.TrimSuffix(base, "/audio/transcriptions")
			req, reqErr := http.NewRequestWithContext(testCtx, http.MethodGet, base+"/models", nil)
			if reqErr != nil {
				return TestResult{OK: false, Message: reqErr.Error(), LatencyMs: time.Since(started).Milliseconds()}
			}
			if key := strings.TrimSpace(st.ASRAPIKey); key != "" {
				req.Header.Set("Authorization", "Bearer "+key)
			}
			resp, doErr := client.Do(req)
			if doErr != nil {
				return TestResult{OK: false, Message: fmt.Sprintf("连接 ASR 失败: %v", doErr), LatencyMs: time.Since(started).Milliseconds()}
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return TestResult{OK: false, Message: fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncateErrText(string(body))), LatencyMs: time.Since(started).Milliseconds()}
			}
			return TestResult{OK: true, Message: "OpenAI 兼容 ASR 服务连接成功", LatencyMs: time.Since(started).Milliseconds()}
		}

		base := strings.TrimRight(strings.TrimSpace(st.ASRBaseURL), "/")
		if base == "" {
			base = config.DefaultDeepgramBaseURL
		}
		req, reqErr := http.NewRequestWithContext(testCtx, http.MethodGet, base+"/v1/models", nil)
		if reqErr != nil {
			return TestResult{OK: false, Message: reqErr.Error(), LatencyMs: time.Since(started).Milliseconds()}
		}
		if key := strings.TrimSpace(st.ASRAPIKey); key != "" {
			req.Header.Set("Authorization", "Token "+key)
		}
		resp, doErr := client.Do(req)
		if doErr != nil {
			return TestResult{OK: false, Message: fmt.Sprintf("连接 Deepgram 失败: %v", doErr), LatencyMs: time.Since(started).Milliseconds()}
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return TestResult{OK: false, Message: fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncateErrText(string(body))), LatencyMs: time.Since(started).Milliseconds()}
		}
		return TestResult{OK: true, Message: "Deepgram 连接验证通过", LatencyMs: time.Since(started).Milliseconds()}

	case "llm":
		if !st.IsLLMConfigured() {
			return TestResult{OK: false, Message: "请先填写 LLM API Key（或配置自定义 LLM Base URL）", LatencyMs: time.Since(started).Milliseconds()}
		}
		endpoint := resolveLLMChatURL(st.LLMBaseURL)
		model := strings.TrimSpace(st.LLMModel)
		if model == "" {
			model = config.DefaultLLMModel
		}
		reply, callErr := callChatCompletions(
			testCtx,
			client,
			endpoint,
			st.LLMAPIKey,
			model,
			"Reply with exactly: OK",
			"ping",
			false,
		)
		if callErr != nil {
			return TestResult{OK: false, Message: callErr.Error(), LatencyMs: time.Since(started).Milliseconds()}
		}
		return TestResult{
			OK:        true,
			Message:   fmt.Sprintf("LLM 连接正常（模型 %s 响应：%s）", model, truncateErrText(reply)),
			LatencyMs: time.Since(started).Milliseconds(),
		}

	default:
		return TestResult{OK: false, Message: "未知测试目标，仅支持 asr 或 llm", LatencyMs: time.Since(started).Milliseconds()}
	}
}

func (m *Manager) buildHTTPClient(ctx context.Context, useProxy bool, respHeaderTimeout, totalTimeout time.Duration) *http.Client {
	proxyURL := ""
	if useProxy && m.Store != nil {
		if rt, err := m.Store.GetRuntimeSettings(ctx); err == nil {
			proxyURL = rt.PodcastProxyURL
		}
	}
	return m.transportPool().Client(proxyURL, respHeaderTimeout, totalTimeout, nil)
}
