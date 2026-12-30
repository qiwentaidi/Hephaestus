package asset

import (
	"fmt"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"hephaestus-backend/pkg/database"
)

func mapAttributionFixture(t *testing.T) ([]AssetCenterItem, *mapRelations) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/map.db"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&database.SecurityFinding{}, &database.FindingAssetLink{}, &database.UnifiedAsset{}); err != nil {
		t.Fatal(err)
	}
	ips := []string{"192.0.2.10", "192.0.2.11", "192.0.2.12", "192.0.2.13"}
	items := []AssetCenterItem{}
	for i, ip := range ips {
		loc := []string{"中国/广东省/深圳市", "中国/广东省/广州市", "中国/浙江省/杭州市", "中国/广东省/深圳市"}[i]
		items = append(items, AssetCenterItem{AssetID: ip, Type: "ip", Value: ip, Location: loc, Operator: "示例网络"})
	}
	for _, name := range []string{"portal.example.com", "api.example.com", "mail.example.com", "edge.example.com", "docs.example.com"} {
		addresses := ips[:1]
		if name == "portal.example.com" {
			addresses = ips[:3]
		}
		if name == "edge.example.com" {
			addresses = ips[3:]
		}
		items = append(items, AssetCenterItem{Type: "domain", Value: name, AssetID: name, IPs: addresses})
	}
	items = append(items, AssetCenterItem{Type: "endpoint", EndpointHost: "portal.example.com", Value: "https://portal.example.com:443", Port: 443})
	for _, item := range items {
		if item.AssetID == "" {
			continue
		}
		if err := db.Create(&database.UnifiedAsset{ID: item.AssetID, CanonicalValue: item.Value, DisplayValue: item.Value, Type: item.Type}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i, f := range []struct{ owner, severity, status string }{
		{"portal.example.com", "critical", "open"}, {"portal.example.com", "high", "confirmed"},
		{"api.example.com", "high", "in_progress"}, {"mail.example.com", "medium", "open"},
		{ips[1], "medium", "open"}, {"edge.example.com", "critical", "open"}, {"docs.example.com", "critical", "closed"},
	} {
		id := fmt.Sprint(i)
		if err := db.Create(&database.SecurityFinding{ID: id, DedupKey: id, Severity: f.severity, Status: f.status, PrimaryAssetID: f.owner, Host: f.owner, CDNEdge: i == 5}).Error; err != nil {
			t.Fatal(err)
		}
		if i < 2 || i == 5 {
			for j, ip := range ips {
				role := []string{"resolved_ip", "related_ip", "related_ip", "cdn_edge_ip"}[j]
				if i == 5 && j != 3 {
					continue
				}
				if err := db.Create(&database.FindingAssetLink{ID: id + ip, FindingID: id, AssetID: ip, Role: role}).Error; err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	r, err := loadMapRelations(db, items)
	if err != nil {
		t.Fatal(err)
	}
	return items, r
}

func TestMapFindingOwnership(t *testing.T) {
	items, r := mapAttributionFixture(t)
	data := buildAssetMapOverviewWithRisk(items, time.Time{}, nil)
	r.applyOverview(&data, items)
	if data.TotalCritical != 1 || data.TotalHigh != 2 || data.TotalMedium != 2 || data.RiskAssets.Total != 4 || data.RiskAssets.Domain != 3 {
		t.Fatalf("global counts: %+v", data)
	}
	gd, zj := data.Regions[0], data.Regions[1]
	if gd.CriticalCount != 1 || gd.HighCount != 2 || gd.DirectMedium != 1 || gd.InheritedMedium != 1 || gd.RiskAssetCount != 4 || gd.DomainCount != 5 || gd.ServiceCount != 1 || zj.CriticalCount != 1 {
		t.Fatalf("regional counts: %+v", data.Regions)
	}
	q := assetMapAssetQuery{Scope: "located", Province: "广东", View: "risk", Relations: r, PageSize: 1}
	result := buildAssetMapAssetsWithRisk(items, q, nil)
	if result.Total != 4 || len(result.Items) != 1 || result.Items[0].AssetID != "portal.example.com" || len(result.Items[0].IPs) != 2 || result.Summary.CriticalCount != 1 {
		t.Fatalf("risk: %+v", result)
	}
	q.View = "domain"
	q.PageSize = 20
	domains := buildAssetMapAssetsWithRisk(items, q, nil)
	if domains.Total != 5 || domains.Items[0].HighCount != 1 || domains.Items[0].CriticalCount != 1 {
		t.Fatalf("domains: %+v", domains)
	}
	q.View = "ip"
	q.Keyword = "api.example.com"
	rows := buildAssetMapAssetsWithRisk(items, q, nil)
	if rows.Total != 1 || rows.Items[0].DirectHigh != 0 || rows.Items[0].InheritedHigh != 2 || len(rows.Items[0].Domains) != 4 {
		t.Fatalf("shared IP: %+v", rows)
	}
	q.Keyword = ""
	q.City = "广州"
	q.View = "risk"
	q.Risk = "critical"
	rows = buildAssetMapAssetsWithRisk(items, q, nil)
	if rows.Total != 1 || len(rows.Items[0].IPs) != 1 || rows.Summary.RiskAssetCount != 2 || rows.Summary.IPCount != 1 {
		t.Fatalf("city: %+v", rows)
	}
	q.View = "service"
	q.Risk = ""
	if got := buildAssetMapAssetsWithRisk(items, q, nil); got.Total != 1 {
		t.Fatalf("service: %+v", got)
	}
	q.View = "ip"
	q.City = ""
	q.Risk = "none"
	if got := buildAssetMapAssetsWithRisk(items, q, nil); got.Total != 1 || got.Items[0].Value != "192.0.2.13" || !got.Items[0].Domains[0].CDN {
		t.Fatalf("cdn: %+v", got)
	}
}
