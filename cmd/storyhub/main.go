package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"nas-audiobook-hub/internal/abs"
	"nas-audiobook-hub/internal/ai"
	"nas-audiobook-hub/internal/api"
	"nas-audiobook-hub/internal/auth"
	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/crypto"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/library"
	"nas-audiobook-hub/internal/logging"
	"nas-audiobook-hub/internal/media"
	"nas-audiobook-hub/internal/netutil"
	"nas-audiobook-hub/internal/playback"
	"nas-audiobook-hub/internal/podcast"
	"nas-audiobook-hub/internal/scraper"
	"nas-audiobook-hub/internal/webui"
)

var _ ai.EpisodeAudioProvider = (*podcast.Manager)(nil)

func main() {
	cfg := config.Load()
	if err := cfg.EnsureDirs(); err != nil {
		log.Fatalf("初始化目录失败: %v", err)
	}

	logHandle, err := logging.Setup(logging.Options{
		FilePath:   cfg.LogFilePath(),
		MaxSizeMB:  cfg.LogMaxSizeMB,
		MaxBackups: cfg.LogMaxBackups,
		Level:      cfg.LogLevel,
	})
	if err != nil {
		log.Fatalf("初始化日志失败: %v", err)
	}
	defer func() { _ = logHandle.Close() }()
	logTarget := logHandle.FilePath()
	if logTarget == "" {
		logTarget = "stderr-only"
	}
	log.Printf("[LOG] 日志系统已就绪: level=%s file=%s maxSizeMB=%d maxBackups=%d",
		cfg.LogLevel, logTarget, cfg.LogMaxSizeMB, cfg.LogMaxBackups)

	key, err := crypto.LoadOrCreateKey(cfg.SecretKeyPath())
	if err != nil {
		log.Fatalf("初始化加密密钥失败: %v", err)
	}

	store, err := db.Open(cfg.DBPath(), key, cfg)
	if err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	defer func() { _ = store.Close() }()

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()

	startDiagnosticSignalHandler(bgCtx, store)

	httpPool := netutil.NewTransportPool()
	mediaMgr := media.NewManager(cfg)
	libMgr := &library.Manager{Cfg: cfg, Store: store, Media: mediaMgr, BaseCtx: bgCtx}
	podMgr := podcast.NewManager(cfg, store, mediaMgr, bgCtx, podcast.WithTransportPool(httpPool))
	aiMgr := ai.NewManager(cfg, store, bgCtx, ai.WithTransportPool(httpPool), ai.WithAudioProvider(podMgr))
	sc := scraper.NewCoordinator()

	// Initial scan of existing audiobook library
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if sum, scanErr := libMgr.ScanBookLibrary(ctx); scanErr != nil {
			log.Printf("初始有声书库扫描警告: %v", scanErr)
		} else {
			log.Printf("初始有声书库扫描完成: 新增 %d, 更新 %d, 移除 %d", sum.Added, sum.Updated, sum.Removed)
		}
	}()

	router := NewRouterWithAll(cfg, store, libMgr, sc, mediaMgr, podMgr, aiMgr)

	go runBackgroundLoops(bgCtx, store, libMgr, podMgr, sc)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		activeDirs := libMgr.EffectiveDownloadDirs(context.Background())
		log.Printf("StoryHub 已启动: http://0.0.0.0:%s", cfg.Port)
		log.Printf("下载监控目录: %s | 有声书库目录: %s | 播客归档目录: %s", strings.Join(activeDirs, ", "), cfg.BookDir, cfg.EffectivePodcastDir())
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务异常退出: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	bgCancel()
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutCancel()
	_ = srv.Shutdown(shutCtx)
	aiMgr.Close()
	podMgr.Close()
	httpPool.CloseIdleConnections()
	log.Println("StoryHub 已安全退出")
}

func NewRouter(cfg config.Config, store *db.Store, libMgr *library.Manager, sc *scraper.Coordinator, mediaMgr *media.Manager) http.Handler {
	return NewRouterWithPodcast(cfg, store, libMgr, sc, mediaMgr, nil)
}

func NewRouterWithPodcast(cfg config.Config, store *db.Store, libMgr *library.Manager, sc *scraper.Coordinator, mediaMgr *media.Manager, podMgr *podcast.Manager) http.Handler {
	return NewRouterWithAll(cfg, store, libMgr, sc, mediaMgr, podMgr, nil)
}

