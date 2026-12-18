package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type runRecordData struct {
	Token    string `json:"token"`
	Instance string `json:"instance"`
	Scope    string `json:"scope"`
	TempDir  string `json:"temp_dir"`
	PGID     int    `json:"pgid,omitempty"`
}

type storedRunRecord struct {
	path string
	runRecordData
}

// executorInstanceToken identifies one executor deployment (workspace root and
// state directory). It is stable across executor restarts, so recovery can
// recognize its own leftovers without touching another executor's processes.
func executorInstanceToken(root, stateDir string) string {
	absRoot, _ := filepath.Abs(root)
	absState, _ := filepath.Abs(stateDir)
	sum := sha256.Sum256([]byte(absRoot + "\x00" + absState))
	return hex.EncodeToString(sum[:8])
}

func runRecordPath(stateDir, token string) string {
	return filepath.Join(stateDir, "runs", token+".json")
}

func validRunToken(token string) bool {
	if len(token) != 32 {
		return false
	}
	return strings.Trim(token, "0123456789abcdef") == ""
}

func writeRunRecord(path string, record runRecordData) error {
	if !validRunToken(record.Token) {
		return fmt.Errorf("invalid run token")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, record.Token+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr == nil && closeErr == nil {
		writeErr = os.Rename(name, path)
	}
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(name)
		return errors.Join(writeErr, closeErr)
	}
	return nil
}

func removeRunRecord(path string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func loadRunRecords(stateDir string) ([]storedRunRecord, error) {
	runsDir := filepath.Join(stateDir, "runs")
	entries, err := os.ReadDir(runsDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var records []storedRunRecord
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		if strings.HasSuffix(name, ".tmp") {
			// An interrupted atomic journal write leaves only this staging file.
			_ = os.Remove(filepath.Join(runsDir, name))
			continue
		}
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		path := filepath.Join(runsDir, name)
		data, err := os.ReadFile(path)
		if err != nil || len(data) > 64<<10 {
			log.Printf("executor: removing unreadable run journal entry %s", name)
			_ = os.Remove(path)
			continue
		}
		var record runRecordData
		if err := json.Unmarshal(data, &record); err != nil || record.Token+".json" != name || !validRunToken(record.Token) {
			log.Printf("executor: removing malformed run journal entry %s", name)
			_ = os.Remove(path)
			continue
		}
		records = append(records, storedRunRecord{path: path, runRecordData: record})
	}
	return records, nil
}

// removeRunTemp deletes only the executor-owned .tmp/run-* directory recorded
// for a run. It never follows a .tmp symlink and never touches task evidence.
func removeRunTemp(scope, tempDir string) error {
	if !filepath.IsAbs(scope) || !filepath.IsAbs(tempDir) {
		return fmt.Errorf("run journal contains a relative path")
	}
	rel, err := filepath.Rel(filepath.Clean(scope), filepath.Clean(tempDir))
	if err != nil || !filepath.IsLocal(rel) {
		return fmt.Errorf("run temp directory is outside the task scope")
	}
	parts := strings.Split(filepath.Clean(rel), string(filepath.Separator))
	if len(parts) != 2 || parts[0] != ".tmp" || !strings.HasPrefix(parts[1], "run-") {
		return fmt.Errorf("run temp directory is not a private temporary directory")
	}
	scopeRoot, err := os.OpenRoot(scope)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer scopeRoot.Close()
	info, err := scopeRoot.Lstat(".tmp")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("task temporary directory is not a real directory")
	}
	tmpRoot, err := scopeRoot.OpenRoot(".tmp")
	if err != nil {
		return err
	}
	defer tmpRoot.Close()
	return tmpRoot.RemoveAll(parts[1])
}

