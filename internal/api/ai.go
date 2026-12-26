package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/config"
)

func (s *Server) handleGetAISettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.DB.GetAISettings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	rt, _ := s.DB.GetRuntimeSettings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": st.MaskedView(rt.PodcastProxyURL),
	})
}

func (s *Server) handleSaveAISettings(w http.ResponseWriter, r *http.Request) {
	cur, err := s.DB.GetAISettings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	var patch config.AISettingsPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}

	next, pErr := config.ApplyAISettingsPatch(cur, patch)
	if pErr != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": pErr.Error()})
		return
	}

	if err := s.DB.SaveAISettings(r.Context(), next); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	saved, _ := s.DB.GetAISettings(r.Context())
	rt, _ := s.DB.GetRuntimeSettings(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": saved.MaskedView(rt.PodcastProxyURL),
	})
}

func (s *Server) handleTestAISettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"` // "asr" | "llm"
		config.AISettingsPatch
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求格式错误"})
		return
	}
	if !s.requireAI(w) {
		return
	}
	res := s.AI.TestConnection(r.Context(), req.Target, &req.AISettingsPatch)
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
	if !s.requireAI(w) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"episode":      ep,
		"ai":           aiRec,
		"capabilities": s.AI.Capabilities(r.Context()),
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
	if !s.requireAI(w) {
		return
	}
	rec, started, err := s.AI.EnqueueTranscribe(r.Context(), id, autoSum, autoTrans, req.Force)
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
	if !s.requireAI(w) {
		return
	}
	rec, started, err := s.AI.EnqueueTranslate(r.Context(), id, req.TargetLang, req.Force)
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
	if !s.requireAI(w) {
		return
	}
	rec, started, err := s.AI.EnqueueSummarize(r.Context(), id, req.Force)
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
	if !s.requireAI(w) {
		return
	}
	if err := s.AI.CancelAndDelete(r.Context(), id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
