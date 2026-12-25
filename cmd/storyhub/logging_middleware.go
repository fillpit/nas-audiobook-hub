package main

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/logging"
)

const stuckDumpCooldownSec = 300

var (
	httpReqSeq        atomic.Uint64
	lastStuckDumpUnix atomic.Int64
)

func isAppEndpoint(path string) bool {
	if strings.HasPrefix(path, "/api/") {
		return true
	}
	switch path {
	case "/login", "/ping", "/status":
		return true
	default:
		return false
	}
}

func isLongLivedOrStreamingPath(r *http.Request) bool {
	path := r.URL.Path
	// SSE progress events
	if strings.HasSuffix(path, "/events/progress") || strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		return true
	}
	// Web API audio streaming endpoints
	if (strings.HasPrefix(path, "/api/v1/episodes/") || strings.HasPrefix(path, "/api/v1/podcast-episodes/")) && strings.HasSuffix(path, "/stream") {
		return true
	}
	// ABS audio streaming and download endpoints
	if strings.HasPrefix(path, "/api/items/") && strings.Contains(path, "/file/") {
		return true
	}
	return false
}

func sanitizedTarget(r *http.Request) string {
	if r.URL.RawQuery == "" {
		return r.URL.Path
	}
	return r.URL.Path + "?" + logging.SanitizeQuery(r.URL.RawQuery)
}

func tryAcquireStuckDumpSlot(nowUnix int64) bool {
	for {
		prev := lastStuckDumpUnix.Load()
		if prev > 0 && nowUnix-prev < stuckDumpCooldownSec {
			return false
		}
		if lastStuckDumpUnix.CompareAndSwap(prev, nowUnix) {
			return true
		}
	}
}

func requestLoggingMiddleware(store *db.Store, slowThreshold, stuckThreshold time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			reqID := httpReqSeq.Add(1)
			path := r.URL.Path
			target := sanitizedTarget(r)
			appEndpoint := isAppEndpoint(path)
			enableWatchdog := appEndpoint && !isLongLivedOrStreamingPath(r)

			var slowTimer, stuckTimer *time.Timer
			if enableWatchdog {
				if slowThreshold > 0 {
					slowTimer = time.AfterFunc(slowThreshold, func() {
						log.Printf("[HTTP][SLOW] req=%d %s %s remote=%s elapsed=%s db={%s}",
							reqID, r.Method, target, r.RemoteAddr,
							time.Since(start).Round(time.Millisecond), store.StatsSummary())
					})
				}
				if stuckThreshold > 0 {
					stuckTimer = time.AfterFunc(stuckThreshold, func() {
						elapsed := time.Since(start).Round(time.Millisecond)
						log.Printf("[HTTP][STUCK] req=%d %s %s remote=%s elapsed=%s db={%s}",
							reqID, r.Method, target, r.RemoteAddr, elapsed, store.StatsSummary())
						if tryAcquireStuckDumpSlot(time.Now().Unix()) {
							logging.DumpGoroutines(fmt.Sprintf("http-stuck req=%d %s %s", reqID, r.Method, target))
						}
					})
				}
				defer func() {
					if slowTimer != nil {
						slowTimer.Stop()
					}
					if stuckTimer != nil {
						stuckTimer.Stop()
					}
				}()
			}

			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)

			dur := time.Since(start).Round(time.Millisecond)
			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}

			if appEndpoint || status >= 400 || dur >= 2*time.Second || logging.IsDebug() {
				if ctxErr := r.Context().Err(); ctxErr != nil {
					log.Printf("[HTTP] req=%d %s %s status=%d bytes=%d dur=%s remote=%s ctxErr=%v",
						reqID, r.Method, target, status, ww.BytesWritten(), dur, r.RemoteAddr, ctxErr)
				} else {
					log.Printf("[HTTP] req=%d %s %s status=%d bytes=%d dur=%s remote=%s",
						reqID, r.Method, target, status, ww.BytesWritten(), dur, r.RemoteAddr)
				}
			}
		})
	}
}
