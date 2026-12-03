package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"nas-audiobook-hub/internal/db"
)

// MoveFileSafe moves src to dst, falling back to copy+sync+remove across filesystems.
func MoveFileSafe(src, dst string) error {
	if filepath.Clean(src) == filepath.Clean(dst) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o777); err != nil {
		return err
	}
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	var linkErr *os.LinkError
	if (errors.As(err, &linkErr) && errors.Is(linkErr.Err, syscall.EXDEV)) ||
		strings.Contains(strings.ToLower(err.Error()), "cross-device") {
		if err := CopyFileSafe(src, dst); err != nil {
			return err
		}
		return os.Remove(src)
	}
	return err
}

// CopyFileSafe copies src to dst atomically via a temporary file.
func CopyFileSafe(src, dst string) error {
	if filepath.Clean(src) == filepath.Clean(dst) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o777); err != nil {
		return err
	}
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmpDst := dst + ".tmp-copy"
	out, err := os.OpenFile(tmpDst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(out, in)
	syncErr := out.Sync()
	closeErr := out.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(tmpDst)
		if copyErr != nil {
			return copyErr
		}
		if syncErr != nil {
			return syncErr
		}
		return closeErr
	}
	if n != srcInfo.Size() {
		_ = os.Remove(tmpDst)
		return fmt.Errorf("copy size mismatch: got %d want %d", n, srcInfo.Size())
	}
	if err := os.Rename(tmpDst, dst); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	return nil
}

// MoveDirSafe moves a directory, falling back to recursive copy+remove across devices.
func MoveDirSafe(src, dst string) error {
	if filepath.Clean(src) == filepath.Clean(dst) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o777); err != nil {
		return err
	}
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	if err := copyDirRecursive(src, dst); err != nil {
		return err
	}
	return os.RemoveAll(src)
}

func copyDirRecursive(src, dst string) error {
	if err := os.MkdirAll(dst, 0o777); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		sp := filepath.Join(src, entry.Name())
		dp := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyDirRecursive(sp, dp); err != nil {
				return err
			}
			continue
		}
		if err := CopyFileSafe(sp, dp); err != nil {
			return err
		}
	}
	return nil
}

// CleanupEmptyParents removes empty directories up to stopRoot (never removing stopRoot itself).
func CleanupEmptyParents(dir, stopRoot string) {
	stopClean := filepath.Clean(stopRoot)
	cur := filepath.Clean(dir)
	for cur != stopClean && strings.HasPrefix(cur, stopClean+string(filepath.Separator)) {
		if filepath.Base(cur) == ".trash" {
			break
		}
		entries, err := os.ReadDir(cur)
		if err != nil || len(entries) > 0 {
			break
		}
		if err := os.Remove(cur); err != nil {
			break
		}
		cur = filepath.Dir(cur)
	}
}

// UniqueDir returns dst if unused, or appends " (2)", " (3)", ...
func UniqueDir(dst string) string {
	if _, err := os.Stat(dst); errors.Is(err, os.ErrNotExist) {
		return dst
	}
	for i := 2; i < 1000; i++ {
		cand := fmt.Sprintf("%s (%d)", dst, i)
		if _, err := os.Stat(cand); errors.Is(err, os.ErrNotExist) {
			return cand
		}
	}
	return fmt.Sprintf("%s (%d)", dst, time.Now().Unix())
}

// movePathToTrashBackup moves an existing directory or file at srcPath to trashDst.
// Empty directories are removed directly without polluting .trash.
func movePathToTrashBackup(srcPath, trashDst string) (bool, error) {
	st, err := os.Lstat(srcPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if st.IsDir() {
		entries, readErr := os.ReadDir(srcPath)
		if readErr == nil && len(entries) == 0 {
			if rmErr := os.Remove(srcPath); rmErr != nil {
				return false, rmErr
			}
			return false, nil
		}
		if mvErr := MoveDirSafe(srcPath, trashDst); mvErr != nil {
			return false, mvErr
		}
		return true, nil
	}
	if mvErr := MoveFileSafe(srcPath, trashDst); mvErr != nil {
		return false, mvErr
	}
	return true, nil
}

// restorePathFromTrashBackup rolls back a path previously moved by movePathToTrashBackup.
func restorePathFromTrashBackup(backupPath, origPath string) error {
	st, err := os.Lstat(backupPath)
	if err != nil {
		return err
	}
	if st.IsDir() {
		return MoveDirSafe(backupPath, origPath)
	}
	return MoveFileSafe(backupPath, origPath)
}

func (m *Manager) purgeUntrackedReplacedTrashEntries(ctx context.Context, cutoffUnix *int64) int {
	trashDir := m.Cfg.TrashDir()
	entries, err := os.ReadDir(trashDir)
	if err != nil {
		return 0
	}
	removed := 0
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "replaced-") {
			continue
		}
		fullPath := filepath.Join(trashDir, name)
		rel, relErr := filepath.Rel(m.Cfg.BookDir, fullPath)
		if relErr != nil {
			continue
		}
		relSlash := filepath.ToSlash(rel)
		if m.Store != nil {
			if b, bErr := m.Store.GetBookByRelDir(ctx, relSlash); bErr == nil && b != nil {
				continue
			}
		}
		if cutoffUnix != nil {
			info, infoErr := entry.Info()
			if infoErr != nil || info.ModTime().Unix() >= *cutoffUnix {
				continue
			}
		}
		if rmErr := os.RemoveAll(fullPath); rmErr == nil {
			removed++
		}
	}
	return removed
}

