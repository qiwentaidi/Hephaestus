package ai

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/lib/pentest/taskengine"
	"hephaestus-backend/lib/pentest/taskengine/db"
	"hephaestus-backend/pkg/auditmaterial"
)

func mobilePackage(t *testing.T, name string, entries map[string]string) *auditmaterial.File {
	t.Helper()
	var data bytes.Buffer
	zw := zip.NewWriter(&data)
	for entry, content := range entries {
		w, err := zw.Create(entry)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	m, err := auditmaterial.Receive(t.Context(), &data, name, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func TestAPKPlanRunsPlannerWorkerReview(t *testing.T) {
	ctx := t.Context()
	store := openAIPentestHandlerTestStore(t)
	dir := t.TempDir()
	database := filepath.Join(dir, "orchestration.db")
	open := func(t *testing.T) *taskengine.Runtime {
		t.Helper()
		rt, err := taskengine.OpenSQLite(ctx, database, dir)
		if err != nil {
			t.Fatal(err)
		}
		return rt
	}
	closeRuntime := func(t *testing.T, rt *taskengine.Runtime) {
		t.Helper()
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Fatal(err)
		}
	}
	profile := db.LLMProfile{Name: "fixture", Format: "openai", Model: "fixture-model", APIKey: "fixture", BaseURL: "http://127.0.0.1:1", HostProviderID: "fixture-provider"}
	material := mobilePackage(t, "test.apk", map[string]string{"AndroidManifest.xml": `<manifest package="local.example.fixture"/>`})
	report := auditmaterial.APKReport{Name: "test.apk", Package: "local.example.fixture", SHA256: material.SHA256}

	rt := open(t)
	_, source, err := publishAPKPlan(ctx, store, rt, pentest.Project{Name: "Source"}, "Source review", nil, material, "", &report, profile, profile, 2, nil)
	if err != nil {
		closeRuntime(t, rt)
		t.Fatal(err)
	}
	sourceID := nativeTaskID(source.ID)
	sourceIDs, err := resolvePlanSourceTasks(ctx, store, rt, []string{sourceID})
	if err != nil {
		closeRuntime(t, rt)
		t.Fatal(err)
	}
	project, run, err := publishAPKPlan(ctx, store, rt, pentest.Project{Name: "Mobile"}, "Mobile review", sourceIDs, material, "", &report, profile, profile, 3, nil)
	closeRuntime(t, rt)
	if err != nil {
		t.Fatal(err)
	}

	rt = open(t)
	defer closeRuntime(t, rt)
	entries, err := store.ListPlanRunSummaries(ctx, project.ID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Run.ID != run.ID {
		t.Fatalf("unexpected task list: %+v", entries)
	}
	if entries[0].Run.PlannerConversationID == "" || entries[0].Run.ControllerConversationID == "" {
		t.Fatalf("planning run has no role conversations: %+v", entries[0].Run)
	}
	if run.PlannerProviderID != "fixture-provider" || run.WorkerProviderID != "fixture-provider" {
		t.Fatalf("run profiles were %+v", run)
	}
	if run.MaxWorkers != 3 {
		t.Fatalf("worker cap was %d", run.MaxWorkers)
	}
	id := nativeTaskID(run.ID)
	if got := rt.Engine.HostTaskScenario(id); got != taskengine.APKAuditScenario {
		t.Fatalf("scenario was %q", got)
	}
	if got := rt.Engine.HostTaskSourceIDs(id); !reflect.DeepEqual(got, []string{sourceID}) {
		t.Fatalf("linked tasks were %v", got)
	}
	got, err := rt.Engine.HostAPKReport(id)
	if err != nil || !reflect.DeepEqual(got, report) {
		t.Fatalf("restored report=%+v, error=%v", got, err)
	}
	for _, name := range []string{"AndroidManifest.xml", "android-manifest.json", "manifest-summary.md", "package.apk"} {
		if _, statErr := os.Stat(filepath.Join(dir, "tasks", id, "source", name)); statErr != nil {
			t.Fatalf("evidence %s: %v", name, statErr)
		}
	}
	_, state, err := rt.Engine.HostTask(id)
	if err != nil {
		t.Fatal(err)
	}
	// The review is a normal planning task now: it must not be finalized as the
	// old completed static analysis, and it must be admissible/queued like any
	// other task when no LLM is ready.
	if state.Status == "done" || state.Status == "failed" {
		t.Fatalf("APK review did not stay in the shared execution path: %+v", state)
	}
	if err := rt.Engine.DeleteHostTask(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.Engine.HostAPKReport(id); err == nil {
		t.Fatal("report remained available after deleting its task")
	}
}

func TestIPAPlanLeavesReviewToTheAgent(t *testing.T) {
	ctx := t.Context()
	store := openAIPentestHandlerTestStore(t)
	dir := t.TempDir()
	rt, err := taskengine.OpenSQLite(ctx, filepath.Join(dir, "orchestration.db"), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := rt.Close(closeCtx); err != nil {
			t.Fatal(err)
		}
	}()
	profile := db.LLMProfile{Name: "fixture", Format: "openai", Model: "fixture-model", APIKey: "fixture", BaseURL: "http://127.0.0.1:1", HostProviderID: "fixture-provider"}
	material := mobilePackage(t, "Demo.ipa", map[string]string{
		"Payload/Demo.app/Info.plist":               `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleIdentifier</key><string>com.example.demo</string></dict></plist>`,
		"Payload/Demo.app/embedded.mobileprovision": "provision",
	})
	kind, app := material.MobilePackageKind()
	if kind != "ipa" || app != "Demo" {
		t.Fatalf("package layout = %q/%q", kind, app)
	}
	project, run, err := publishAPKPlan(ctx, store, rt, pentest.Project{Name: "IPAMobile"}, "iOS review", nil, material, app, nil, profile, profile, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := nativeTaskID(run.ID)
	if got := rt.Engine.HostTaskScenario(id); got != taskengine.APKAuditScenario {
		t.Fatalf("scenario was %q", got)
	}
	// No manifest report for iOS: the agent inspects the unpacked payload.
	if _, err := rt.Engine.HostAPKReport(id); err == nil {
		t.Fatal("iOS review fabricated an APK report")
	}
	source := filepath.Join(dir, "tasks", id, "source")
	for _, name := range []string{"Payload/Demo.app/Info.plist", "Payload/Demo.app/embedded.mobileprovision", "package-info.md"} {
		if _, statErr := os.Stat(filepath.Join(source, name)); statErr != nil {
			t.Fatalf("staged %s: %v", name, statErr)
		}
	}
	if entries, err := store.ListPlanRunSummaries(ctx, project.ID, "", 10); err != nil || len(entries) != 1 {
		t.Fatalf("plan runs = %+v, %v", entries, err)
	}
}