func recoverStaleRuns(root, stateDir, instance string, sampler processSampler) error {
	records, err := loadRunRecords(stateDir)
	if err != nil {
		return err
	}
	if sampler == nil {
		sampler = newProcessSampler()
	}
	processes, err := sampler.Scan()
	if err != nil {
		return fmt.Errorf("scan executor processes: %w", err)
	}
	recordedGroups := map[int]bool{}
	for _, record := range records {
		if record.PGID > 1 {
			recordedGroups[record.PGID] = true
		}
	}
	selfPID := os.Getpid()
	selfPGID := 0
	for _, process := range processes {
		if process.PID == selfPID {
			selfPGID = process.PGID
			break
		}
	}
	stale := staleProcesses(processes, instance, recordedGroups, selfPID, selfPGID)
	groups := map[int]bool{}
	pids := []int{}
	for _, process := range stale {
		if process.PGID > 1 && process.PGID != selfPGID {
			groups[process.PGID] = true
		}
		pids = append(pids, process.PID)
	}
	for pgid := range groups {
		_ = sampler.KillGroup(pgid)
	}
	for _, pid := range pids {
		_ = sampler.Signal(pid, processKill)
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(pids) > 0 {
		remaining, scanErr := sampler.Scan()
		if scanErr != nil {
			return fmt.Errorf("scan executor processes: %w", scanErr)
		}
		stale = staleProcesses(remaining, instance, recordedGroups, selfPID, selfPGID)
		if len(stale) == 0 {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("executor leftover processes did not exit")
		}
		// A dying process may have forked between the scan and the kill.
		for _, process := range stale {
			if process.PGID > 1 && process.PGID != selfPGID {
				_ = sampler.KillGroup(process.PGID)
			}
			_ = sampler.Signal(process.PID, processKill)
		}
		time.Sleep(100 * time.Millisecond)
	}

	var problems []error
	for _, record := range records {
		if !pathWithin(root, record.Scope) {
			problems = append(problems, fmt.Errorf("run journal scope is outside the executor root"))
			continue
		}
		if err := removeRunTemp(record.Scope, record.TempDir); err != nil {
			problems = append(problems, err)
			continue
		}
		if err := removeRunRecord(record.path); err != nil {
			problems = append(problems, err)
		}
	}
	if err := sweepStaleTaskTemps(root); err != nil {
		problems = append(problems, err)
	}
	return errors.Join(problems...)
}

func staleProcesses(processes []processSnapshot, instance string, recordedGroups map[int]bool, selfPID, selfPGID int) []processSnapshot {
	var out []processSnapshot
	for _, process := range processes {
		if process.PID <= 1 || process.State == 'Z' || process.PID == selfPID {
			continue
		}
		if selfPGID > 0 && process.PGID == selfPGID {
			continue
		}
		if process.InstanceToken != instance && !recordedGroups[process.PGID] {
			continue
		}
		out = append(out, process)
	}
	return out
}

// sweepStaleTaskTemps removes private run directories left by a forced
// executor exit even when /run (and the run journal) was recreated. It only
// visits the task/session workspace layout and only .tmp/run-* entries.
func sweepStaleTaskTemps(root string) error {
	rootDir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer rootDir.Close()
	var problems []error
	for _, group := range []string{"ai-pentest/tasks", "ai-pentest/sessions"} {
		if err := sweepTaskGroup(rootDir, group); err != nil {
			problems = append(problems, err)
		}
	}
	// A per-task worker container mounts its task/session scope as the executor
	// root, so sweep that root's private .tmp directory as well.
	if err := sweepTaskTemps(rootDir); err != nil {
		problems = append(problems, err)
	}
	return errors.Join(problems...)
}

func sweepTaskGroup(root *os.Root, rel string) error {
	group, err := openRealDirectory(root, rel)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer group.Close()
	entries, err := fs.ReadDir(group.FS(), ".")
	if err != nil {
		return err
	}
	var problems []error
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		taskRoot, err := group.OpenRoot(entry.Name())
		if err != nil {
			problems = append(problems, err)
			continue
		}
		if err := sweepTaskTemps(taskRoot); err != nil {
			problems = append(problems, err)
		}
		_ = taskRoot.Close()
	}
	return errors.Join(problems...)
}

func sweepTaskTemps(taskRoot *os.Root) error {
	info, err := taskRoot.Lstat(".tmp")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	tmpRoot, err := taskRoot.OpenRoot(".tmp")
	if err != nil {
		return err
	}
	defer tmpRoot.Close()
	entries, err := fs.ReadDir(tmpRoot.FS(), ".")
	if err != nil {
		return err
	}
	var problems []error
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "run-") {
			continue
		}
		if err := tmpRoot.RemoveAll(entry.Name()); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

// openRealDirectory opens a relative directory without following any symlink
// component. The returned root must be closed by the caller.
func openRealDirectory(root *os.Root, rel string) (*os.Root, error) {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	current := root
	owned := []*os.Root{}
	closeOwned := func() {
		for _, dir := range owned {
			_ = dir.Close()
		}
	}
	for _, part := range parts {
		info, err := current.Lstat(part)
		if err != nil {
			closeOwned()
			return nil, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			closeOwned()
			return nil, fmt.Errorf("workspace path component %q is not a real directory", part)
		}
		next, err := current.OpenRoot(part)
		if err != nil {
			closeOwned()
			return nil, err
		}
		if current != root {
			owned = append(owned, current)
		}
		current = next
	}
	closeOwned()
	return current, nil
}
