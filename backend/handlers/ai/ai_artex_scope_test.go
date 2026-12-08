package ai

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/lib/pentest/taskengine"
	"hephaestus-backend/lib/pentest/taskengine/db"
	"hephaestus-backend/pkg/auditmaterial"
)

func TestOrchestrationTaskDescription(t *testing.T) {
	cases := []struct {
		name    string
		targets []string
		scope   []string
		want    string
	}{
		{name: "nothing declared", want: ""},
		{name: "targets only", targets: []string{"a.example.test", "b.example.test"}, want: "目标资产：a.example.test\nb.example.test"},
		{name: "scope defaults to targets", targets: []string{"a.example.test"}, scope: []string{"a.example.test"}, want: "目标资产：a.example.test"},
		{name: "distinct scope", targets: []string{"a.example.test"}, scope: []string{"a.example.test", "10.0.0.0/24"}, want: "目标资产：a.example.test\n授权范围：a.example.test\n10.0.0.0/24"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := orchestrationTaskDescription(tc.targets, tc.scope); got != tc.want {
				t.Fatalf("description = %q, want %q", got, tc.want)
			}
		})
	}
}

// A run without declared targets keeps working only when its objective states
// what may be tested; the old "targets cannot be empty" gate must not come back.
func TestResolveOrchestrationObjective(t *testing.T) {
	if _, err := resolveOrchestrationObjective("pentest", nil, "  "); err == nil {
		t.Fatal("empty objective with no targets was accepted")
	}
	objective, err := resolveOrchestrationObjective("pentest", nil, " 验证漏洞#cd565c4d 能否进一步深入利用 ")
	if err != nil || objective != "验证漏洞#cd565c4d 能否进一步深入利用" {
		t.Fatalf("objective = %q, err = %v", objective, err)
	}
	// A declared target list keeps the legacy default for compatibility.
	if objective, err = resolveOrchestrationObjective("pentest", []string{"a.example.test"}, ""); err != nil || objective == "" {
		t.Fatalf("declared targets lost their default objective: %q %v", objective, err)
	}
	if objective, err = resolveOrchestrationObjective("codeaudit", nil, ""); err != nil || !strings.Contains(objective, "代码审计") {
		t.Fatalf("codeaudit default objective = %q, err = %v", objective, err)
	}
}

