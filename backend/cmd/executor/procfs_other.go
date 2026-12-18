//go:build !linux

package main

// The executor's quota and recovery paths need /proc. Non-Linux builds keep the
// plumbing compiling for unit tests; production executors require Linux.
type unsupportedProcessSampler struct{}

func newProcessSampler() processSampler { return unsupportedProcessSampler{} }

func (unsupportedProcessSampler) Scan() ([]processSnapshot, error) { return nil, nil }
func (unsupportedProcessSampler) Signal(int, processSignal) error  { return nil }
func (unsupportedProcessSampler) KillGroup(int) error              { return nil }
