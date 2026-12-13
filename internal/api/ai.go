package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"nas-audiobook-hub/internal/ai"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/config"
)

func (s *Server) aiManager() *ai.Manager {
	if s.AI != nil {
		return s.AI
	}
	s.aiOnce.Do(func() {
		s.fallbackAI = ai.NewManager(s.Cfg, s.DB, context.Background())
	})
	return s.fallbackAI
}

type AISettingsView struct {
	Enabled         bool   `json:"enabled"`
	UseProxy        bool   `json:"useProxy"`
	PodcastProxyURL string `json:"podcastProxyUrl"`
	ASRProvider     string `json:"asrProvider"`
	ASRBaseURL      string `json:"asrBaseUrl"`
	HasASRAPIKey    bool   `json:"hasAsrApiKey"`
	ASRAPIKeyMask   string `json:"asrApiKeyMask"`
	ASRModel        string `json:"asrModel"`
	ASRLanguage     string `json:"asrLanguage"`
	ASRDiarize      bool   `json:"asrDiarize"`
	LLMBaseURL      string `json:"llmBaseUrl"`
	HasLLMAPIKey    bool   `json:"hasLlmApiKey"`
	LLMAPIKeyMask   string `json:"llmApiKeyMask"`
	LLMModel        string `json:"llmModel"`
	SummaryLanguage string `json:"summaryLanguage"`
}

func buildAISettingsView(st config.AISettings, proxyURL string) AISettingsView {
	return AISettingsView{
		Enabled:         st.Enabled,
		UseProxy:        st.UseProxy,
		PodcastProxyURL: proxyURL,
		ASRProvider:     st.ASRProvider,
		ASRBaseURL:      st.ASRBaseURL,
		HasASRAPIKey:    strings.TrimSpace(st.ASRAPIKey) != "",
		ASRAPIKeyMask:   config.MaskSecret(st.ASRAPIKey),
		ASRModel:        st.ASRModel,
		ASRLanguage:     st.ASRLanguage,
		ASRDiarize:      st.ASRDiarize,
		LLMBaseURL:      st.LLMBaseURL,
		HasLLMAPIKey:    strings.TrimSpace(st.LLMAPIKey) != "",
		LLMAPIKeyMask:   config.MaskSecret(st.LLMAPIKey),
		LLMModel:        st.LLMModel,
		SummaryLanguage: st.SummaryLanguage,
	}
}

func requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	u := auth.UserFromContext(r.Context())
	if u == nil || !u.IsAdmin {
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "仅管理员可修改 AI 配置"})
		return false
	}
	return true
}

func (s *Server) handleGetAISettings(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	st, err := s.DB.GetAISettings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	rt, _ := s.DB.GetRuntimeSettings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": buildAISettingsView(st, rt.PodcastProxyURL),
	})
}

