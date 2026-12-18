// Package socketauth handles process-lifetime credentials on the private
// executor socket volume. No credential files belong in the task workspace.
package socketauth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"

	"hephaestus-backend/pkg/safefile"
)

const Mode = "socket-session"
const tokenSize = 32

var errSession = errors.New("executor socket credential unavailable or invalid")

// Publish runs once before serving requests. The socket directory is dedicated
// to one executor. A previous token is never reused, including after a crash.
func Publish(socket string) (string, error) {
	if !filepath.IsAbs(socket) {
		return "", errSession
	}
	dir, err := os.OpenRoot(filepath.Dir(socket))
	if err != nil {
		return "", errSession
	}
	defer dir.Close()
	name := filepath.Base(socket) + ".session"
	pending := name + ".pending"
	if info, err := dir.Lstat(pending); err == nil {
		if !info.Mode().IsRegular() || dir.Remove(pending) != nil {
			return "", errSession
		}
	} else if !os.IsNotExist(err) {
		return "", errSession
	}
	var key [tokenSize]byte
	rand.Read(key[:])
	token := hex.EncodeToString(key[:])
	f, err := dir.OpenFile(pending, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", errSession
	}
	_, writeErr := f.WriteString(token)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil || dir.Rename(pending, name) != nil {
		_ = dir.Remove(pending)
		return "", errSession
	}
	return token, nil
}

// Read checks the descriptor and reads a fixed number of bytes, even if a
// compromised service supplies a pipe, a link or an oversized file.
func Read(socket string) (string, error) {
	if !filepath.IsAbs(socket) {
		return "", errSession
	}
	dir, name := filepath.Dir(socket), filepath.Base(socket)+".session"
	f, err := safefile.Open(dir, name)
	if err != nil {
		return "", errSession
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Mode().Perm() != 0600 || info.Size() != tokenSize*2 {
		return "", errSession
	}
	entry, err := os.Lstat(socket + ".session")
	if err != nil || !entry.Mode().IsRegular() || !os.SameFile(info, entry) {
		return "", errSession
	}
	var buf [tokenSize * 2]byte
	if _, err := io.ReadFull(f, buf[:]); err != nil {
		return "", errSession
	}
	var decoded [tokenSize]byte
	if _, err := hex.Decode(decoded[:], buf[:]); err != nil {
		return "", errSession
	}
	return string(buf[:]), nil
}
