package asset

import (
	"net"
	"sort"
	"time"

	"hephaestus-backend/pkg/database"
	"hephaestus-backend/pkg/findings"

	"gorm.io/gorm"
)

// The geographic projection is read-only. Ownership stays with the primary
// asset, even when a finding is visible in several IPs or regions.
type mapFinding struct {
	ID, OwnerID, Kind, Value, Host, Severity string
	Service                                  string
	IPs                                      map[string]bool
}

type mapRelations struct {
	cdn      map[string]map[string]string
	byIP     map[string][]*mapFinding
	domains  map[string]map[string]string // IP -> name -> ledger ID
	services map[string]map[string]string
}

func addMapRelation(index map[string]map[string]string, ip, name, id string) {
	if ip == "" || name == "" {
		return
	}
	if index[ip] == nil {
		index[ip] = map[string]string{}
	}
	if index[ip][name] == "" {
		index[ip][name] = id
	}
}

// Prefer the IP links recorded with each finding. Use existing inventory
// relations only when no IP was recorded. Never perform DNS lookups here.
func loadMapRelations(db *gorm.DB, items []AssetCenterItem) (*mapRelations, error) {
	if !db.Migrator().HasTable(&database.SecurityFinding{}) || !db.Migrator().HasTable(&database.FindingAssetLink{}) {
		return nil, nil
	}
	type linkRow struct {
		ID, OwnerID, Kind, Value, Host, Severity, IP, Role string
		Direct, Edge                                       bool
		Port                                               int
	}
	var rows []linkRow
	err := db.Table("security_findings AS f").
		Select(`f.id, f.primary_asset_id AS owner_id, a.type AS kind, a.canonical_value AS value, f.host, f.port, f.severity, f.cdn_edge AS edge,
 l.role, l.direct, ip.canonical_value AS ip`).
		Joins("JOIN unified_assets AS a ON a.id = f.primary_asset_id AND a.archived_at IS NULL").
		Joins("LEFT JOIN finding_asset_links AS l ON l.finding_id = f.id").
		Joins("LEFT JOIN unified_assets AS ip ON ip.id = l.asset_id AND ip.type = ? AND ip.archived_at IS NULL", "ip").
		Where("f.status IN ?", []string{findings.StatusOpen, findings.StatusConfirmed, findings.StatusInProgress}).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	r := &mapRelations{cdn: map[string]map[string]string{}, byIP: map[string][]*mapFinding{}, domains: map[string]map[string]string{}, services: map[string]map[string]string{}}
	domains := map[string]AssetCenterItem{}
	for _, item := range items {
		if item.Type != "domain" {
			continue
		}
		name := normalizeAssetHost(item.Value)
		domains[name] = item
		for _, ip := range item.IPs {
			addMapRelation(r.domains, ip, name, item.AssetID)
		}
	}
	for _, item := range items {
		if item.Type != "endpoint" {
			continue
		}
		host := normalizeAssetHost(item.EndpointHost)
		ips := domains[host].IPs
		if net.ParseIP(host) != nil {
			ips = []string{host}
		}
		for _, ip := range ips {
			addMapRelation(r.services, ip, findings.ServiceValue(host, item.Port), item.AssetID)
		}
	}
	seen := map[string]*mapFinding{}
	recorded := map[string]bool{}
	for _, row := range rows {
		f := seen[row.ID]
		if f == nil {
			host := normalizeAssetHost(row.Host)
			if row.Kind == "domain" {
				host = normalizeAssetHost(row.Value)
			}
			f = &mapFinding{ID: row.ID, OwnerID: row.OwnerID, Kind: row.Kind, Value: row.Value, Host: host, Severity: findings.NormalizeSeverity(row.Severity), IPs: map[string]bool{}}
			if row.Kind == "service" {
				f.Service = row.Value
			} else if row.Kind == "url" {
				f.Service = findings.ServiceValue(host, row.Port)
			}
			seen[row.ID] = f
			if row.Kind == "ip" {
				f.IPs[row.Value] = true
			}
		}
		if row.Edge || row.Role == "cdn_edge_ip" || row.Role == "resolved_ip" || row.Role == "related_ip" {
			recorded[row.ID] = true
		}
		if row.IP == "" {
			continue
		}
		if row.Role == "cdn_edge_ip" || (row.Edge && !row.Direct) {
			if f.Host != "" && net.ParseIP(f.Host) == nil {
				addMapRelation(r.cdn, row.IP, f.Host, domains[f.Host].AssetID)
				addMapRelation(r.domains, row.IP, f.Host, domains[f.Host].AssetID)
			}
			continue
		}
		f.IPs[row.IP] = f.IPs[row.IP] || row.Direct
	}
	for _, f := range seen {
		if len(f.IPs) == 0 && !recorded[f.ID] {
			for _, ip := range domains[f.Host].IPs {
				f.IPs[ip] = false
			}
		}
		for ip := range f.IPs {
			if f.Host != "" && net.ParseIP(f.Host) == nil {
				addMapRelation(r.domains, ip, f.Host, domains[f.Host].AssetID)
			}
			if f.Service != "" {
				addMapRelation(r.services, ip, f.Service, "")
				if f.Kind == "service" {
					r.services[ip][f.Service] = f.OwnerID
				}
			}
			if f.Severity == "critical" || f.Severity == "high" || f.Severity == "medium" {
				r.byIP[ip] = append(r.byIP[ip], f)
			}
		}
	}
	return r, nil
}