// MoveBooksToTrash moves entire book folders to BOOK_DIR/.trash/<book_id> and marks them trashed.
func (m *Manager) MoveBooksToTrash(ctx context.Context, bookIDs []string) (int, error) {
	moved := 0
	for _, id := range bookIDs {
		book, err := m.Store.GetBookByID(ctx, id)
		if err != nil || book == nil || book.Status == "trashed" {
			continue
		}
		srcAbs := filepath.Join(m.Cfg.BookDir, filepath.FromSlash(book.RelDir))
		trashDir := UniqueDir(filepath.Join(m.Cfg.TrashDir(), book.ID))
		if _, stErr := os.Stat(srcAbs); stErr == nil {
			if err := MoveDirSafe(srcAbs, trashDir); err != nil {
				return moved, err
			}
			CleanupEmptyParents(filepath.Dir(srcAbs), m.Cfg.BookDir)
		}
		trashRel, _ := filepath.Rel(m.Cfg.BookDir, trashDir)
		origRel := book.OriginalRelDir
		if origRel == "" {
			origRel = book.RelDir
		}
		if err := m.Store.SetBookTrashed(ctx, book.ID, filepath.ToSlash(trashRel), origRel); err != nil {
			return moved, err
		}
		moved++
	}
	return moved, nil
}

// RestoreBooksFromTrash restores trashed books back to their original BOOK_DIR path (or a collision-safe sibling).
func (m *Manager) RestoreBooksFromTrash(ctx context.Context, bookIDs []string) (int, error) {
	restored := 0
	for _, id := range bookIDs {
		book, err := m.Store.GetBookByID(ctx, id)
		if err != nil || book == nil || book.Status != "trashed" {
			continue
		}
		trashAbs := filepath.Join(m.Cfg.BookDir, filepath.FromSlash(book.RelDir))
		targetRel := book.OriginalRelDir
		if targetRel == "" {
			targetRel = filepath.Base(book.RelDir)
		}
		dstAbs := UniqueDir(filepath.Join(m.Cfg.BookDir, filepath.FromSlash(targetRel)))
		if _, stErr := os.Stat(trashAbs); stErr == nil {
			if err := MoveDirSafe(trashAbs, dstAbs); err != nil {
				return restored, err
			}
		}
		finalRel, _ := filepath.Rel(m.Cfg.BookDir, dstAbs)
		finalRelSlash := filepath.ToSlash(finalRel)

		eps, _, _ := m.Store.ListEpisodes(ctx, book.ID, db.EpisodeQuery{Order: "asc"})
		epRelPaths := make(map[string]string, len(eps))
		for _, ep := range eps {
			epRelPaths[ep.ID] = filepath.ToSlash(filepath.Join(finalRelSlash, filepath.Base(ep.RelPath)))
		}
		if err := m.Store.RestoreBook(ctx, book.ID, finalRelSlash, epRelPaths); err != nil {
			return restored, err
		}
		restored++
	}
	return restored, nil
}

// PurgeBooks permanently removes trashed books from disk and database.
func (m *Manager) PurgeBooks(ctx context.Context, bookIDs []string) (int, error) {
	purged := 0
	for _, id := range bookIDs {
		book, err := m.Store.GetBookByID(ctx, id)
		if err != nil || book == nil || book.Status != "trashed" {
			continue
		}
		trashAbs := filepath.Join(m.Cfg.BookDir, filepath.FromSlash(book.RelDir))
		_ = os.RemoveAll(trashAbs)
		if err := m.Store.DeleteBookHard(ctx, book.ID); err != nil {
			return purged, err
		}
		purged++
	}
	return purged, nil
}

// PurgeExpiredTrash deletes trashed books older than retentionDays.
func (m *Manager) PurgeExpiredTrash(ctx context.Context, retentionDays int) (int, error) {
	if retentionDays <= 0 {
		return 0, nil
	}
	cutoff := time.Now().Add(-time.Duration(retentionDays) * 24 * time.Hour).Unix()
	expired, err := m.Store.ListExpiredTrashedBooks(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	purged := 0
	if len(expired) > 0 {
		ids := make([]string, 0, len(expired))
		for _, b := range expired {
			ids = append(ids, b.ID)
		}
		n, pErr := m.PurgeBooks(ctx, ids)
		purged += n
		if pErr != nil {
			return purged, pErr
		}
	}
	purged += m.purgeUntrackedReplacedTrashEntries(ctx, &cutoff)
	return purged, nil
}

// EmptyTrash deletes all trashed books permanently.
func (m *Manager) EmptyTrash(ctx context.Context) (int, error) {
	trashed, err := m.Store.ListTrashedBooks(ctx)
	if err != nil {
		return 0, err
	}
	purged := 0
	if len(trashed) > 0 {
		ids := make([]string, 0, len(trashed))
		for _, b := range trashed {
			ids = append(ids, b.ID)
		}
		n, pErr := m.PurgeBooks(ctx, ids)
		purged += n
		if pErr != nil {
			return purged, pErr
		}
	}
	purged += m.purgeUntrackedReplacedTrashEntries(ctx, nil)
	return purged, nil
}
