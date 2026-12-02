package library

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DownloadDirStatus describes the runtime accessibility of a configured download directory.
type DownloadDirStatus struct {
	Path     string `json:"path"`
	Exists   bool   `json:"exists"`
	Readable bool   `json:"readable"`
	Writable bool   `json:"writable"`
	Error    string `json:"error"`
}

// DirEntryInfo represents a child subdirectory returned by BrowseDirectories.
type DirEntryInfo struct {
	Name                string `json:"name"`
	Path                string `json:"path"`
	CanSelect           bool   `json:"canSelect"`
	SelectBlockedReason string `json:"selectBlockedReason"`
}

// CurrentDirInfo describes the currently browsed directory.
type CurrentDirInfo struct {
	Path                string `json:"path"`
	Parent              string `json:"parent"`
	CanSelect           bool   `json:"canSelect"`
	SelectBlockedReason string `json:"selectBlockedReason"`
	Readable            bool   `json:"readable"`
	Writable            bool   `json:"writable"`
}

// QuickPath provides quick jump shortcuts in the directory browser.
type QuickPath struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// BrowseDirsResult is the payload returned by BrowseDirectories.
type BrowseDirsResult struct {
	Current    CurrentDirInfo `json:"current"`
	QuickPaths []QuickPath    `json:"quickPaths"`
	Entries    []DirEntryInfo `json:"entries"`
}

func normalizePathForCompare(p string) string {
	cleaned := filepath.Clean(strings.TrimSpace(p))
	if cleaned == "" {
		return ""
	}
	if !filepath.IsAbs(cleaned) {
		if abs, err := filepath.Abs(cleaned); err == nil {
			cleaned = filepath.Clean(abs)
		}
	}
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		return filepath.Clean(resolved)
	}
	parent := filepath.Dir(cleaned)
	if parent != cleaned {
		if resolvedParent, err := filepath.EvalSymlinks(parent); err == nil {
			return filepath.Clean(filepath.Join(resolvedParent, filepath.Base(cleaned)))
		}
	}
	return cleaned
}

func pathContainsOrEqual(ancestor, child string) bool {
	a := normalizePathForCompare(ancestor)
	c := normalizePathForCompare(child)
	if a == "" || c == "" {
		return false
	}
	if a == c {
		return true
	}
	if filepath.Dir(a) == a {
		return strings.HasPrefix(c, a)
	}
	return strings.HasPrefix(c, a+string(filepath.Separator))
}

func pathsOverlap(a, b string) bool {
	return pathContainsOrEqual(a, b) || pathContainsOrEqual(b, a)
}

var blockedSystemPrefixes = []string{
	"/bin",
	"/sbin",
	"/usr",
	"/etc",
	"/proc",
	"/sys",
	"/dev",
	"/boot",
	"/lib",
	"/lib64",
	"/System",
}

func isSystemBlockedDir(p string) bool {
	cleaned := filepath.Clean(strings.TrimSpace(p))
	if cleaned == "" {
		return true
	}
	if filepath.Dir(cleaned) == cleaned {
		return true
	}
	norm := normalizePathForCompare(cleaned)
	if filepath.Dir(norm) == norm {
		return true
	}
	for _, sysDir := range blockedSystemPrefixes {
		if pathContainsOrEqual(sysDir, cleaned) || pathContainsOrEqual(sysDir, norm) {
			return true
		}
	}
	return false
}

func checkDirSelectPolicy(candidate, bookDir, dataDir string) (bool, string) {
	if !filepath.IsAbs(candidate) {
		return false, "必须使用绝对路径"
	}
	if isSystemBlockedDir(candidate) {
		return false, "不能选择系统根目录或系统关键目录"
	}
	if bookDir != "" && pathsOverlap(candidate, bookDir) {
		return false, "不能与正式有声书库目录 (BOOK_DIR) 重叠或嵌套"
	}
	if dataDir != "" && pathsOverlap(candidate, dataDir) {
		return false, "不能与数据库缓存目录 (DATA_DIR) 重叠或嵌套"
	}
	return true, ""
}