type AssetMapRiskCounts struct {
	CriticalCount     int `json:"criticalCount"`
	HighCount         int `json:"highCount"`
	MediumCount       int `json:"mediumCount"`
	DirectCritical    int `json:"directCritical"`
	DirectHigh        int `json:"directHigh"`
	DirectMedium      int `json:"directMedium"`
	InheritedCritical int `json:"inheritedCritical"`
	InheritedHigh     int `json:"inheritedHigh"`
	InheritedMedium   int `json:"inheritedMedium"`
	DomainCount       int `json:"domainCount"`
	RiskAssetCount    int `json:"riskAssetCount"`
	ServiceCount      int `json:"serviceCount"`
	IPCount           int `json:"ipCount"`
}

// loadMapRelations interns one mapFinding per finding ID. All scopes and
// views use those same pointers, so repeated joins cannot multiply counts.
type mapRiskSet struct {
	findings          map[*mapFinding]bool
	owners            map[string]string
	domains, services map[string]bool
	ips               int
}

func (s *mapRiskSet) add(r *mapRelations, ip string) {
	if s.findings == nil {
		s.findings = map[*mapFinding]bool{}
		s.owners = map[string]string{}
		s.domains = map[string]bool{}
		s.services = map[string]bool{}
	}
	s.ips++
	for name := range r.domains[ip] {
		s.domains[name] = true
	}
	for name := range r.services[ip] {
		s.services[name] = true
	}
	for _, f := range r.byIP[ip] {
		s.findings[f] = s.findings[f] || f.IPs[ip]
		s.owners[f.OwnerID] = f.Kind
	}
}

func (s *mapRiskSet) counts() AssetMapRiskCounts {
	c := AssetMapRiskCounts{DomainCount: len(s.domains), ServiceCount: len(s.services), RiskAssetCount: len(s.owners), IPCount: s.ips}
	for f, direct := range s.findings {
		switch f.Severity {
		case "critical":
			c.CriticalCount++
			if direct {
				c.DirectCritical++
			} else {
				c.InheritedCritical++
			}
		case "high":
			c.HighCount++
			if direct {
				c.DirectHigh++
			} else {
				c.InheritedHigh++
			}
		case "medium":
			c.MediumCount++
			if direct {
				c.DirectMedium++
			} else {
				c.InheritedMedium++
			}
		}
	}
	return c
}

func (r *mapRelations) applyOverview(data *AssetMapOverviewData, items []AssetCenterItem) {
	groups := map[string]*mapRiskSet{}
	var all mapRiskSet
	for _, item := range items {
		if item.Type != "ip" {
			continue
		}
		var key string
		if loc, ok := parseAssetMapLocation(item.Location); ok {
			key = "p:" + loc.Province
		} else if country, ok := assetMapLocationCountry(item.Location); ok && isAssetMapPublicIP(item.Value) && !isAssetMapChinaCountry(country) {
			key = "c:" + country
		} else {
			continue
		}
		if groups[key] == nil {
			groups[key] = &mapRiskSet{}
		}
		groups[key].add(r, item.Value)
		all.add(r, item.Value)
	}
	for i := range data.Regions {
		row := &data.Regions[i]
		if group := groups["p:"+row.Province]; group != nil {
			row.AssetMapRiskCounts = group.counts()
		}
	}
	for i := range data.Countries {
		row := &data.Countries[i]
		if group := groups["c:"+row.Country]; group != nil {
			row.AssetMapRiskCounts = group.counts()
		}
	}
	counts := all.counts()
	data.TotalCritical, data.TotalHigh, data.TotalMedium = counts.CriticalCount, counts.HighCount, counts.MediumCount
	summary := AssetMapRiskAssetSummary{Total: counts.RiskAssetCount, Critical: counts.CriticalCount, High: counts.HighCount, Medium: counts.MediumCount}
	for _, kind := range all.owners {
		switch kind {
		case "ip":
			summary.IP++
		case "domain":
			summary.Domain++
		case "url":
			summary.URL++
		case "certificate":
			summary.Certificate++
		case "service":
			summary.Service++
		}
	}
	data.RiskAssets = summary
}

