package toolbox

import (
	"strings"
	"testing"

	"github.com/projectdiscovery/interactsh/pkg/server"
	"github.com/projectdiscovery/nuclei/v3/pkg/output"
)

func TestNucleiTemplateDebugWriterRecordsInteractshInteraction(t *testing.T) {
	writer := newNucleiTemplateDebugWriter()
	err := writer.Write(&output.ResultEvent{
		TemplateID:    "post-api-ads-landing-preview",
		MatcherStatus: true,
		Matched:       "https://ads.redhaze.top/api/ads/landing-preview",
		Request:       "POST /api/ads/landing-preview HTTP/1.1\r\nHost: ads.redhaze.top",
		Interaction: &server.Interaction{
			Protocol:      "http",
			RemoteAddress: "203.0.113.10:4567",
			RawRequest:    "GET / HTTP/1.1\r\nHost: dc3tq3togu62m4vej4bgp6bptibbjmw0.oast.live",
			RawResponse:   "HTTP/1.1 200 OK\r\nContent-Type: text/html",
		},
	})
	if err != nil {
		t.Fatalf("write failed: %v", err)
	}
	if !writer.hasMatch() {
		t.Fatal("expected interactsh match to mark the writer as matched")
	}

	events := writer.snapshotEvents()
	if len(events) != 3 {
		t.Fatalf("expected interaction request/response and match events, got %d: %#v", len(events), events)
	}
	if events[0].Type != "request" || events[0].Request == "" {
		t.Fatalf("unexpected interaction request event: %#v", events[0])
	}
	if events[1].Type != "response" || events[1].Response == "" {
		t.Fatalf("unexpected interaction response event: %#v", events[1])
	}
	if events[2].Type != "match" {
		t.Fatalf("expected final event to be a match, got %q", events[2].Type)
	}
	if !strings.Contains(events[2].Message, "HTTP interaction from 203.0.113.10:4567") {
		t.Fatalf("match message is missing interaction details: %q", events[2].Message)
	}

	results := writer.snapshotResults()
	if len(results) != 1 {
		t.Fatalf("expected one debug result, got %#v", results)
	}
	if results[0].InteractionProtocol != "HTTP" || results[0].InteractionRemoteAddress == "" {
		t.Fatalf("debug result is missing interaction details: %#v", results[0])
	}
}
