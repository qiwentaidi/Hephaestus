package ai

import (
	"context"
	"strings"
	"testing"

	"hephaestus-backend/internal/testfixture"
	"hephaestus-backend/pkg/database"
)

func TestAIScanReadersVersionPaginationAndPausedState(t *testing.T) {
	db := testfixture.SQLiteDB(t)
	if err := db.AutoMigrate(&database.PortScanResult{}, &database.VulnScanDirResult{}, &database.FingerprintInfo{}, &database.VulnerabilityInfo{}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"webscan", "portscan", "dirscan"} {
		for _, version := range []int{1, 2} {
			task := database.VulnScanTask{ID: kind, Version: version, ScanType: kind, Status: "paused", PauseRequested: true, Config: `{"token":"never return"}`}
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, version := range []int{1, 2} {
		for _, port := range []int{80, 443, 8080} {
			if err := db.Create(&database.PortScanResult{TaskID: "portscan", Version: version, Host: "example.test", Port: port}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	ctx := context.Background()
	state, err := readPentestScanWithDB(ctx, db, "attack_surface_get_scan_task", pentestScanReadArgs{TaskID: "portscan"})
	if err != nil || state["version"] != 2 || state["status"] != "paused" || state["pauseRequested"] != true || state["config"] != nil {
		t.Fatal(state, err)
	}
	for offset := 0; offset < 3; offset++ {
		page, err := readPentestScanWithDB(ctx, db, "attack_surface_list_scan_results", pentestScanReadArgs{TaskID: "portscan", Version: 1, Offset: offset, Limit: 1})
		if err != nil || page["total"] != int64(3) || page["nextOffset"] != offset+1 || page["hasMore"] != (offset < 2) {
			t.Fatal(page, err)
		}
	}
	if _, err = readPentestScanWithDB(ctx, db, "attack_surface_list_scan_results", pentestScanReadArgs{TaskID: "portscan", ResultType: "vulnerabilities"}); err == nil {
		t.Fatal("wrong type accepted")
	}
	for _, kind := range []string{"webscan", "dirscan"} {
		got, err := readPentestScanWithDB(ctx, db, "attack_surface_list_scan_results", pentestScanReadArgs{TaskID: kind})
		if err != nil || got["hasMore"] != false || got["status"] != "paused" {
			t.Fatal(got, err)
		}
	}
	if err := db.Create(&database.VulnerabilityInfo{TaskID: "webscan", Version: 2, VulnURL: "https://example.test", Response: strings.Repeat("a", 3000)}).Error; err != nil {
		t.Fatal(err)
	}
	got, err := readPentestScanWithDB(ctx, db, "attack_surface_list_scan_results", pentestScanReadArgs{TaskID: "webscan", ResultType: "vulnerabilities"})
	if err != nil {
		t.Fatal(err)
	}
	row := got["results"].([]map[string]any)[0]
	if row["response_truncated"] != true {
		t.Fatal(row)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = readPentestScanWithDB(cancelled, db, "attack_surface_get_scan_task", pentestScanReadArgs{TaskID: "portscan"}); err == nil {
		t.Fatal("ignored cancellation")
	}
	var task database.VulnScanTask
	if err := db.Where("id = ? AND version = ?", "portscan", 2).First(&task).Error; err != nil || task.Status != "paused" {
		t.Fatal("reader changed task", task, err)
	}
}

func TestAIScanReadersCrackAndCombinationResults(t *testing.T) {
	db := testfixture.SQLiteDB(t)
	if err := db.AutoMigrate(&database.PortScanResult{}, &database.VulnScanDirResult{}, &database.FingerprintInfo{}, &database.VulnerabilityInfo{}); err != nil {
		t.Fatal(err)
	}

	for _, version := range []int{1, 2} {
		task := database.VulnScanTask{ID: "crack", Version: version, ScanType: "crack", Status: "completed", Targets: `["mysql://192.0.2.10:3306"]`}
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&database.VulnerabilityInfo{ID: "crack-v1-a", TaskID: "crack", Version: 1, TemplateID: "mysql-weak", VulnName: "MySQL weak password", Severity: "high", VulnURL: "mysql://192.0.2.10:3306"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.VulnerabilityInfo{ID: "crack-v1-b", TaskID: "crack", Version: 1, TemplateID: "ssh-weak", VulnName: "SSH weak password", Severity: "high", VulnURL: "ssh://192.0.2.11:22"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.VulnerabilityInfo{ID: "crack-v2-a", TaskID: "crack", Version: 2, TemplateID: "redis-weak", VulnName: "Redis weak password", Severity: "high", VulnURL: "redis://192.0.2.12:6379"}).Error; err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	state, err := readPentestScanWithDB(ctx, db, "attack_surface_get_scan_task", pentestScanReadArgs{TaskID: "crack"})
	if err != nil || state["scanType"] != "crack" || state["version"] != 2 {
		t.Fatal(state, err)
	}
	if got := state["resultTypes"].([]string); len(got) != 1 || got[0] != "vulnerabilities" {
		t.Fatal(state["resultTypes"])
	}
	crackPage, err := readPentestScanWithDB(ctx, db, "attack_surface_list_scan_results", pentestScanReadArgs{TaskID: "crack"})
	if err != nil || crackPage["resultType"] != "vulnerabilities" || crackPage["total"] != int64(1) {
		t.Fatal(crackPage, err)
	}
	crackPage, err = readPentestScanWithDB(ctx, db, "attack_surface_list_scan_results", pentestScanReadArgs{TaskID: "crack", Version: 1})
	if err != nil || crackPage["total"] != int64(2) {
		t.Fatal(crackPage, err)
	}
	if _, err := readPentestScanWithDB(ctx, db, "attack_surface_list_scan_results", pentestScanReadArgs{TaskID: "crack", ResultType: "ports"}); err == nil {
		t.Fatal("crack reader accepted an unrelated result type")
	}

	parent := database.VulnScanTask{ID: "combo", Version: 1, ScanType: "combination", ParentCombinationID: "combination-1", Status: "completed", Targets: `["192.0.2.0/24"]`}
	if err := db.Create(&parent).Error; err != nil {
		t.Fatal(err)
	}
	for _, child := range []database.VulnScanTask{
		{ID: "combo-web", Version: 1, ScanType: "webscan", ParentCombinationID: "combination-1", Status: "completed"},
		{ID: "combo-port", Version: 1, ScanType: "portscan", ParentCombinationID: "combination-1", Status: "completed"},
		{ID: "combo-web", Version: 2, ScanType: "webscan", ParentCombinationID: "combination-1", Status: "completed"},
	} {
		if err := db.Create(&child).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Create(&database.VulnerabilityInfo{ID: "combo-parent-vuln", TaskID: "combo", Version: 1, TemplateID: "parent", VulnName: "Parent finding", Severity: "high", VulnURL: "https://parent.example.test"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.VulnerabilityInfo{ID: "combo-child-vuln", TaskID: "combo-web", Version: 1, TemplateID: "child", VulnName: "Child finding", Severity: "high", VulnURL: "https://child.example.test"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.VulnerabilityInfo{ID: "combo-old-child-vuln", TaskID: "combo-web", Version: 2, TemplateID: "old", VulnName: "Other version", Severity: "high", VulnURL: "https://old.example.test"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.PortScanResult{TaskID: "combo-port", Version: 1, Host: "192.0.2.20", Port: 3306, Transport: "tcp", Protocol: "mysql"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&database.PortScanResult{TaskID: "combo-port", Version: 2, Host: "192.0.2.21", Port: 6379, Transport: "tcp", Protocol: "redis"}).Error; err != nil {
		t.Fatal(err)
	}

	state, err = readPentestScanWithDB(ctx, db, "attack_surface_get_scan_task", pentestScanReadArgs{TaskID: "combo"})
	if err != nil || state["scanType"] != "combination" || state["version"] != 1 {
		t.Fatal(state, err)
	}
	comboVulns, err := readPentestScanWithDB(ctx, db, "attack_surface_list_scan_results", pentestScanReadArgs{TaskID: "combo", ResultType: "vulnerabilities"})
	if err != nil || comboVulns["total"] != int64(2) || comboVulns["hasMore"] != false {
		t.Fatal(comboVulns, err)
	}
	comboPage, err := readPentestScanWithDB(ctx, db, "attack_surface_list_scan_results", pentestScanReadArgs{TaskID: "combo", ResultType: "vulnerabilities", Limit: 1})
	if err != nil || comboPage["total"] != int64(2) || comboPage["hasMore"] != true || comboPage["nextOffset"] != 1 {
		t.Fatal(comboPage, err)
	}
	combinedPorts, err := readPentestScanWithDB(ctx, db, "attack_surface_list_scan_results", pentestScanReadArgs{TaskID: "combo", ResultType: "ports"})
	if err != nil || combinedPorts["total"] != int64(1) || len(combinedPorts["results"].([]map[string]any)) != 1 {
		t.Fatal(combinedPorts, err)
	}
	if got := combinedPorts["results"].([]map[string]any)[0]; got["port"] != 3306 {
		t.Fatal(got)
	}
}
