package portscan

import (
	"strings"

	gonmap "github.com/qiwentaidi/gonmap/lib"
	portutil "github.com/qiwentaidi/utils/port"
)

const (
	// A SYN shard sends probes at the configured rate and then waits the whole
	// timeout for late replies. A shard should carry at least a couple of
	// timeout windows worth of probe work, otherwise the fixed wait dominates
	// the round again (one target x 320 ports is only ~0.1s of sending at
	// 3000/s followed by a 10s wait).
	shardSendWindowFactor = 2

	// Defaults mirror the port scan executor.
	shardDefaultThreads        = 600
	shardDefaultTimeoutSeconds = 3
	// gonmap applies this rate when a SYN task has no explicit synRate.
	shardDefaultSYNRate = 1500

	// Bound the per-item probe budget so an extreme configured rate cannot put
	// an unbounded batch (and its pending-probe state) in one worker item.
	shardProbeCeiling = 500_000
)

// PortScanShardTargets returns how many targets one port scan worker item
// should carry.
//
// The worker queue used to create one item per target. A single-target SYN
// scan sends a few hundred probes in a fraction of a second and then waits
// the full timeout, so thousands of tiny items spend almost all their time in
// the fixed post-send wait. Grouping targets lets a shard keep the sender
// busy for a meaningful part of the timeout window.
//
// The budget is derived from the configured rate and timeout (and the port
// chunk that the SYN executor actually batches on), so a higher rate
// automatically gets a larger shard. Returns 0 when targetCount is 0.
func PortScanShardTargets(config map[string]interface{}, targetCount int) int {
	if targetCount <= 0 {
		return 0
	}
	ports := portScanPortDefinitionCount(config)
	if ports <= 0 {
		return 1
	}

	workers := intFromConfig(config["threads"], shardDefaultThreads)
	if workers <= 0 {
		workers = shardDefaultThreads
	}
	timeout := intFromConfig(config["timeout"], shardDefaultTimeoutSeconds)
	if timeout <= 0 {
		timeout = shardDefaultTimeoutSeconds
	}

	discovery := parseTCPDiscoveryConfig(config).normalized()
	rate := workers
	if discovery.Mode == gonmap.PortDiscoveryModeSYN {
		rate = discovery.Rate
		if rate <= 0 {
			rate = shardDefaultSYNRate
		}
		// SYN discovery scans one port chunk at a time and every chunk pays
		// its own post-send timeout wait, so only the chunk's ports share a
		// wait. Use the same chunk size the SYN executor uses.
		if chunk := batchPortChunkSize(workers); chunk < ports {
			ports = chunk
		}
	}

	budget := int64(rate) * int64(timeout) * shardSendWindowFactor
	if budget <= 0 {
		budget = 1
	}
	if budget > shardProbeCeiling {
		budget = shardProbeCeiling
	}
	shardTargets := int((budget + int64(ports) - 1) / int64(ports))
	if shardTargets < 1 {
		shardTargets = 1
	}
	if shardTargets > targetCount {
		shardTargets = targetCount
	}
	return shardTargets
}

func portScanPortDefinitionCount(config map[string]interface{}) int {
	portRange := "1-65535"
	if raw, ok := config["portRange"].(string); ok && strings.TrimSpace(raw) != "" {
		portRange = raw
	}
	definitions, err := portutil.ParsePortDefinitions(portRange)
	if err != nil {
		return 0
	}
	return len(definitions)
}