func conditionalCompressMiddleware(next http.Handler) http.Handler {
	compressor := middleware.Compress(
		5,
		"application/json",
		"text/plain",
		"text/html",
		"text/css",
		"application/javascript",
		"text/javascript",
		"image/svg+xml",
	)
	compressed := compressor(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/events/progress") || strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			next.ServeHTTP(w, r)
			return
		}
		compressed.ServeHTTP(w, r)
	})
}

func NewRouterWithAll(cfg config.Config, store *db.Store, libMgr *library.Manager, sc *scraper.Coordinator, mediaMgr *media.Manager, podMgr *podcast.Manager, aiMgr *ai.Manager) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(middleware.RealIP)
	r.Use(requestLoggingMiddleware(store, 10*time.Second, 30*time.Second))
	r.Use(conditionalCompressMiddleware)

	if mediaMgr == nil {
		mediaMgr = media.NewManager(cfg)
	}
	if podMgr == nil {
		podMgr = podcast.NewManager(cfg, store, mediaMgr, context.Background(), podcast.WithWorkers(0))
	}
	if aiMgr == nil {
		aiMgr = ai.NewManager(cfg, store, context.Background(), ai.WithWorkers(0), ai.WithAudioProvider(podMgr))
	}
	authMgr := auth.NewAuthenticator(store, store.SigningKey())
	pbMgr := playback.NewManager(store)
	if sc != nil && store != nil {
		if st, err := store.GetRuntimeSettings(context.Background()); err == nil {
			sc.SetEnabledSources(st.ScraperSources)
		}
		store.OnRuntimeSettingsChange(func(st config.RuntimeSettings) {
			sc.SetEnabledSources(st.ScraperSources)
		})
	}
	apiSrv := &api.Server{Cfg: cfg, DB: store, Auth: authMgr, Lib: libMgr, Scraper: sc, Media: mediaMgr, Podcast: podMgr, AI: aiMgr, Playback: pbMgr}
	absSrv := abs.NewServerWithPodcast(cfg, store, mediaMgr, podMgr)
	absSrv.Auth = authMgr
	absSrv.Playback = pbMgr

	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	r.Mount("/api/v1", apiSrv.Routes())
	absSrv.MountRoutes(r)
	r.Handle("/*", webui.Handler())
	return r
}

func runBackgroundLoops(ctx context.Context, store *db.Store, libMgr *library.Manager, podMgr *podcast.Manager, sc *scraper.Coordinator) {
	lastScrape := time.Time{}
	lastTrashClean := time.Time{}
	lastPodcastRefresh := time.Now()

	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			st, err := store.GetRuntimeSettings(ctx)
			if err != nil {
				continue
			}
			if st.AutoScrapeEnabled {
				interval := time.Duration(st.AutoScrapeIntervalSec) * time.Second
				if interval < 5*time.Second {
					interval = 5 * time.Second
				}
				if time.Since(lastScrape) >= interval {
					lastScrape = time.Now()
					sum, pErr := libMgr.ProcessDownloads(ctx, sc, false)
					if pErr == nil && (sum.Processed > 0 || sum.Paused > 0) {
						log.Printf("自动整理刮削完成: 处理 %d 本 (匹配 %d, 暂停待确认 %d, 未匹配归档 %d, 失败 %d)",
							sum.Processed, sum.Matched, sum.Paused, sum.Unmatched, sum.Failed)
					}
				}
			}
			if podMgr != nil && st.PodcastAutoRefreshEnabled {
				podInterval := time.Duration(st.PodcastRefreshIntervalMin) * time.Minute
				if podInterval < 10*time.Minute {
					podInterval = 10 * time.Minute
				}
				if time.Since(lastPodcastRefresh) >= podInterval {
					lastPodcastRefresh = time.Now()
					go func() {
						rCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
						defer cancel()
						if res, rErr := podMgr.RefreshAll(rCtx); rErr == nil && res.NewEpisodes > 0 {
							log.Printf("播客定时刷新完成: 刷新 %d 档节目, 新增 %d 期单集", res.Refreshed, res.NewEpisodes)
						}
					}()
				}
			}
			if st.TrashRetentionDays > 0 && time.Since(lastTrashClean) >= 6*time.Hour {
				lastTrashClean = time.Now()
				if purged, err := libMgr.PurgeExpiredTrash(ctx, st.TrashRetentionDays); err == nil && purged > 0 {
					log.Printf("自动清理过期回收站书籍: %d 本", purged)
				}
			}
		}
	}
}
