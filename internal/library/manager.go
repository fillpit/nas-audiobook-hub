package library

import (
	"context"
	"sync"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/media"
)

type Manager struct {
	Cfg     config.Config
	Store   *db.Store
	Media   *media.Manager
	BaseCtx context.Context

	organizeMu     sync.Mutex
	bookDirMu      sync.Mutex
	progressMu     sync.RWMutex
	scrapeProgress DownloadProcessProgress
}
