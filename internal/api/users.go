package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/httpx"
)

const minUserPasswordLen = 4

func requirePermissionMiddleware(check func(u *db.User) bool, msg string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := auth.UserFromContext(r.Context())
			if !check(u) {
				httpx.WriteError(w, http.StatusForbidden, msg)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func requireAdminMiddleware(next http.Handler) http.Handler {
	return requirePermissionMiddleware(func(u *db.User) bool {
		return u != nil && u.IsAdmin
	}, "需要管理员权限")(next)
}

func requireAudiobookMiddleware(next http.Handler) http.Handler {
	return requirePermissionMiddleware(func(u *db.User) bool {
		return u.CanAccessAudiobooks()
	}, "当前账号无权访问有声书库")(next)
}

func requirePodcastMiddleware(next http.Handler) http.Handler {
	return requirePermissionMiddleware(func(u *db.User) bool {
		return u.CanAccessPodcasts()
	}, "当前账号无权访问播客库")(next)
}

func requirePodcastManageMiddleware(next http.Handler) http.Handler {
	return requirePermissionMiddleware(func(u *db.User) bool {
		return u.CanManagePodcasts()
	}, "当前账号无权管理播客订阅与下载")(next)
}

func requireAIMiddleware(next http.Handler) http.Handler {
	return requirePermissionMiddleware(func(u *db.User) bool {
		return u.CanUseAI()
	}, "当前账号无权执行播客 AI 处理")(next)
}

func (s *Server) handlePublicUsers(w http.ResponseWriter, r *http.Request) {
	st, err := s.DB.GetRuntimeSettings(r.Context())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !st.PublicLoginUsersEnabled {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled": false,
			"users":   []db.PublicUser{},
		})
		return
	}
	users, err := s.DB.ListPublicLoginUsers(r.Context())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": true,
		"users":   users,
	})
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	u := auth.UserFromContext(r.Context())
	if u == nil {
		httpx.WriteError(w, http.StatusUnauthorized, "未登录")
		return
	}
	var req struct {
		DisplayName string `json:"displayName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	updated, err := s.DB.UpdateUserDisplayName(r.Context(), u.ID, req.DisplayName)
	if err != nil {
		if errors.Is(err, db.ErrUserNotFound) {
			httpx.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": updated})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.DB.ListUsers(r.Context())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": users})
}

func (s *Server) handleGetUser(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	u, err := s.DB.GetUserByID(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if u == nil {
		httpx.WriteError(w, http.StatusNotFound, db.ErrUserNotFound.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string         `json:"username"`
		DisplayName string         `json:"displayName"`
		Password    string         `json:"password"`
		IsAdmin     bool           `json:"isAdmin"`
		IsDisabled  bool           `json:"isDisabled"`
		Policy      *db.UserPolicy `json:"policy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if len(strings.TrimSpace(req.Password)) < minUserPasswordLen {
		httpx.WriteError(w, http.StatusBadRequest, "密码长度至少 4 位")
		return
	}
	created, err := s.DB.CreateUser(r.Context(), db.CreateUserInput{
		Username:    req.Username,
		DisplayName: req.DisplayName,
		Password:    req.Password,
		IsAdmin:     req.IsAdmin,
		IsDisabled:  req.IsDisabled,
		Policy:      req.Policy,
	})
	if err != nil {
		switch {
		case errors.Is(err, db.ErrInvalidUsername):
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, db.ErrUserExists):
			httpx.WriteError(w, http.StatusConflict, err.Error())
		default:
			httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": created})
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	actor := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	var req struct {
		DisplayName *string        `json:"displayName"`
		IsAdmin     *bool          `json:"isAdmin"`
		IsDisabled  *bool          `json:"isDisabled"`
		Policy      *db.UserPolicy `json:"policy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if actor != nil && actor.ID == id {
		if req.IsDisabled != nil && *req.IsDisabled {
			httpx.WriteError(w, http.StatusBadRequest, "不能禁用当前登录的管理员账号")
			return
		}
		if req.IsAdmin != nil && !*req.IsAdmin {
			httpx.WriteError(w, http.StatusBadRequest, "不能取消当前登录账号的管理员身份")
			return
		}
	}
	updated, err := s.DB.UpdateUser(r.Context(), id, db.UpdateUserPatch{
		DisplayName: req.DisplayName,
		IsAdmin:     req.IsAdmin,
		IsDisabled:  req.IsDisabled,
		Policy:      req.Policy,
	})
	if err != nil {
		switch {
		case errors.Is(err, db.ErrUserNotFound):
			httpx.WriteError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, db.ErrLastActiveAdmin):
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
		default:
			httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": updated})
}

func (s *Server) handleResetUserPassword(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		NewPassword string `json:"newPassword"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if len(strings.TrimSpace(req.NewPassword)) < minUserPasswordLen {
		httpx.WriteError(w, http.StatusBadRequest, "新密码长度至少 4 位")
		return
	}
	updated, err := s.DB.ResetUserPassword(r.Context(), id, req.NewPassword)
	if err != nil {
		if errors.Is(err, db.ErrUserNotFound) {
			httpx.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	resp := map[string]any{"ok": true, "user": updated}
	if actor := auth.UserFromContext(r.Context()); actor != nil && actor.ID == updated.ID && s.Auth != nil {
		resp["token"] = s.Auth.SignTokenForUser(updated)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRevokeUserTokens(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	updated, err := s.DB.RevokeUserTokens(r.Context(), id)
	if err != nil {
		if errors.Is(err, db.ErrUserNotFound) {
			httpx.WriteError(w, http.StatusNotFound, err.Error())
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": updated})
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	actor := auth.UserFromContext(r.Context())
	id := chi.URLParam(r, "id")
	if actor != nil && actor.ID == id {
		httpx.WriteError(w, http.StatusBadRequest, "不能删除当前登录账号")
		return
	}
	if err := s.DB.DeleteUser(r.Context(), id); err != nil {
		switch {
		case errors.Is(err, db.ErrUserNotFound):
			httpx.WriteError(w, http.StatusNotFound, err.Error())
		case errors.Is(err, db.ErrLastActiveAdmin):
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
		default:
			httpx.WriteError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
