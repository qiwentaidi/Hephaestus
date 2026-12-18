//go:build !unix

package main

import "os/exec"

// configureProcessGroup is a no-op where process groups are not available; the
// executor is documented and built for Linux containers.
func configureProcessGroup(cmd *exec.Cmd) {}
