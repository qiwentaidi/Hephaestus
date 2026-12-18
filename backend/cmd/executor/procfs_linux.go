//go:build linux

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// linuxProcessSampler reads the executor container's process table. The
// container PID namespace is shared by all commands, so /proc is the only
// per-task accounting source available without cgroups or SYS_ADMIN.
type linuxProcessSampler struct{}

func newProcessSampler() processSampler { return linuxProcessSampler{} }

func (linuxProcessSampler) Scan() ([]processSnapshot, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	out := make([]processSnapshot, 0, len(entries))
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 1 || !entry.IsDir() {
			continue
		}
		snapshot, err := readProcStat(pid)
		if err != nil {
			continue
		}
		snapshot.InstanceToken, snapshot.TaskToken, snapshot.RunToken = readExecutorMarkers(pid)
		out = append(out, snapshot)
	}
	return out, nil
}

func readProcStat(pid int) (processSnapshot, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return processSnapshot{}, err
	}
	return parseProcStat(pid, data)
}

func parseProcStat(pid int, data []byte) (processSnapshot, error) {
	text := string(data)
	end := strings.LastIndexByte(text, ')')
	if end < 0 || end+2 >= len(text) {
		return processSnapshot{}, fmt.Errorf("invalid process stat")
	}
	fields := strings.Fields(text[end+2:])
	// Fields after comm: state(0) ppid(1) pgrp(2) ... utime(11) stime(12)
	// cutime(13) cstime(14) ... num_threads(17) starttime(19) vsize(20) rss(21).
	if len(fields) < 22 || len(fields[0]) == 0 {
		return processSnapshot{}, fmt.Errorf("short process stat")
	}
	pgrp, err := strconv.Atoi(fields[2])
	if err != nil {
		return processSnapshot{}, err
	}
	var cpuTicks uint64
	for _, index := range []int{11, 12, 13, 14} {
		value, err := strconv.ParseUint(fields[index], 10, 64)
		if err != nil {
			return processSnapshot{}, err
		}
		cpuTicks += value
	}
	threads, err := strconv.Atoi(fields[17])
	if err != nil {
		return processSnapshot{}, err
	}
	rssPages, err := strconv.ParseInt(fields[21], 10, 64)
	if err != nil {
		return processSnapshot{}, err
	}
	if rssPages < 0 {
		rssPages = 0
	}
	return processSnapshot{
		PID:        pid,
		PGID:       pgrp,
		State:      fields[0][0],
		RSSBytes:   rssPages * int64(os.Getpagesize()),
		CPUSeconds: float64(cpuTicks) / 100,
		Threads:    threads,
	}, nil
}

func readExecutorMarkers(pid int) (instance, task, run string) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		return "", "", ""
	}
	return parseExecutorMarkers(data)
}

func parseExecutorMarkers(data []byte) (instance, task, run string) {
	for _, entry := range bytes.Split(data, []byte{0}) {
		key, value, ok := bytes.Cut(entry, []byte{'='})
		if !ok {
			continue
		}
		switch string(key) {
		case "HEPHAESTUS_EXECUTOR_INSTANCE":
			instance = string(value)
		case "HEPHAESTUS_EXECUTOR_TASK":
			task = string(value)
		case "HEPHAESTUS_EXECUTOR_RUN":
			run = string(value)
		}
	}
	return instance, task, run
}

func (linuxProcessSampler) Signal(pid int, signal processSignal) error {
	var value unix.Signal
	switch signal {
	case processStop:
		value = unix.SIGSTOP
	case processContinue:
		value = unix.SIGCONT
	case processKill:
		value = unix.SIGKILL
	default:
		return fmt.Errorf("unsupported process signal")
	}
	err := unix.Kill(pid, value)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	return err
}

func (linuxProcessSampler) KillGroup(pgid int) error {
	if pgid <= 1 {
		return nil
	}
	err := unix.Kill(-pgid, unix.SIGKILL)
	if errors.Is(err, unix.ESRCH) {
		return nil
	}
	return err
}
