package taskqueue

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSerializedScanTypeUsesDedicatedSingleLane(t *testing.T) {
	for _, scanType := range []string{"jsscan", " JSSCAN "} {
		if !IsSerializedScanType(scanType) {
			t.Fatalf("scan type %q should use the serialized lane", scanType)
		}
	}
	if IsSerializedScanType("webscan") {
		t.Fatal("webscan must stay on the shared scan queue")
	}
	if got := QueueForScanType("jsscan").GetMaxConcurrent(); got != 1 {
		t.Fatalf("serialized scan lane concurrency = %d, want 1", got)
	}
}

func TestRunScanTaskSerializesJSScanWithoutBlockingTheSharedQueue(t *testing.T) {
	firstEntered := make(chan struct{}, 1)
	secondEntered := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	var active, peak atomic.Int32
	var wg sync.WaitGroup
	errs := make(chan error, 2)

	run := func(entered chan<- struct{}, release <-chan struct{}) {
		defer wg.Done()
		errs <- RunScanTask(context.Background(), "jsscan", "js-task", func() error {
			current := active.Add(1)
			defer active.Add(-1)
			for {
				previous := peak.Load()
				if current <= previous || peak.CompareAndSwap(previous, current) {
					break
				}
			}
			entered <- struct{}{}
			<-release
			return nil
		})
	}

	wg.Add(2)
	go run(firstEntered, releaseFirst)
	select {
	case <-firstEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("first jsscan task did not start")
	}

	go run(secondEntered, releaseFirst)
	select {
	case <-secondEntered:
		t.Fatal("second jsscan task entered while the first still held the serialized lane")
	case <-time.After(150 * time.Millisecond):
	}

	close(releaseFirst)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("RunScanTask returned error: %v", err)
		}
	}
	if got := peak.Load(); got != 1 {
		t.Fatalf("peak concurrent jsscan handlers = %d, want 1", got)
	}
}
