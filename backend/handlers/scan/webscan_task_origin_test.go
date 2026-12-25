package scan

import (
	"testing"

	"hephaestus-backend/internal/testfixture"
	"hephaestus-backend/pkg/database"
)

func TestCombinedTaskListIncludesAIOrigin(t *testing.T) {
	db := testfixture.SQLiteDB(t)
	for _, task := range []database.VulnScanTask{
		{ID: "ai", Version: 1, TaskName: "AI scan", ScanType: "jsscan", CreatedByAI: true},
		{ID: "user", Version: 1, TaskName: "User scan", ScanType: "webscan"},
	} {
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
	}
	listSQL, args, _, _ := buildCombinedTasksQueries(nil, nil, nil, "", 20, 0)
	var rows []combinedTaskRow
	if err := db.Raw(listSQL, args...).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("task count = %d, want 2", len(rows))
	}
	for _, row := range rows {
		if row.CreatedByAI != (row.ID == "ai") {
			t.Fatalf("task %s createdByAI = %v", row.ID, row.CreatedByAI)
		}
	}
}

func TestCombinedTaskListFiltersMultipleStatuses(t *testing.T) {
	db := testfixture.SQLiteDB(t)
	for _, task := range []database.VulnScanTask{
		{ID: "pending", Version: 1, TaskName: "Pending", ScanType: "webscan", Status: "pending"},
		{ID: "running", Version: 1, TaskName: "Running", ScanType: "webscan", Status: "running"},
		{ID: "completed", Version: 1, TaskName: "Completed", ScanType: "webscan", Status: "completed"},
	} {
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
	}
	listSQL, args, _, _ := buildCombinedTasksQueries(nil, []string{"pending", "completed"}, nil, "", 20, 0)
	var rows []combinedTaskRow
	if err := db.Raw(listSQL, args...).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("task count = %d, want 2", len(rows))
	}
	for _, row := range rows {
		if row.Status != "pending" && row.Status != "completed" {
			t.Fatalf("unexpected status %q", row.Status)
		}
	}
}

func TestCombinedTaskListFiltersMultipleScanTypes(t *testing.T) {
	db := testfixture.SQLiteDB(t)
	for _, task := range []database.VulnScanTask{
		{ID: "webscan", Version: 1, TaskName: "Web", ScanType: "webscan", Status: "pending"},
		{ID: "portscan", Version: 1, TaskName: "Port", ScanType: "portscan", Status: "pending"},
		{ID: "combination", Version: 1, TaskName: "Combo", ScanType: "combination", Status: "pending"},
	} {
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
	}
	listSQL, args, _, _ := buildCombinedTasksQueries([]string{"webscan", "combination"}, nil, nil, "", 20, 0)
	var rows []combinedTaskRow
	if err := db.Raw(listSQL, args...).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("task count = %d, want 2", len(rows))
	}
	for _, row := range rows {
		if row.ScanType != "webscan" && row.ScanType != "combination" {
			t.Fatalf("unexpected scan type %q", row.ScanType)
		}
	}
}

func TestCombinedTaskListFiltersTaskOrigin(t *testing.T) {
	db := testfixture.SQLiteDB(t)
	for _, task := range []database.VulnScanTask{
		{ID: "ai", Version: 1, TaskName: "AI scan", ScanType: "webscan", CreatedByAI: true},
		{ID: "human", Version: 1, TaskName: "Human scan", ScanType: "webscan"},
	} {
		if err := db.Create(&task).Error; err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name    string
		origins []string
		wantIDs []string
	}{
		{name: "ai", origins: []string{"ai"}, wantIDs: []string{"ai"}},
		{name: "human", origins: []string{"human"}, wantIDs: []string{"human"}},
		{name: "both", origins: []string{"ai", "human"}, wantIDs: []string{"ai", "human"}},
		{name: "none", origins: nil, wantIDs: []string{"ai", "human"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listSQL, args, countSQL, countArgs := buildCombinedTasksQueries(nil, nil, tc.origins, "", 20, 0)
			var rows []combinedTaskRow
			if err := db.Raw(listSQL, args...).Scan(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if len(rows) != len(tc.wantIDs) {
				t.Fatalf("task count = %d, want %d", len(rows), len(tc.wantIDs))
			}
			want := make(map[string]struct{}, len(tc.wantIDs))
			for _, id := range tc.wantIDs {
				want[id] = struct{}{}
			}
			for _, row := range rows {
				if _, ok := want[row.ID]; !ok {
					t.Fatalf("unexpected task %q", row.ID)
				}
			}
			var total int64
			if err := db.Raw(countSQL, countArgs...).Scan(&total).Error; err != nil {
				t.Fatal(err)
			}
			if int(total) != len(tc.wantIDs) {
				t.Fatalf("total = %d, want %d", total, len(tc.wantIDs))
			}
		})
	}
}

func TestNormalizeTaskOriginFilters(t *testing.T) {
	got := normalizeTaskOriginFilters([]string{"AI", "manual", "human", "unknown", " ai "})
	if len(got) != 2 || got[0] != "ai" || got[1] != "human" {
		t.Fatalf("normalizeTaskOriginFilters() = %v, want [ai human]", got)
	}
}