func checkDirReadable(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("目录不存在（如在 Docker 中运行，请确认已在 volumes 中挂载该路径）")
		}
		return fmt.Errorf("无法访问目录: %v", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("目标路径不是目录")
	}
	if _, err := os.ReadDir(dir); err != nil {
		return fmt.Errorf("目录缺少读取权限: %v", err)
	}
	return nil
}

func checkDirWritable(dir string) error {
	if err := checkDirReadable(dir); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".storyhub-rw-*")
	if err != nil {
		return fmt.Errorf("目录缺少写入权限（移动模式需要移走文件并清理空目录；如为只读目录可切换为复制模式）: %v", err)
	}
	tmpName := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(tmpName)
	return nil
}

// ValidateDownloadDirs validates, cleans, and safety-checks a list of download directories.
func ValidateDownloadDirs(dirs []string, existingDirs []string, bookDir, dataDir string, requireWritable bool) ([]string, error) {
	existingSet := make(map[string]bool, len(existingDirs))
	for _, d := range existingDirs {
		if n := normalizePathForCompare(d); n != "" {
			existingSet[n] = true
		}
	}

	cleaned := make([]string, 0, len(dirs))
	seenNorm := make([]string, 0, len(dirs))

	for _, raw := range dirs {
		p := strings.TrimSpace(raw)
		if p == "" {
			return nil, fmt.Errorf("下载目录路径不能为空")
		}
		if !filepath.IsAbs(p) {
			return nil, fmt.Errorf("下载目录必须为绝对路径: %s", p)
		}
		c := filepath.Clean(p)
		if ok, reason := checkDirSelectPolicy(c, bookDir, dataDir); !ok {
			return nil, fmt.Errorf("无效下载目录 %s: %s", c, reason)
		}

		norm := normalizePathForCompare(c)
		for i, prevNorm := range seenNorm {
			if prevNorm == norm {
				return nil, fmt.Errorf("下载目录重复: %s", c)
			}
			if pathsOverlap(prevNorm, norm) {
				return nil, fmt.Errorf("下载目录不能互相嵌套: %s 与 %s", cleaned[i], c)
			}
		}

		if !existingSet[norm] {
			var accessErr error
			if requireWritable {
				accessErr = checkDirWritable(c)
			} else {
				accessErr = checkDirReadable(c)
			}
			if accessErr != nil {
				return nil, fmt.Errorf("新增下载目录 %s 校验失败: %w", c, accessErr)
			}
		}

		seenNorm = append(seenNorm, norm)
		cleaned = append(cleaned, c)
	}

	return cleaned, nil
}

// CheckDownloadDirStatuses inspects accessibility, readability, and writability for each configured download directory.
func CheckDownloadDirStatuses(dirs []string, requireWritable bool) []DownloadDirStatus {
	out := make([]DownloadDirStatus, 0, len(dirs))
	for _, d := range dirs {
		st := DownloadDirStatus{Path: d}
		info, err := os.Stat(d)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				st.Error = "目录不存在（请检查宿主机路径或 Docker volumes 挂载）"
			} else {
				st.Error = err.Error()
			}
			out = append(out, st)
			continue
		}
		if !info.IsDir() {
			st.Error = "路径不是文件夹"
			out = append(out, st)
			continue
		}
		st.Exists = true
		if rErr := checkDirReadable(d); rErr != nil {
			st.Error = rErr.Error()
			out = append(out, st)
			continue
		}
		st.Readable = true
		if wErr := checkDirWritable(d); wErr == nil {
			st.Writable = true
		} else if requireWritable {
			st.Error = wErr.Error()
		}
		out = append(out, st)
	}
	return out
}

