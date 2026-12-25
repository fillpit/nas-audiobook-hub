package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/db"
)

func (s *Server) handleListeningStats(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if u == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "未授权"})
		return
	}

	q := r.URL.Query()
	rangeKey := strings.TrimSpace(q.Get("range"))
	_, defaultOffsetSec := time.Now().Zone()
	tzOffsetMin := defaultOffsetSec / 60
	if rawTZ := strings.TrimSpace(q.Get("tzOffsetMin")); rawTZ != "" {
		if parsed, err := strconv.Atoi(rawTZ); err == nil {
			tzOffsetMin = parsed
		}
	}

	ov, err := s.DB.GetListeningStats(r.Context(), db.ListeningStatsFilter{
		Username:      u.Username,
		RangeKey:      rangeKey,
		TZOffsetMin:   tzOffsetMin,
		AllowBooks:    u.CanAccessAudiobooks(),
		AllowPodcasts: u.CanAccessPodcasts(),
		Now:           time.Now(),
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleListeningHistory(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if u == nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "未授权"})
		return
	}

	q := r.URL.Query()
	mediaType := strings.TrimSpace(q.Get("mediaType"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}

	items, total, err := s.DB.ListListeningHistory(
		r.Context(),
		u.Username,
		mediaType,
		u.CanAccessAudiobooks(),
		u.CanAccessPodcasts(),
		offset,
		limit,
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":  items,
		"total":  total,
		"offset": offset,
		"limit":  limit,
	})
}
