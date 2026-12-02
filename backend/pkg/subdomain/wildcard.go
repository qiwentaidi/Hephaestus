package subdomain

import (
	"net"
	"sort"
	"strings"
	"sync"

	"hephaestus-backend/pkg/logger"
)

const (
	// wildcardProbeAttempts covers rotating wildcard answers without turning one
	// wildcard zone into an unbounded number of DNS queries.
	wildcardProbeAttempts = 3
	// A parent zone is only probed when at least two candidates live under it.
	// Single children are not worth an extra round of DNS queries, and most
	// scans have thousands of parents with exactly one child.
	minHostsPerWildcardParent = 2
	// Cap the probe budget for pathological candidate sets.
	maxWildcardParentProbes = 100
	wildcardParentWorkers   = 8
)

// A root using wildcard DNS does not make every child a wildcard result.
// Retain the observed answers so independently resolved children stay eligible
// for downstream scanning. Multiple probes cover rotating wildcard answers.
type wildcardDNSBaseline struct {
	ips    map[string]struct{}
	cnames map[string]struct{}
}

func probeWildcardDNS(domain string, dnsServers []string, timeout int) wildcardDNSBaseline {
	baseline := wildcardDNSBaseline{ips: make(map[string]struct{}), cnames: make(map[string]struct{})}
	root := normalizeRootDomain(domain)
	if root == "" || len(dnsServers) == 0 {
		return baseline
	}
	for i := 0; i < wildcardProbeAttempts; i++ {
		ips, cnames, err := resolveDNSRecords(generateRandomSubdomain(root), dnsServers, timeout)
		if err != nil {
			continue
		}
		for _, ip := range ips {
			if parsed := net.ParseIP(strings.TrimSpace(ip)); parsed != nil {
				baseline.ips[parsed.String()] = struct{}{}
			}
		}
		for _, cname := range cnames {
			if name := normalizeWildcardCNAME(cname); name != "" {
				baseline.cnames[name] = struct{}{}
			}
		}
	}
	return baseline
}

func (b wildcardDNSBaseline) detected() bool {
	return len(b.ips) > 0 || len(b.cnames) > 0
}

func (b wildcardDNSBaseline) matches(ips, cnames []string) bool {
	// A distinct CNAME is independent DNS evidence even when its IP is shared.
	if len(cnames) > 0 {
		for _, cname := range cnames {
			if _, ok := b.cnames[normalizeWildcardCNAME(cname)]; !ok {
				return false
			}
		}
		return true
	}
	if len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		parsed := net.ParseIP(strings.TrimSpace(ip))
		if parsed == nil {
			return false
		}
		if _, ok := b.ips[parsed.String()]; !ok {
			return false
		}
	}
	return true
}

func normalizeWildcardCNAME(cname string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(cname)), ".")
}

// immediateParent returns the closest enclosing zone of a host. Single-label
// parents (TLDs) are ignored because probing them is never meaningful.
func immediateParent(host string) string {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" {
		return ""
	}
	index := strings.IndexByte(host, '.')
	if index <= 0 || index == len(host)-1 {
		return ""
	}
	parent := host[index+1:]
	if !strings.Contains(parent, ".") {
		return ""
	}
	return parent
}

// collectWildcardParents keeps the parent zones worth probing: those with at
// least two candidates and not the already probed scan root.
func collectWildcardParents(hosts []string, root string) []string {
	counts := make(map[string]int, len(hosts))
	for _, host := range hosts {
		parent := immediateParent(host)
		if parent == "" || parent == root {
			continue
		}
		counts[parent]++
	}
	parents := make([]string, 0, len(counts))
	for parent, count := range counts {
		if count >= minHostsPerWildcardParent {
			parents = append(parents, parent)
		}
	}
	sort.Strings(parents)
	if len(parents) > maxWildcardParentProbes {
		logger.Warning("子级泛解析待探测父域 %d 个，超过上限，仅探测前 %d 个", len(parents), maxWildcardParentProbes)
		parents = parents[:maxWildcardParentProbes]
	}
	return parents
}

// probeWildcardParents resolves the generated baseline for every parent zone
// concurrently. Zones that do not answer for random children are dropped.
func probeWildcardParents(parents []string, dnsServers []string, timeout int) map[string]wildcardDNSBaseline {
	baselines := make(map[string]wildcardDNSBaseline, len(parents))
	if len(parents) == 0 {
		return baselines
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	workers := wildcardParentWorkers
	if workers > len(parents) {
		workers = len(parents)
	}
	queue := make(chan string)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for parent := range queue {
				baseline := probeWildcardDNS(parent, dnsServers, timeout)
				if !baseline.detected() {
					continue
				}
				mu.Lock()
				baselines[parent] = baseline
				mu.Unlock()
			}
		}()
	}
	for _, parent := range parents {
		queue <- parent
	}
	close(queue)
	wg.Wait()
	return baselines
}

// wildcardRegistry owns the wildcard baselines relevant to one resolution run:
// the scan root plus sub-level zones (for example *.test.example.com) that
// answer for every name below them.
type wildcardRegistry struct {
	root         string
	rootBaseline wildcardDNSBaseline
	parents      map[string]wildcardDNSBaseline
}

func newWildcardRegistry(root string, hosts []string, dnsServers []string, timeout int) *wildcardRegistry {
	normalizedRoot := normalizeRootDomain(root)
	registry := &wildcardRegistry{
		root:    normalizedRoot,
		parents: probeWildcardParents(collectWildcardParents(hosts, normalizedRoot), dnsServers, timeout),
	}
	if normalizedRoot != "" {
		registry.rootBaseline = probeWildcardDNS(normalizedRoot, dnsServers, timeout)
	}
	return registry
}

func (r *wildcardRegistry) detected() bool {
	if r == nil {
		return false
	}
	return r.rootBaseline.detected() || len(r.parents) > 0
}

// matches reports whether every observed answer is explained by the scan root
// baseline or by a sub-level wildcard zone. The root itself is never flagged.
func (r *wildcardRegistry) matches(host string, ips, cnames []string) bool {
	if r == nil {
		return false
	}
	normalized := normalizeRootDomain(host)
	if normalized == "" || normalized == r.root {
		return false
	}
	if r.rootBaseline.detected() && r.rootBaseline.matches(ips, cnames) {
		return true
	}
	if parent := immediateParent(normalized); parent != "" {
		if baseline, ok := r.parents[parent]; ok && baseline.matches(ips, cnames) {
			return true
		}
	}
	return false
}