func TestPlanScopeRowDisplayValue(t *testing.T) {
	cases := []struct {
		name string
		row  db.TaskScope
		want string
	}{
		{name: "root domain", row: db.TaskScope{Kind: "root_domain", Domain: "example.test"}, want: "example.test"},
		{name: "subdomain", row: db.TaskScope{Kind: "subdomain", Domain: "app.example.test"}, want: "app.example.test"},
		{name: "ip", row: db.TaskScope{Kind: "ip", Net: "10.0.0.7/32"}, want: "10.0.0.7/32"},
		{name: "company name", row: db.TaskScope{Kind: "company", CompanyName: "ACME"}, want: "ACME"},
		{name: "keyword", row: db.TaskScope{Kind: "keyword", Value: "客服系统"}, want: "客服系统"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := planScopeRow(tc.row).Value; got != tc.want {
				t.Fatalf("value = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPlanScopeRowsRoundTrip(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "orchestration.db")
		testPlanScopeRowsRoundTrip(t, func(ctx context.Context, dir string) (*taskengine.Runtime, error) {
			return taskengine.OpenSQLite(ctx, path, dir)
		})
	})
	t.Run("postgres", func(t *testing.T) {
		dsn := os.Getenv("ARTEX_TEST_DSN")
		if dsn == "" {
			t.Skip("ARTEX_TEST_DSN required (isolated PostgreSQL)")
		}
		testPlanScopeRowsRoundTrip(t, func(ctx context.Context, dir string) (*taskengine.Runtime, error) {
			return taskengine.Open(ctx, dsn, dir)
		})
	})
}

func testPlanScopeRowsRoundTrip(t *testing.T, open func(context.Context, string) (*taskengine.Runtime, error)) {
	ctx := context.Background()
	rt, err := open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		shutdown, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := rt.Close(shutdown); err != nil {
			t.Error(err)
		}
	}()
	profile := db.LLMProfile{Name: "scope fixture", Format: "openai", BaseURL: "http://127.0.0.1:1/v1", APIKey: "fixture", Model: "fixture", PoolExclude: true}
	task, err := rt.Engine.PrepareHostTask(taskengine.HostTaskOptions{Name: "scope fixture", Goal: "Verify scope rows", Planner: profile, Worker: profile, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rt.Engine.DeleteHostTask(ctx, task.ID); err != nil {
			t.Error(err)
		}
	}()
	taskID, err := strconv.ParseInt(task.ID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	run := pentest.PlanRun{ID: pentest.OrchestrationRunPrefix + task.ID, Objective: "scope fixture"}
	rows, err := addPlanScopeRow(rt, run, "subdomain", "app.example.test", "operator added")
	if err != nil || len(rows) != 1 {
		t.Fatalf("initial rows = %+v, err = %v", rows, err)
	}
	if rows[0].Kind != "subdomain" || rows[0].Value != "app.example.test" || rows[0].Source != "manual" || rows[0].Reason != "operator added" {
		t.Fatalf("stored row = %+v", rows[0])
	}
	// Duplicate scope rows collapse on the store's unique key.
	if rows, err = addPlanScopeRow(rt, run, "subdomain", "app.example.test", ""); err != nil || len(rows) != 1 {
		t.Fatalf("duplicate add = %+v, err = %v", rows, err)
	}
	if rows, err = addPlanScopeRow(rt, run, "cidr", "10.0.0.0/24", ""); err != nil || len(rows) != 2 {
		t.Fatalf("cidr add = %+v, err = %v", rows, err)
	}
	if _, err = addPlanScopeRow(rt, run, "cidr", "not-a-network", ""); err == nil {
		t.Fatal("invalid cidr was accepted")
	}
	if _, err = addPlanScopeRow(rt, run, "unknown-kind", "x.example.test", ""); err == nil {
		t.Fatal("unknown scope kind was accepted")
	}
	// Deleting must be scoped by task id: a bare row id from another task never
	// removes this run's authorization boundary.
	otherTaskID := taskID + 999999
	if removed, err := rt.DB.Assets().DeleteTaskScope(otherTaskID, rows[0].ID); err != nil || removed {
		t.Fatalf("cross-task delete removed=%v err=%v", removed, err)
	}
	deletedID := rows[0].ID
	rows, err = deletePlanScopeRow(rt, run, deletedID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("delete = %+v, err = %v", rows, err)
	}
	if _, err = deletePlanScopeRow(rt, run, deletedID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("repeated delete err = %v", err)
	}
}

func TestOrchestrationProjectScopeMergesRegisteredHosts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orchestration.db")
	ctx := context.Background()
	rt, err := taskengine.OpenSQLite(ctx, path, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		shutdown, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := rt.Close(shutdown); err != nil {
			t.Error(err)
		}
	}()
	profile := db.LLMProfile{Name: "project scope fixture", Format: "openai", BaseURL: "http://127.0.0.1:1/v1", APIKey: "fixture", Model: "fixture", PoolExclude: true}
	task, err := rt.Engine.PrepareHostTask(taskengine.HostTaskOptions{Name: "project scope fixture", Goal: "Verify project scope", Planner: profile, Worker: profile, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := rt.Engine.DeleteHostTask(ctx, task.ID); err != nil {
			t.Error(err)
		}
	}()
	store := openAIPentestHandlerTestStore(t)
	project, err := store.UpsertProject(ctx, pentest.Project{Name: "scope merge", ScopeJSON: `["declared.example"]`})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.CreatePlanRun(ctx, pentest.PlanRun{ID: pentest.OrchestrationRunPrefix + task.ID, ProjectID: project.ID, PlannerConversationID: "scope:planner", Objective: "scope merge"}); err != nil {
		t.Fatal(err)
	}
	run := pentest.PlanRun{ID: pentest.OrchestrationRunPrefix + task.ID, ProjectID: project.ID, Objective: "scope merge"}
	for _, row := range [][2]string{{"subdomain", "app.example.test"}, {"cidr", "10.0.0.0/24"}, {"keyword", "客服系统"}} {
		if _, err = addPlanScopeRow(rt, run, row[0], row[1], ""); err != nil {
			t.Fatal(err)
		}
	}
	scope := orchestrationProjectScope(ctx, rt, store, project)
	want := map[string]bool{"declared.example": true, "app.example.test": true, "10.0.0.0/24": true}
	if len(scope) != len(want) {
		t.Fatalf("project scope = %v", scope)
	}
	for _, value := range scope {
		if !want[value] {
			t.Fatalf("unexpected project scope value %q (all: %v)", value, scope)
		}
	}
}

// A static review is authorized for the material it was given, never for the
// host that material happens to live on. Legacy host rows stay hidden and the
// material is recovered so the panel is not left empty.
func TestStaticScopeUsesMaterialNotHost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orchestration.db")
	ctx := context.Background()
	rt, err := taskengine.OpenSQLite(ctx, path, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		shutdown, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := rt.Close(shutdown); err != nil {
			t.Error(err)
		}
	}()
	profile := db.LLMProfile{Name: "static scope fixture", Format: "openai", BaseURL: "http://127.0.0.1:1/v1", APIKey: "fixture", Model: "fixture", PoolExclude: true}

	t.Run("code audit", func(t *testing.T) {
		const repo = "https://github.com/feiyit/fytsoaoms"
		task, err := rt.Engine.PrepareHostTask(taskengine.HostTaskOptions{Name: "repo audit", Description: "源码目录：" + repo, Goal: "审计该仓库", Planner: profile, Worker: profile, Workers: 1, Scenario: "codeaudit"})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rt.Engine.DeleteHostTask(ctx, task.ID) }()
		taskID, err := strconv.ParseInt(task.ID, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		// A row left by an older build that derived scope from the URL host.
		if _, err = rt.DB.Assets().AddAgentScope(taskID, "subdomain", "github.com", "旧版本推断", "auto"); err != nil {
			t.Fatal(err)
		}
		run := pentest.PlanRun{ID: pentest.OrchestrationRunPrefix + task.ID, Objective: "审计该仓库", ScopeJSON: marshalPlanScope([]string{repo})}
		rows, err := planScopeRows(rt, run)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 0 {
			t.Fatalf("host rows leaked into a static scope: %+v", rows)
		}
		ensureStaticMaterialScope(rt, run)
		ensureStaticMaterialScope(rt, run) // idempotent
		if rows, err = planScopeRows(rt, run); err != nil || len(rows) != 1 {
			t.Fatalf("material rows = %+v, err = %v", rows, err)
		}
		if rows[0].Kind != "repo" || rows[0].Value != repo {
			t.Fatalf("repo row = %+v", rows[0])
		}
		if host := scopeHostValue(rows[0]); host != "" {
			t.Fatalf("material row leaked into the host projection: %q", host)
		}
	})

	t.Run("code audit local source", func(t *testing.T) {
		const dir = "/srv/app/source"
		task, err := rt.Engine.PrepareHostTask(taskengine.HostTaskOptions{Name: "local audit", Description: "源码材料：" + dir, Goal: "审计源码", Planner: profile, Worker: profile, Workers: 1, Scenario: "codeaudit"})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rt.Engine.DeleteHostTask(ctx, task.ID) }()
		run := pentest.PlanRun{ID: pentest.OrchestrationRunPrefix + task.ID, Objective: "审计源码"}
		ensureStaticMaterialScope(rt, run)
		rows, err := planScopeRows(rt, run)
		if err != nil || len(rows) != 1 {
			t.Fatalf("material rows = %+v, err = %v", rows, err)
		}
		if rows[0].Kind != "repo" || rows[0].Value != dir {
			t.Fatalf("repo row = %+v", rows[0])
		}
	})

	t.Run("apk review", func(t *testing.T) {
		task, err := rt.Engine.PrepareHostTask(taskengine.HostTaskOptions{Name: "apk audit", Description: "APK 已解包", Goal: "复核安装包", Planner: profile, Worker: profile, Workers: 1, Scenario: "apkaudit"})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rt.Engine.DeleteHostTask(ctx, task.ID) }()
		if err = rt.Engine.SaveHostAPKReport(task.ID, auditmaterial.APKReport{Package: "com.cacapp.comforthome"}); err != nil {
			t.Fatal(err)
		}
		run := pentest.PlanRun{ID: pentest.OrchestrationRunPrefix + task.ID, Objective: "复核安装包"}
		ensureStaticMaterialScope(rt, run)
		rows, err := planScopeRows(rt, run)
		if err != nil || len(rows) != 1 {
			t.Fatalf("material rows = %+v, err = %v", rows, err)
		}
		if rows[0].Kind != "app" || rows[0].Value != "com.cacapp.comforthome" {
			t.Fatalf("app row = %+v", rows[0])
		}
	})
}
