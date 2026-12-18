//go:build linux

package main

import "testing"

func TestParseProcStatFields(t *testing.T) {
	// comm contains spaces and parentheses, as a real process name may.
	line := "123 (odd (name)) S 456 789 789 0 -1 4194304 1 2 3 4 " +
		"50 25 10 5 20 0 7 0 999 4096 256 0 0 0\n"
	snapshot, err := parseProcStat(123, []byte(line))
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.PID != 123 || snapshot.PGID != 789 || snapshot.State != 'S' {
		t.Fatalf("unexpected identity fields: %+v", snapshot)
	}
	if snapshot.CPUSeconds != 0.9 {
		t.Fatalf("CPU seconds = %v, want 0.9 (utime+stime+cutime+cstime)", snapshot.CPUSeconds)
	}
	if snapshot.Threads != 7 {
		t.Fatalf("threads = %d, want 7", snapshot.Threads)
	}
	if snapshot.RSSBytes <= 0 {
		t.Fatalf("RSS bytes = %d", snapshot.RSSBytes)
	}

	if _, err := parseProcStat(123, []byte("123 (broken")); err == nil {
		t.Fatal("accepted malformed stat")
	}
	if _, err := parseProcStat(123, []byte("123 (x) S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20")); err == nil {
		t.Fatal("accepted short stat")
	}
}

func TestExecutorMarkers(t *testing.T) {
	data := []byte("PATH=/bin\x00HEPHAESTUS_EXECUTOR_INSTANCE=inst\x00HEPHAESTUS_EXECUTOR_TASK=task\x00HEPHAESTUS_EXECUTOR_RUN=run\x00")
	instance, task, run := parseExecutorMarkers(data)
	if instance != "inst" || task != "task" || run != "run" {
		t.Fatalf("unexpected markers: %q %q %q", instance, task, run)
	}
}
