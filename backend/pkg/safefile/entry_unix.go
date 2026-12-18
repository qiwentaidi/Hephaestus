//go:build unix

package safefile

import (
	"os"
	"syscall"
)

// A FIFO must not stall the backend before it can inspect the descriptor.
const workspaceFlags = syscall.O_NONBLOCK | syscall.O_NOCTTY

func singleLink(_ *os.File, info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1
}
