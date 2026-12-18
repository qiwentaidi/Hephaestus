package safefile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// OpenDirectory walks from a trusted base. Each opened directory must match
// its non-link directory entry. Root.OpenRoot alone follows sibling symlinks.
func OpenDirectory(base, rel string, create bool) (*os.Root, error) {
	if !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("invalid workspace directory")
	}
	dir, err := OpenWorkspace(base, create)
	if err != nil {
		return nil, err
	}
	return descend(dir, rel, create)
}

func descend(dir *os.Root, rel string, create bool) (*os.Root, error) {
	for _, part := range strings.Split(filepath.Clean(rel), string(filepath.Separator)) {
		if part == "." {
			continue
		}
		if create {
			if err := dir.Mkdir(part, 0700); err != nil && !os.IsExist(err) {
				dir.Close()
				return nil, err
			}
		}
		child, err := dir.OpenRoot(part)
		if err != nil {
			dir.Close()
			return nil, err
		}
		entry, statErr := dir.Lstat(part)
		opened, openErr := child.Stat(".")
		dir.Close()
		if statErr != nil || openErr != nil || !entry.IsDir() || entry.Mode()&os.ModeSymlink != 0 || !os.SameFile(entry, opened) {
			child.Close()
			return nil, fmt.Errorf("unsafe workspace directory %q", part)
		}
		dir = child
	}
	return dir, nil
}

// OpenWorkspace anchors shared directories at the configured data mount.
// Local application directories use the caller's trusted base.
func OpenWorkspace(path string, create bool) (*os.Root, error) {
	if path == "" {
		return nil, fmt.Errorf("empty workspace path")
	}
	if base := strings.TrimSpace(os.Getenv("HEPHAESTUS_DATA_DIR")); base != "" {
		absBase, err := filepath.Abs(base)
		if err != nil {
			return nil, err
		}
		absPath, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		if rel, err := relWithin(absBase, absPath); err == nil {
			dir, err := os.OpenRoot(absBase)
			if err != nil {
				return nil, err
			}
			return descend(dir, rel, create)
		}
	}
	if create {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, err
		}
	}
	return os.OpenRoot(path)
}
