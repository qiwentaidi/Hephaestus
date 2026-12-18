//go:build linux

package main

import (
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The executor server is trusted and sees the whole workspace volume. Each
// command is a separate process with a Landlock domain that can only reach its
// own task/session root plus the system directories it needs. Landlock is
// inherited across exec and cannot be relaxed by the command.
//
// This is deliberately filesystem-only: it keeps NET_RAW for pentest tools and
// does not require SYS_ADMIN, so the container remains unprivileged. Host,
// platform and other task-worker networks are handled by the Docker network
// and host policy; commands in the shared executor still share loopback/PID
// (see docs/execution-plane.md).

type sandboxSpec struct {
	scope   string
	workdir string
	argv    []string
}

func parseSandboxArgs(args []string) (sandboxSpec, error) {
	var spec sandboxSpec
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--scope":
			i++
			if i >= len(args) {
				return sandboxSpec{}, fmt.Errorf("missing scope")
			}
			spec.scope = args[i]
		case "--workdir":
			i++
			if i >= len(args) {
				return sandboxSpec{}, fmt.Errorf("missing workdir")
			}
			spec.workdir = args[i]
		case "--":
			spec.argv = args[i+1:]
			if spec.scope == "" || len(spec.argv) == 0 {
				return sandboxSpec{}, fmt.Errorf("scope and command are required")
			}
			return spec, nil
		default:
			return sandboxSpec{}, fmt.Errorf("unexpected sandbox argument %q", args[i])
		}
	}
	return sandboxSpec{}, fmt.Errorf("missing command separator")
}

// runSandboxExec is the hidden "sandbox-exec" mode. It confines itself with
// Landlock and then replaces itself with the requested command. A target can
// invoke this mode too, but Landlock restrictions are cumulative: it can only
// add restrictions, never widen the caller's domain.
func runSandboxExec(args []string) {
	spec, err := parseSandboxArgs(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "executor sandbox:", err)
		os.Exit(126)
	}
	runtime.LockOSThread()
	if err := applyLandlock(spec.scope); err != nil {
		fmt.Fprintln(os.Stderr, "executor sandbox:", err)
		os.Exit(126)
	}
	if spec.workdir != "" {
		if err := os.Chdir(spec.workdir); err != nil {
			fmt.Fprintln(os.Stderr, "executor sandbox:", err)
			os.Exit(126)
		}
	}
	if err := unix.Exec(spec.argv[0], spec.argv, os.Environ()); err != nil {
		fmt.Fprintln(os.Stderr, "executor sandbox:", err)
		os.Exit(126)
	}
}

func landlockABI() (int, error) {
	version, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		if errno == unix.ENOSYS || errno == unix.EOPNOTSUPP {
			return 0, fmt.Errorf("Landlock is not supported by this kernel")
		}
		return 0, fmt.Errorf("Landlock ABI query: %w", errno)
	}
	if version < 1 {
		return 0, fmt.Errorf("Landlock ABI unavailable")
	}
	return int(version), nil
}

func sandboxAvailable() error {
	_, err := landlockABI()
	return err
}

// hardenProcess keeps the executor server's own environment and file
// descriptors out of /proc for the sandboxed commands (which still share the
// container PID namespace).
func hardenProcess() {
	_ = unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
}

