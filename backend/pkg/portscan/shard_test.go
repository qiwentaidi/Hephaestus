package portscan

import "testing"

func TestPortScanShardTargetsScalesWithSYNConfiguration(t *testing.T) {
	base := map[string]interface{}{
		"portRange":         "1-320",
		"portDiscoveryMode": "syn",
		"synRate":           3000,
		"timeout":           10,
		"threads":           600,
	}
	// 3000 probes/s * 10s response window * 2 windows / 320 ports.
	if got := PortScanShardTargets(base, 100000); got != 188 {
		t.Fatalf("shard targets at rate 3000 = %d, want 188", got)
	}

	lowerRate := map[string]interface{}{
		"portRange":         "1-320",
		"portDiscoveryMode": "syn",
		"synRate":           1000,
		"timeout":           10,
	}
	if got := PortScanShardTargets(lowerRate, 100000); got != 63 {
		t.Fatalf("shard targets at rate 1000 = %d, want 63", got)
	}

	// A configured rate has no effect when the target set is smaller than the
	// computed shard.
	if got := PortScanShardTargets(base, 5); got != 5 {
		t.Fatalf("shard targets were not clamped to target count: %d", got)
	}
}

func TestPortScanShardTargetsUsesSYNPortChunk(t *testing.T) {
	config := map[string]interface{}{
		"portRange":         "1-65535",
		"portDiscoveryMode": "syn",
		"synRate":           3000,
		"timeout":           10,
		"threads":           600,
	}
	// The SYN executor chunks a full port range at 4096 ports per host. A
	// shard's send window is therefore 4096 probes per target, not 65535.
	if got := PortScanShardTargets(config, 1000); got != 15 {
		t.Fatalf("full-port SYN shard targets = %d, want 15", got)
	}
}

func TestPortScanShardTargetsConnectModeUsesThreadsAsRate(t *testing.T) {
	config := map[string]interface{}{
		"portRange": "1-320",
		"timeout":   8,
		"threads":   600,
	}
	// Connect discovery has no separate rate; gonmap uses the concurrency.
	if got := PortScanShardTargets(config, 100000); got != 30 {
		t.Fatalf("connect shard targets = %d, want 30", got)
	}
}

func TestPortScanShardTargetsHandlesEmptyAndInvalidTargets(t *testing.T) {
	if got := PortScanShardTargets(map[string]interface{}{}, 0); got != 0 {
		t.Fatalf("empty target count = %d, want 0", got)
	}
	if got := PortScanShardTargets(map[string]interface{}{}, 1); got != 1 {
		t.Fatalf("default full-port single target = %d, want 1", got)
	}
	if got := PortScanShardTargets(map[string]interface{}{"portRange": "not-a-port"}, 100); got != 1 {
		t.Fatalf("invalid port range shard = %d, want 1", got)
	}
}
