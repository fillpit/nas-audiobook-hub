package library

import (
	"context"
	"errors"
	"sync"

	"nas-audiobook-hub/internal/config"
	"nas-audiobook-hub/internal/db"
	"nas-audiobook-hub/internal/media"
)

// ErrBookNotFound indicates that the requested audiobook does not exist in storage.
var ErrBookNotFound = errors.New("书籍不存在")

// RelocateError wraps directory relocation failures that occur after metadata persistence.
type RelocateError struct {
	Err error
}

func (e *RelocateError) Error() string { return e.Err.Error() }
func (e *RelocateError) Unwrap() error { return e.Err }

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
