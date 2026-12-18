//go:build !linux

package main

import (
	"fmt"
	"os"
)

func sandboxAvailable() error {
	return fmt.Errorf("the per-task Landlock sandbox requires Linux")
}

func runSandboxExec(args []string) {
	fmt.Fprintln(os.Stderr, "executor sandbox: the per-task Landlock sandbox requires Linux")
	os.Exit(126)
}

func hardenProcess() {}
