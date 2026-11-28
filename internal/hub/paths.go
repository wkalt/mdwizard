package hub

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrPath is returned for any path the hub refuses to touch.
var ErrPath = errors.New("path not allowed")

// IsMarkdown reports whether a file name is one the hub serves.
func IsMarkdown(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".md" || ext == ".markdown"
}

// SkipDir reports directories that are never scanned or watched.
func SkipDir(name string) bool {
	return strings.HasPrefix(name, ".") || name == "node_modules"
}

/*
resolve turns a path relative to the root into an absolute one, or refuses.

It refuses anything that is not a plain file strictly inside the root: an
absolute path, one with "..", one inside a skipped directory, and one that
passes through a symlink at any level. Symlinks are not followed at all; a
link that points back inside the root would be safe, but telling the two
apart is not worth a rule that is easy to get wrong.
*/
func (h *Hub) resolve(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || strings.ContainsRune(rel, 0) {
		return "", fmt.Errorf("%w: %q", ErrPath, rel)
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean != filepath.FromSlash(rel) || clean == "." || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("%w: %q", ErrPath, rel)
	}
	abs := h.cfg.Root
	for _, part := range strings.Split(clean, string(filepath.Separator)) {
		abs = filepath.Join(abs, part)
		info, err := os.Lstat(abs)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%w: %q", ErrPath, rel)
		}
	}
	return abs, nil
}

// resolveDoc is resolve for a markdown document.
func (h *Hub) resolveDoc(rel string) (string, error) {
	if !IsMarkdown(rel) {
		return "", fmt.Errorf("%w: %q is not markdown", ErrPath, rel)
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if SkipDir(part) {
			return "", fmt.Errorf("%w: %q", ErrPath, rel)
		}
	}
	return h.resolve(rel)
}

// AssetPath maps a path under the root to a file that may be read.
func (h *Hub) AssetPath(rel string) (string, error) {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if SkipDir(part) {
			return "", fmt.Errorf("%w: %q", ErrPath, rel)
		}
	}
	return h.resolve(rel)
}

/*
writeAtomic replaces a file by writing a sibling and renaming it over, so a
reader sees the old content or the new and never part of one. The temporary
name is not a markdown name, so the watcher ignores it.
*/
func writeAtomic(path, content string) error {
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".mdwizard-tmp")
	if err := os.WriteFile(tmp, []byte(content), mode); err != nil {
		return fmt.Errorf("failed to write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("failed to replace %s: %w", path, err)
	}
	return nil
}
