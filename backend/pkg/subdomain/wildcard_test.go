package subdomain

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"hephaestus-backend/pkg/types"
)

func TestWildcardBaselineMatchesObservedAnswersOnly(t *testing.T) {
	original := resolveDNSRecords
	t.Cleanup(func() { resolveDNSRecords = original })
	calls := 0
	resolveDNSRecords = func(string, []string, int) ([]string, []string, error) {
		calls++
		switch calls {
		case 1:
			return []string{"203.0.113.10"}, []string{" CatchAll.EXAMPLE.NET. "}, nil
		case 2:
			return nil, nil, errors.New("temporary DNS failure")
		default:
			return []string{"203.0.113.11", "2001:db8::1"}, []string{"catchall.example.net"}, nil
		}
	}
	baseline := probeWildcardDNS("example.com", []string{"127.0.0.1:53"}, 1)
	if calls != 3 || !baseline.detected() {
		t.Fatalf("expected three probes and a detected wildcard, got %d / %#v", calls, baseline)
	}
	tests := []struct {
		name        string
		ips, cnames []string
		want        bool
	}{
		{"matching address", []string{"203.0.113.10"}, nil, true},
		{"rotating addresses", []string{"203.0.113.11", "203.0.113.10"}, nil, true},
		{"IPv6 normalization", []string{"2001:0db8:0:0:0:0:0:1"}, nil, true},
		{"independent address", []string{"203.0.113.20"}, nil, false},
		{"mixed addresses", []string{"203.0.113.10", "203.0.113.20"}, nil, false},
		{"unresolved", nil, nil, false},
		{"matching CNAME with rotating address", []string{"203.0.113.12"}, []string{"CATCHALL.example.net."}, true},
		{"independent CNAME sharing address", []string{"203.0.113.10"}, []string{"app.example.net"}, false},
		{"CNAME only", nil, []string{"catchall.example.net"}, true},
		{"invalid address", []string{"invalid"}, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := baseline.matches(tt.ips, tt.cnames); got != tt.want {
				t.Fatalf("matches = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRunnerDropsUnresolvedCandidatesAndMarksOnlyMatchingWildcardChildren(t *testing.T) {
	original := resolveDNSRecords
	t.Cleanup(func() { resolveDNSRecords = original })
	resolveDNSRecords = func(host string, _ []string, _ int) ([]string, []string, error) {
		switch host {
		case "real.example.com":
			return []string{"203.0.113.20"}, nil, nil
		case "alias.example.com":
			return []string{"203.0.113.10"}, []string{"independent.example.net"}, nil
		case "unresolved.example.com":
			return nil, nil, nil
		default:
			return []string{"203.0.113.10"}, nil, nil
		}
	}
	results := make(map[string]bool)
	engine := NewSubdomainEngine(context.Background(), types.SubdomainOption{
		DnsServers: []string{"127.0.0.1:53"}, Timeout: 1, Thread: 2,
	}, func(event string, data interface{}) {
		if event == "subdomainLoading" {
			result := data.(SubdomainResult)
			results[result.Subdomain] = result.IsWildcard
		}
	})
	engine.RunnerWithSources(context.Background(), "example.com", []string{
		"example.com", "random.example.com", "real.example.com", "alias.example.com", "unresolved.example.com",
	}, "test", nil)
	want := map[string]bool{
		"example.com": false, "random.example.com": true, "real.example.com": false,
		"alias.example.com": false,
	}
	if !reflect.DeepEqual(results, want) {
		t.Fatalf("results = %#v, want %#v", results, want)
	}
}

func TestRunnerMarksSubLevelWildcardChildren(t *testing.T) {
	original := resolveDNSRecords
	t.Cleanup(func() { resolveDNSRecords = original })
	resolveDNSRecords = func(host string, _ []string, _ int) ([]string, []string, error) {
		switch {
		case host == "real.example.com":
			return []string{"203.0.113.20"}, nil, nil
		case strings.HasSuffix(host, ".test.example.com"):
			return []string{"203.0.113.50"}, nil, nil
		default:
			return nil, nil, errors.New("NXDOMAIN")
		}
	}
	results := make(map[string]bool)
	engine := NewSubdomainEngine(context.Background(), types.SubdomainOption{
		DnsServers: []string{"127.0.0.1:53"}, Timeout: 1, Thread: 2,
	}, func(event string, data interface{}) {
		if event == "subdomainLoading" {
			result := data.(SubdomainResult)
			results[result.Subdomain] = result.IsWildcard
		}
	})
	engine.RunnerWithSources(context.Background(), "example.com", []string{
		"admin.test.example.com", "api.test.example.com", "real.example.com",
	}, "Chaos", nil)
	want := map[string]bool{
		"admin.test.example.com": true,
		"api.test.example.com":   true,
		"real.example.com":       false,
	}
	if !reflect.DeepEqual(results, want) {
		t.Fatalf("results = %#v, want %#v", results, want)
	}
}

func TestRunnerSkipsCandidatesWithoutAddress(t *testing.T) {
	original := resolveDNSRecords
	t.Cleanup(func() { resolveDNSRecords = original })
	resolveDNSRecords = func(host string, _ []string, _ int) ([]string, []string, error) {
		if host == "ok.example.com" {
			return []string{"203.0.113.10"}, nil, nil
		}
		return nil, nil, errors.New("NXDOMAIN")
	}
	var results []SubdomainResult
	engine := NewSubdomainEngine(context.Background(), types.SubdomainOption{
		DnsServers: []string{"127.0.0.1:53"}, Timeout: 1, Thread: 2,
	}, func(event string, data interface{}) {
		if event == "subdomainLoading" {
			results = append(results, data.(SubdomainResult))
		}
	})
	engine.RunnerWithSources(context.Background(), "example.com", []string{
		"ok.example.com", "missing.example.com",
	}, "Chaos", nil)
	if len(results) != 1 || results[0].Subdomain != "ok.example.com" || len(results[0].IPs) != 1 {
		t.Fatalf("only verified candidates may be emitted, got %#v", results)
	}
}

func TestImmediateParentIgnoresSingleLabelZones(t *testing.T) {
	tests := map[string]string{
		"example.com":        "",
		"www.example.com":    "example.com",
		"a.test.example.com": "test.example.com",
		"localhost":          "",
		"":                   "",
	}
	for host, want := range tests {
		if got := immediateParent(host); got != want {
			t.Fatalf("immediateParent(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestCollectWildcardParentsRequiresSiblingsAndCapsBudget(t *testing.T) {
	hosts := []string{"single.example.com", "a.real.example.com", "b.real.example.com"}
	got := collectWildcardParents(hosts, "example.com")
	want := []string{"real.example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("collectWildcardParents = %v, want %v", got, want)
	}

	hosts = hosts[:0]
	for i := 0; i < maxWildcardParentProbes+20; i++ {
		parent := fmt.Sprintf("p%03d.example.com", i)
		hosts = append(hosts, "a."+parent, "b."+parent)
	}
	got = collectWildcardParents(hosts, "example.com")
	if len(got) != maxWildcardParentProbes {
		t.Fatalf("parent probe budget = %d, want %d", len(got), maxWildcardParentProbes)
	}
}

func TestRunnerRelatedMarksSubLevelWildcardHosts(t *testing.T) {
	original := resolveDNSRecords
	t.Cleanup(func() { resolveDNSRecords = original })
	resolveDNSRecords = func(host string, _ []string, _ int) ([]string, []string, error) {
		switch {
		case host == "real.ab1.com":
			return []string{"203.0.113.20"}, nil, nil
		case strings.HasSuffix(host, ".test.ab1.com"):
			return []string{"203.0.113.50"}, nil, nil
		default:
			return nil, nil, errors.New("NXDOMAIN")
		}
	}
	results := map[string]bool{}
	engine := NewSubdomainEngine(context.Background(), types.SubdomainOption{Thread: 2, Timeout: 1}, func(event string, data interface{}) {
		if event == "subdomainLoading" {
			result := data.(SubdomainResult)
			results[result.Subdomain] = result.IsWildcard
		}
	})
	engine.RunnerRelated(context.Background(), []string{"a.test.ab1.com", "b.test.ab1.com", "real.ab1.com"}, "crt.sh")
	want := map[string]bool{
		"a.test.ab1.com": true,
		"b.test.ab1.com": true,
		"real.ab1.com":   false,
	}
	if !reflect.DeepEqual(results, want) {
		t.Fatalf("results = %#v, want %#v", results, want)
	}
}
