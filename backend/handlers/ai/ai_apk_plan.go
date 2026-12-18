package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"hephaestus-backend/lib/pentest"
	"hephaestus-backend/lib/pentest/taskengine"
	artexdb "hephaestus-backend/lib/pentest/taskengine/db"
	aipkg "hephaestus-backend/pkg/ai"
	"hephaestus-backend/pkg/auditmaterial"
	"hephaestus-backend/pkg/safefile"

	"github.com/gin-gonic/gin"
)

const mobileDefaultObjective = "对该移动端安装包进行漏洞检测：梳理安装包暴露面与安全配置，产出可复核的结论与发现"
const apkTaskDescription = "APK 已解包到当前任务的 source 目录；android-manifest.json 与 manifest-summary.md 提供解析后的清单。"
const mobilePackageDescription = "移动端安装包已解包到当前任务的 source 目录，plist 用 ReadPlist 读取。"

// createAPKPlan handles 移动端测试. APK manifests are extracted deterministically
// for the evidence panel; other packages are only unpacked. In both cases the
// shared Planner/Worker engine reviews the material and decides what to check —
// no per-platform audit rules live here.
func createAPKPlan(c *gin.Context, req createPlanRunRequest, upload *multipart.FileHeader) {
	if strings.TrimSpace(req.SourcePath) != "" || len(req.Targets) != 0 || len(req.Scope) != 0 {
		nativeError(c, http.StatusBadRequest, fmt.Errorf("移动端测试仅接受安装包文件或下载地址"))
		return
	}
	ctx := c.Request.Context()
	store, err := aipkg.StoreFromAppDB(ctx)
	if err != nil {
		nativeError(c, http.StatusInternalServerError, err)
		return
	}
	rt, err := taskengine.Get(ctx)
	if err != nil {
		nativeError(c, http.StatusServiceUnavailable, err)
		return
	}
	sources, err := resolvePlanSourceTasks(ctx, store, rt, req.SourceTaskIDs)
	if err != nil {
		nativeError(c, http.StatusBadRequest, err)
		return
	}
	material, err := receiveAuditMaterial(c, upload, req.MaterialURL)
	if err != nil {
		nativeError(c, http.StatusBadRequest, err)
		return
	}
	defer material.Close()
	kind, appName := material.MobilePackageKind()
	var report *auditmaterial.APKReport
	switch kind {
	case "apk":
		parsed, inspectErr := material.InspectAPK()
		if inspectErr != nil {
			nativeError(c, http.StatusBadRequest, inspectErr)
			return
		}
		report = &parsed
	case "ipa":
	default:
		nativeError(c, http.StatusBadRequest, fmt.Errorf("请上传 APK 或 IPA 安装包"))
		return
	}
	planner, err := artexProfile(req.PlannerProviderID, req.PlannerModel)
	if err != nil {
		nativeError(c, http.StatusBadRequest, err)
		return
	}
	worker, err := artexProfile(req.WorkerProviderID, req.WorkerModel)
	if err != nil {
		nativeError(c, http.StatusBadRequest, err)
		return
	}
	if req.MaxTotalWorkers > 0 {
		nativeError(c, http.StatusBadRequest, fmt.Errorf("智能编排不使用旧 Worker 总数预算，请设为 0"))
		return
	}
	workers := req.MaxWorkers
	if workers <= 0 {
		workers = defaultOrchestrationWorkers
	}
	workers = min(workers, 8)
	var fallbackProfiles []artexdb.LLMProfile
	if fallbacks, ok, fallbackErr := artexFallbackProfiles(); fallbackErr != nil {
		log.Printf("[orchestration] 备用模型配置不可用，本次任务不启用主备切换: %v", fallbackErr)
	} else if ok {
		fallbackProfiles = fallbacks
	}
	defaultName := appName
	if report != nil {
		defaultName = report.Package
	}
	if defaultName == "" {
		defaultName = material.Name
	}
	objective := firstNonEmptyPentest(req.Objective, mobileDefaultObjective)
	project := pentest.Project{Name: firstNonEmptyPentest(req.ProjectName, "移动端测试 · "+defaultName), Description: objective}
	if req.ProjectID != "" {
		project, err = store.GetProject(ctx, req.ProjectID)
		if err != nil {
			nativeError(c, http.StatusBadRequest, err)
			return
		}
	}
	project, run, err := publishAPKPlan(ctx, store, rt, project, objective, sources, material, appName, report, planner, worker, workers, fallbackProfiles)
	if err != nil {
		nativeError(c, http.StatusInternalServerError, err)
		return
	}
	snapshot, err := planRunSnapshot(ctx, store, run)
	if err != nil {
		snapshot = map[string]any{"run": run, "project": planProjectDTO(project), "items": []any{}, "projectionPending": true}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": snapshot})
}

// publishAPKPlan stages the package material, prepares the static host task and
// publishes its plan run. APK packages additionally persist the deterministic
// manifest report for the evidence panel; IPA packages are only unpacked and the
// agent decides what to inspect.
func publishAPKPlan(ctx context.Context, store *pentest.SQLStore, rt *taskengine.Runtime, project pentest.Project, objective string, sources []int64, material *auditmaterial.File, appName string, report *auditmaterial.APKReport, planner, worker artexdb.LLMProfile, workers int, fallbacks []artexdb.LLMProfile) (pentest.Project, pentest.PlanRun, error) {
	if project.ID == "" {
		var err error
		project, err = store.UpsertProject(ctx, pentest.Project{Name: project.Name, Description: objective, Status: "active"})
		if err != nil {
			return pentest.Project{}, pentest.PlanRun{}, err
		}
	}
	// Both platforms are unpacked: the agent needs the actual package contents
	// (dex/resources/assets/native libs or Payload/*.app), not only a summary.
	staged, cleanup, err := rt.Engine.StageHostPackage(ctx, material)
	defer cleanup()
	if err != nil {
		return pentest.Project{}, pentest.PlanRun{}, err
	}
	if report != nil {
		if err := writeStagedFiles(staged, apkEvidenceFiles(*report, material.Name)); err != nil {
			return pentest.Project{}, pentest.PlanRun{}, err
		}
	} else if err := safefile.WriteFile(staged, filepath.Join(staged, "package-info.md"), []byte(renderMobilePackageInfo(material)), 0o600); err != nil {
		return pentest.Project{}, pentest.PlanRun{}, err
	}
	description := mobilePackageDescription
	if report != nil {
		description = apkTaskDescription
	}
	t, err := rt.Engine.PrepareHostTask(taskengine.HostTaskOptions{
		Name: project.Name, Description: description, Goal: objective,
		Planner: planner, Worker: worker, Fallbacks: fallbacks, Workers: workers,
		SourceTaskIDs: sources, Scenario: taskengine.APKAuditScenario, StagedSource: staged,
	})
	if err != nil {
		return pentest.Project{}, pentest.PlanRun{}, err
	}
	if report != nil {
		if err := rt.Engine.SaveHostAPKReport(t.ID, *report); err != nil {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return pentest.Project{}, pentest.PlanRun{}, errors.Join(err, rt.Engine.DeleteHostTask(cleanupCtx, t.ID))
		}
	}
	// The package the operator supplied is the whole authorization boundary of a
	// mobile review. Register it before planning so the run never falls back to a
	// network host.
	scopeValue := appName
	if report != nil {
		scopeValue = report.Package
	}
	if scopeValue != "" {
		if scopeErr := addMaterialScope(rt, t.ID, "app", scopeValue, "移动端安装包"); scopeErr != nil {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return pentest.Project{}, pentest.PlanRun{}, errors.Join(scopeErr, rt.Engine.DeleteHostTask(cleanupCtx, t.ID))
		}
	}
	run := pentest.PlanRun{
		ID: pentest.OrchestrationRunPrefix + t.ID, ProjectID: project.ID, Objective: objective,
		ScopeJSON: "[]", Status: "planning",
		PlannerProviderID: planner.HostProviderID, PlannerModel: planner.Model,
		WorkerProviderID: worker.HostProviderID, WorkerModel: worker.Model,
		MaxWorkers: workers,
	}
	run, _, err = publishPreparedPlan(ctx, store, rt, project, t, run, nil, objective)
	return project, run, err
}

func writeStagedFiles(dir string, files map[string][]byte) error {
	for name, data := range files {
		// The staged package lives in the shared task workspace. Do not follow a
		// symlink planted there: write through a rooted handle instead.
		path := filepath.Join(dir, filepath.Base(filepath.Clean(name)))
		if err := safefile.WriteFile(dir, path, data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// apkEvidenceFiles renders the manifest evidence the static agent surface reads
// from ../source. The structured JSON is the source of truth; the summary makes
// the same facts readable without the model having to scan the whole array.
func apkEvidenceFiles(report auditmaterial.APKReport, materialName string) map[string][]byte {
	files := map[string][]byte{}
	if data, err := json.MarshalIndent(report, "", "  "); err == nil {
		files["android-manifest.json"] = append(data, '\n')
	}
	files["manifest-summary.md"] = []byte(renderAPKManifestSummary(report, materialName))
	return files
}

func renderAPKManifestSummary(report auditmaterial.APKReport, materialName string) string {
	name := strings.TrimSpace(materialName)
	if name == "" {
		name = report.Name
	}
	var b strings.Builder
	b.WriteString("# APK manifest evidence\n\n")
	fmt.Fprintf(&b, "- File: `%s`\n", name)
	fmt.Fprintf(&b, "- Package: `%s`\n", report.Package)
	if report.Version != "" || report.VersionCode != "" {
		fmt.Fprintf(&b, "- Version: %s (versionCode %s)\n", firstNonEmptyPentest(report.Version, "—"), firstNonEmptyPentest(report.VersionCode, "—"))
	}
	fmt.Fprintf(&b, "- Size: %d bytes\n", report.Size)
	fmt.Fprintf(&b, "- SHA-256: `%s`\n\n", report.SHA256)

	b.WriteString("## Security configuration\n\n")
	if len(report.Configuration) == 0 {
		b.WriteString("- No application-level security flag is declared.\n")
	} else {
		for _, item := range report.Configuration {
			fmt.Fprintf(&b, "- `%s`: %s\n", item.Name, firstNonEmptyPentest(item.Value, "not declared"))
		}
	}
	b.WriteString("\n## Components\n\n")
	if len(report.Components) == 0 {
		b.WriteString("- No component is declared in the manifest.\n")
	} else {
		for _, component := range report.Components {
			permission := component.Permission
			if permission == "" {
				permission = "none"
			}
			fmt.Fprintf(&b, "- %s `%s` exported=%s permission=%s\n", component.Type, component.Name, firstNonEmptyPentest(component.Exported, "not declared"), permission)
		}
	}
	b.WriteString("\n## Permissions\n\n")
	if len(report.Permissions) == 0 {
		b.WriteString("- No permission is declared.\n")
	} else {
		for _, permission := range report.Permissions {
			fmt.Fprintf(&b, "- `%s`\n", permission)
		}
	}
	b.WriteString("\n## Reading rules\n\n")
	b.WriteString("- The structured file `android-manifest.json` is authoritative; this summary mirrors it.\n")
	b.WriteString("- Only the manifest is available: there is no decompiled code, runtime behaviour or network evidence.\n")
	b.WriteString("- `exported=true` is an exposure condition, not a vulnerability by itself; the finding must name the missing guard and the impact.\n")
	return b.String()
}

// renderMobilePackageInfo orients the agent when the package is not an APK: the
// archive is extracted as-is and the model chooses which files to read.
func renderMobilePackageInfo(material *auditmaterial.File) string {
	var b strings.Builder
	b.WriteString("# Mobile package evidence\n\n")
	fmt.Fprintf(&b, "- File: `%s`\n", material.Name)
	fmt.Fprintf(&b, "- Size: %d bytes\n", material.Size)
	fmt.Fprintf(&b, "- SHA-256: `%s`\n", material.SHA256)
	b.WriteString("- The archive has been extracted into this directory.\n")
	b.WriteString("- iOS plist files (Payload/<App>.app/Info.plist, *.entitlements, PrivacyInfo.xcprivacy) are usually binary: read them with ReadPlist.\n")
	b.WriteString("- Use LS / Glob to discover the actual bundle contents; there is no decompiled code, runtime or network evidence.\n")
	return b.String()
}