func landlockHandledFS(abi int) uint64 {
	access := uint64(
		unix.LANDLOCK_ACCESS_FS_EXECUTE |
			unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
			unix.LANDLOCK_ACCESS_FS_READ_FILE |
			unix.LANDLOCK_ACCESS_FS_READ_DIR |
			unix.LANDLOCK_ACCESS_FS_REMOVE_DIR |
			unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
			unix.LANDLOCK_ACCESS_FS_MAKE_CHAR |
			unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
			unix.LANDLOCK_ACCESS_FS_MAKE_REG |
			unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
			unix.LANDLOCK_ACCESS_FS_MAKE_FIFO |
			unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
			unix.LANDLOCK_ACCESS_FS_MAKE_SYM,
	)
	if abi >= 2 {
		access |= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if abi >= 3 {
		access |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	if abi >= 5 {
		access |= unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	}
	return access
}

type sandboxRule struct {
	path   string
	access uint64
}

func landlockRules(scope string, handled uint64, abi int) []sandboxRule {
	readOnly := uint64(unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_READ_DIR)
	readExec := readOnly | unix.LANDLOCK_ACCESS_FS_EXECUTE
	device := uint64(unix.LANDLOCK_ACCESS_FS_READ_FILE | unix.LANDLOCK_ACCESS_FS_WRITE_FILE)
	if abi >= 5 {
		device |= unix.LANDLOCK_ACCESS_FS_IOCTL_DEV
	}

	rules := []sandboxRule{{path: scope, access: handled}}
	for _, path := range []string{"/usr", "/bin", "/sbin", "/lib", "/lib64", "/opt"} {
		rules = append(rules, sandboxRule{path: path, access: readExec})
	}
	for _, path := range []string{"/etc", "/proc", "/sys"} {
		rules = append(rules, sandboxRule{path: path, access: readOnly})
	}
	// Only the devices needed by ordinary tools are exposed. /dev/shm, /dev/fd
	// and /tmp stay out; per-run temp files live under the task scope.
	for _, path := range []string{"/dev/null", "/dev/zero", "/dev/full", "/dev/random", "/dev/urandom", "/dev/tty", "/dev/ptmx", "/dev/console"} {
		rules = append(rules, sandboxRule{path: path, access: device})
	}
	return rules
}

func applyLandlock(scope string) error {
	if err := requireLandlockFilesystem(scope); err != nil {
		return err
	}
	abi, err := landlockABI()
	if err != nil {
		return err
	}
	handled := landlockHandledFS(abi)
	if handled == 0 {
		return fmt.Errorf("Landlock filesystem access mask is empty")
	}

	type rulesetAttr struct {
		accessFS uint64
	}
	attr := rulesetAttr{accessFS: handled}
	fd, _, errno := unix.Syscall(
		unix.SYS_LANDLOCK_CREATE_RULESET,
		uintptr(unsafe.Pointer(&attr)),
		unsafe.Sizeof(attr),
		0,
	)
	if errno != 0 {
		return fmt.Errorf("create Landlock ruleset: %w", errno)
	}
	rulesetFD := int(fd)
	defer unix.Close(rulesetFD)

	for _, rule := range landlockRules(scope, handled, abi) {
		access := rule.access & handled
		if access == 0 {
			continue
		}
		parentFD, err := unix.Open(rule.path, unix.O_PATH|unix.O_CLOEXEC, 0)
		if err != nil {
			if err == unix.ENOENT {
				if rule.path == scope {
					return fmt.Errorf("open sandbox scope %q: %w", rule.path, err)
				}
				continue
			}
			return fmt.Errorf("open Landlock path %q: %w", rule.path, err)
		}
		pathAttr := unix.LandlockPathBeneathAttr{
			Allowed_access: access,
			Parent_fd:      int32(parentFD),
		}
		_, _, errno := unix.Syscall6(
			unix.SYS_LANDLOCK_ADD_RULE,
			uintptr(rulesetFD),
			uintptr(unix.LANDLOCK_RULE_PATH_BENEATH),
			uintptr(unsafe.Pointer(&pathAttr)),
			0, 0, 0,
		)
		unix.Close(parentFD)
		if errno != 0 {
			return fmt.Errorf("add Landlock rule %q: %w", rule.path, errno)
		}
	}

	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return fmt.Errorf("no_new_privs: %w", err)
	}
	_, _, errno = unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(rulesetFD), 0, 0)
	if errno != 0 {
		return fmt.Errorf("restrict self with Landlock: %w", errno)
	}
	return nil
}

// Landlock's inode-based rules are unreliable on FUSE/9p/virtiofs and
// OverlayFS (Docker Desktop's host bind mounts report "fakeowner"). Fail
// closed instead of letting a task lose access to its own files; the workspace
// must live on a native volume such as Docker's named volume or ext4.
func requireLandlockFilesystem(scope string) error {
	var st unix.Statfs_t
	if err := unix.Statfs(scope, &st); err != nil {
		return fmt.Errorf("statfs %q: %w", scope, err)
	}
	unsupported := unsupportedLandlockFS(uint64(st.Type))
	if unsupported != "" {
		return fmt.Errorf("Landlock path isolation is unreliable on %s; move the task workspace to a native volume", unsupported)
	}
	return nil
}

func unsupportedLandlockFS(magic uint64) string {
	switch magic {
	case 0x65735546:
		return "FUSE"
	case 0x01021997:
		return "9p"
	case 0x6a656a63:
		return "virtiofs/fakeowner"
	case 0x794c7630:
		return "OverlayFS"
	}
	return ""
}