// BrowseDirectories lists subdirectories under targetPath along with selection safety checks.
func BrowseDirectories(targetPath, bookDir, dataDir string, activeDownloadDirs []string, requireWritable bool) (*BrowseDirsResult, error) {
	resolved := strings.TrimSpace(targetPath)
	if resolved == "" {
		resolved = pickInitialBrowseDir(activeDownloadDirs, bookDir)
	}
	if !filepath.IsAbs(resolved) {
		return nil, fmt.Errorf("浏览路径必须为绝对路径")
	}
	resolved = filepath.Clean(resolved)

	info, err := os.Stat(resolved)
	if err != nil {
		return nil, fmt.Errorf("无法访问目录 %s: %v", resolved, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s 不是一个目录", resolved)
	}

	dirEntries, err := os.ReadDir(resolved)
	if err != nil {
		return nil, fmt.Errorf("无法读取目录 %s: %v", resolved, err)
	}

	parent := filepath.Dir(resolved)
	if parent == resolved {
		parent = ""
	}

	canSelect, reason := checkDirSelectPolicy(resolved, bookDir, dataDir)
	readable := false
	writable := false
	if canSelect {
		if rErr := checkDirReadable(resolved); rErr != nil {
			canSelect = false
			reason = rErr.Error()
		} else {
			readable = true
			if wErr := checkDirWritable(resolved); wErr == nil {
				writable = true
			} else if requireWritable {
				canSelect = false
				reason = wErr.Error()
			}
		}
	}

	entries := make([]DirEntryInfo, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if name == "" || strings.HasPrefix(name, ".") {
			continue
		}
		fullPath := filepath.Join(resolved, name)
		isDir := de.IsDir()
		if !isDir && (de.Type()&os.ModeSymlink != 0) {
			if st, sErr := os.Stat(fullPath); sErr == nil && st.IsDir() {
				isDir = true
			}
		}
		if !isDir {
			continue
		}
		entryCanSelect, entryReason := checkDirSelectPolicy(fullPath, bookDir, dataDir)
		entries = append(entries, DirEntryInfo{
			Name:                name,
			Path:                fullPath,
			CanSelect:           entryCanSelect,
			SelectBlockedReason: entryReason,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	return &BrowseDirsResult{
		Current: CurrentDirInfo{
			Path:                resolved,
			Parent:              parent,
			CanSelect:           canSelect,
			SelectBlockedReason: reason,
			Readable:            readable,
			Writable:            writable,
		},
		QuickPaths: buildQuickPaths(activeDownloadDirs, bookDir),
		Entries:    entries,
	}, nil
}

func pickInitialBrowseDir(activeDownloadDirs []string, bookDir string) string {
	for _, d := range activeDownloadDirs {
		if d == "" {
			continue
		}
		parent := filepath.Dir(filepath.Clean(d))
		if info, err := os.Stat(parent); err == nil && info.IsDir() {
			return parent
		}
		if info, err := os.Stat(d); err == nil && info.IsDir() {
			return filepath.Clean(d)
		}
	}
	if bookDir != "" {
		parent := filepath.Dir(filepath.Clean(bookDir))
		if info, err := os.Stat(parent); err == nil && info.IsDir() {
			return parent
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if info, err := os.Stat(home); err == nil && info.IsDir() {
			return home
		}
	}
	return string(filepath.Separator)
}

func buildQuickPaths(activeDownloadDirs []string, bookDir string) []QuickPath {
	candidates := []QuickPath{
		{Label: "根目录", Path: string(filepath.Separator)},
	}
	if bookDir != "" {
		candidates = append(candidates, QuickPath{
			Label: "书库上级目录",
			Path:  filepath.Dir(filepath.Clean(bookDir)),
		})
	}
	for _, d := range activeDownloadDirs {
		if d != "" {
			candidates = append(candidates, QuickPath{
				Label: filepath.Base(filepath.Clean(d)) + " 上级",
				Path:  filepath.Dir(filepath.Clean(d)),
			})
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, QuickPath{Label: "用户目录", Path: home})
	}

	var out []QuickPath
	seen := make(map[string]bool)
	for _, c := range candidates {
		cleaned := filepath.Clean(c.Path)
		if cleaned == "" || seen[cleaned] {
			continue
		}
		info, err := os.Stat(cleaned)
		if err != nil || !info.IsDir() {
			continue
		}
		seen[cleaned] = true
		out = append(out, QuickPath{Label: c.Label, Path: cleaned})
	}
	return out
}