func (r *mapRelations) isEdge(ip, name string) bool {
	_, ok := r.cdn[ip][name]
	return ok
}

type mapAssetGroup struct {
	row      AssetMapAssetItem
	findings map[*mapFinding]bool
}

func (r *mapRelations) groupAssets(ips []AssetMapAssetItem, view string) ([]AssetMapAssetItem, AssetMapRiskCounts) {
	if view == "" {
		view = "ip"
	}
	var summary mapRiskSet
	groups := map[string]*mapAssetGroup{}
	for i := range ips {
		ip := &ips[i]
		summary.add(r, ip.Value)
		if view == "ip" {
			ip.Domains = make([]AssetMapDomain, 0, len(r.domains[ip.Value]))
			for name, id := range r.domains[ip.Value] {
				ip.Domains = append(ip.Domains, AssetMapDomain{Value: name, AssetID: id, CDN: r.isEdge(ip.Value, name)})
			}
			sort.Slice(ip.Domains, func(i, j int) bool { return ip.Domains[i].Value < ip.Domains[j].Value })
			byName := map[string]*AssetMapDomain{}
			for j := range ip.Domains {
				byName[ip.Domains[j].Value] = &ip.Domains[j]
			}
			for _, f := range r.byIP[ip.Value] {
				if d := byName[f.Host]; d != nil {
					d.RiskCount++
				}
			}
			continue
		}
		group := func(key, kind, value, id string) *mapAssetGroup {
			g := groups[key]
			if g == nil {
				g = &mapAssetGroup{row: AssetMapAssetItem{AssetID: id, AssetType: kind, Value: value}, findings: map[*mapFinding]bool{}}
				groups[key] = g
			}
			if n := len(g.row.IPs); n == 0 || g.row.IPs[n-1] != ip.Value {
				g.row.IPs = append(g.row.IPs, ip.Value)
			}
			return g
		}
		switch view {
		case "domain":
			for name, id := range r.domains[ip.Value] {
				g := group(name, view, name, id)
				g.row.CDN = g.row.CDN || r.isEdge(ip.Value, name)
			}
			for _, f := range r.byIP[ip.Value] {
				if g := groups[f.Host]; g != nil {
					g.findings[f] = true
				}
			}
		case "service":
			for name, id := range r.services[ip.Value] {
				group(name, view, name, id)
			}
			for _, f := range r.byIP[ip.Value] {
				if f.Service != "" {
					group(f.Service, view, f.Service, r.services[ip.Value][f.Service]).findings[f] = true
				}
			}
		case "risk":
			for _, f := range r.byIP[ip.Value] {
				group(f.OwnerID, f.Kind, f.Value, f.OwnerID).findings[f] = true
			}
		}
	}
	if view == "ip" {
		return ips, summary.counts()
	}
	rows := make([]AssetMapAssetItem, 0, len(groups))
	for _, g := range groups {
		c := (&mapRiskSet{findings: g.findings}).counts()
		g.row.CriticalCount, g.row.HighCount, g.row.MediumCount = c.CriticalCount, c.HighCount, c.MediumCount
		sort.Strings(g.row.IPs)
		rows = append(rows, g.row)
	}
	return rows, summary.counts()
}

func mapInventory(items []AssetCenterItem, since time.Time) ([]AssetCenterItem, *findingRiskIndex, *mapRelations, error) {
	db, err := database.GetDB()
	if err != nil {
		return nil, nil, nil, err
	}
	idx := loadFindingRiskIndexCached(db)
	items = appendSyntheticRiskIPs(items, idx)
	if !since.IsZero() {
		scoped := make([]AssetCenterItem, 0, len(items))
		for _, item := range items {
			if item.LastSeenAt.IsZero() || !item.LastSeenAt.Before(since) {
				scoped = append(scoped, item)
			}
		}
		items = scoped
	}
	relations, err := loadMapRelations(db, items)
	return items, idx, relations, err
}