func (s *Server) handleSaveAISettings(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	cur, err := s.DB.GetAISettings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	var req struct {
		Enabled         *bool   `json:"enabled"`
		UseProxy        *bool   `json:"useProxy"`
		ASRProvider     *string `json:"asrProvider"`
		ASRBaseURL      *string `json:"asrBaseUrl"`
		ASRAPIKey       *string `json:"asrApiKey"`
		ClearASRAPIKey  bool    `json:"clearAsrApiKey"`
		ASRModel        *string `json:"asrModel"`
		ASRLanguage     *string `json:"asrLanguage"`
		ASRDiarize      *bool   `json:"asrDiarize"`
		LLMBaseURL      *string `json:"llmBaseUrl"`
		LLMAPIKey       *string `json:"llmApiKey"`
		ClearLLMAPIKey  bool    `json:"clearLlmApiKey"`
		LLMModel        *string `json:"llmModel"`
		SummaryLanguage *string `json:"summaryLanguage"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}

	next := cur
	if req.Enabled != nil {
		next.Enabled = *req.Enabled
	}
	if req.UseProxy != nil {
		next.UseProxy = *req.UseProxy
	}
	if req.ASRProvider != nil {
		next.ASRProvider = config.NormalizeASRProvider(*req.ASRProvider)
	}
	if req.ASRBaseURL != nil {
		v, vErr := config.ValidateHTTPBaseURL(*req.ASRBaseURL)
		if vErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "ASR " + vErr.Error()})
			return
		}
		next.ASRBaseURL = v
	}
	if req.ClearASRAPIKey {
		next.ASRAPIKey = ""
	} else if req.ASRAPIKey != nil && strings.TrimSpace(*req.ASRAPIKey) != "" {
		next.ASRAPIKey = strings.TrimSpace(*req.ASRAPIKey)
	}
	if req.ASRModel != nil {
		next.ASRModel = strings.TrimSpace(*req.ASRModel)
	}
	if req.ASRLanguage != nil {
		next.ASRLanguage = strings.TrimSpace(*req.ASRLanguage)
	}
	if req.ASRDiarize != nil {
		next.ASRDiarize = *req.ASRDiarize
	}
	if req.LLMBaseURL != nil {
		v, vErr := config.ValidateHTTPBaseURL(*req.LLMBaseURL)
		if vErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LLM " + vErr.Error()})
			return
		}
		next.LLMBaseURL = v
	}
	if req.ClearLLMAPIKey {
		next.LLMAPIKey = ""
	} else if req.LLMAPIKey != nil && strings.TrimSpace(*req.LLMAPIKey) != "" {
		next.LLMAPIKey = strings.TrimSpace(*req.LLMAPIKey)
	}
	if req.LLMModel != nil {
		next.LLMModel = strings.TrimSpace(*req.LLMModel)
	}
	if req.SummaryLanguage != nil {
		next.SummaryLanguage = strings.TrimSpace(*req.SummaryLanguage)
	}

	if err := s.DB.SaveAISettings(r.Context(), next); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	saved, _ := s.DB.GetAISettings(r.Context())
	rt, _ := s.DB.GetRuntimeSettings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": buildAISettingsView(saved, rt.PodcastProxyURL),
	})
}

func (s *Server) handleTestAISettings(w http.ResponseWriter, r *http.Request) {
	if !requireAdmin(w, r) {
		return
	}
	var req struct {
		Target         string  `json:"target"` // "asr" | "llm"
		UseProxy       *bool   `json:"useProxy"`
		ASRProvider    *string `json:"asrProvider"`
		ASRBaseURL     *string `json:"asrBaseUrl"`
		ASRAPIKey      *string `json:"asrApiKey"`
		ClearASRAPIKey bool    `json:"clearAsrApiKey"`
		ASRModel       *string `json:"asrModel"`
		LLMBaseURL     *string `json:"llmBaseUrl"`
		LLMAPIKey      *string `json:"llmApiKey"`
		ClearLLMAPIKey bool    `json:"clearLlmApiKey"`
		LLMModel       *string `json:"llmModel"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	res := s.aiManager().TestConnection(r.Context(), req.Target, &ai.TestOverride{
		UseProxy:       req.UseProxy,
		ASRProvider:    req.ASRProvider,
		ASRBaseURL:     req.ASRBaseURL,
		ASRAPIKey:      req.ASRAPIKey,
		ClearASRAPIKey: req.ClearASRAPIKey,
		ASRModel:       req.ASRModel,
		LLMBaseURL:     req.LLMBaseURL,
		LLMAPIKey:      req.LLMAPIKey,
		ClearLLMAPIKey: req.ClearLLMAPIKey,
		LLMModel:       req.LLMModel,
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGetPodcastEpisodeAI(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	ep, err := s.DB.GetPodcastEpisodeByID(r.Context(), id, u.Username)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	if ep == nil {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "单集不存在"})
		return
	}
	aiRec, err := s.DB.GetPodcastEpisodeAI(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"episode":      ep,
		"ai":           aiRec,
		"capabilities": s.aiManager().Capabilities(r.Context()),
	})
}

func (s *Server) handleTranscribePodcastEpisode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		AutoSummarize *bool `json:"autoSummarize"`
		AutoTranslate *bool `json:"autoTranslate"`
		Force         bool  `json:"force"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	autoSum := true
	if req.AutoSummarize != nil {
		autoSum = *req.AutoSummarize
	}
	autoTrans := false
	if req.AutoTranslate != nil {
		autoTrans = *req.AutoTranslate
	}
	rec, started, err := s.aiManager().EnqueueTranscribe(r.Context(), id, autoSum, autoTrans, req.Force)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ai":      rec,
		"started": started,
	})
}

func (s *Server) handleTranslatePodcastEpisode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		TargetLang string `json:"targetLang"`
		Force      bool   `json:"force"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	rec, started, err := s.aiManager().EnqueueTranslate(r.Context(), id, req.TargetLang, req.Force)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ai":      rec,
		"started": started,
	})
}

func (s *Server) handleSummarizePodcastEpisode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Force bool `json:"force"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	rec, started, err := s.aiManager().EnqueueSummarize(r.Context(), id, req.Force)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ai":      rec,
		"started": started,
	})
}

func (s *Server) handleUpdatePodcastEpisodeSpeakers(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		SpeakerNames map[string]string `json:"speakerNames"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	if err := s.DB.UpdatePodcastEpisodeAISpeakerNames(r.Context(), id, req.SpeakerNames); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "该单集暂无转写记录"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	rec, err := s.DB.GetPodcastEpisodeAI(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ai": rec})
}

func (s *Server) handleDeletePodcastEpisodeAI(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.aiManager().CancelAndDelete(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
