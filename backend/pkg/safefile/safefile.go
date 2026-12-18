// Package safefile opens a file under a trusted directory without following a
// symlink out of it.
//
// The executor and the backend share the task workspace. A target payload that
// executes in the executor can therefore create a symlink in a workspace
// directory, so a lexical "is this path inside the directory" check is not
// enough: the file it points at may be the control plane's config. os.Root
// resolves every component and refuses to leave the root.
package safefile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Open opens name inside root. Symlinks are followed only while they stay
// inside root; an absolute name, a traversal or a symlink that leaves the root
// is refused.
func Open(root, name string) (*os.File, error) {
	return openRegular(root, name, os.O_RDONLY, 0)
}

// Inspect the opened descriptor before truncation. A path check alone races
// with replacements by another writer in the shared workspace.
func openRegular(root, name string, flags int, perm os.FileMode) (*os.File, error) {
	dir, err := OpenWorkspace(root, false)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return openAt(dir, name, flags, perm)
}

func openAt(dir *os.Root, name string, flags int, perm os.FileMode) (*os.File, error) {
	file, err := dir.OpenFile(name, flags|workspaceFlags, perm)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && (!info.Mode().IsRegular() || !singleLink(file, info)) {
		err = fmt.Errorf("workspace entry must be a regular file with one link: %q", name)
	}
	if err == nil && flags&os.O_WRONLY != 0 {
		err = file.Truncate(0)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

// OpenWithin opens an absolute path that must already be inside root. Callers
// use it when the path was recorded by the application rather than supplied by
// a request: the record can still be replaced with a symlink when the workspace
// is writable by the executor.
func OpenWithin(root, path string) (*os.File, error) {
	rel, err := relWithin(root, path)
	if err != nil {
		return nil, err
	}
	return Open(root, rel)
}

func relWithin(root, path string) (string, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path escapes the allowed directory")
	}
	return rel, nil
}

// ReadFile reads name inside root. A symlink that leaves the root is refused.
func ReadFile(root, name string) ([]byte, error) {
	file, err := Open(root, name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

// WriteFile writes path inside root. Both a traversal and a symlink that leaves
// the root are refused, so a workspace entry planted by the executor cannot
// redirect the write to the platform config.
func WriteFile(root, path string, data []byte, perm os.FileMode) error {
	file, err := Create(root, path, perm)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	return errors.Join(writeErr, file.Close())
}

// Create creates or truncates path inside root. Create paths that may be
// influenced by the shared workspace must go through this function.
func Create(root, path string, perm os.FileMode) (*os.File, error) {
	rel, err := relWithin(root, path)
	if err != nil {
		return nil, err
	}
	return openRegular(root, rel, os.O_WRONLY|os.O_CREATE, perm)
}

// OpenAt returns a checked regular file under a pinned directory.
func OpenAt(dir *os.Root, name string) (*os.File, error) {
	return openAt(dir, name, os.O_RDONLY, 0)
}

// ReadAt reads a regular file under a pinned directory.
func ReadAt(dir *os.Root, name string) ([]byte, error) {
	f, err := OpenAt(dir, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}
