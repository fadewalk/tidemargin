// Package demo provides a deterministic, synthetic dataset for the UI. It is
// deliberately not a connector: no customer names, no internal hostnames, no
// copied code. Everything here can be regenerated from scratch.
package demo

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/fadewalk/tidemargin/internal/capacity"
	"github.com/fadewalk/tidemargin/internal/model"
)

var demoToday = time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)

type spec struct {
	id        string
	name      string
	domain    model.Domain
	typ       string
	org       model.Org
	owner     string
	total     float64
	allocated float64
	unit      string
	base      float64
	trend     float64 // percentage points per day
	amp       float64 // seasonal amplitude in percentage points
	seed      int
	tags      []string
	quality   string // "", "partial", "stale"
	stale     bool
}

var specs = []spec{
	{
		id: "payments-api", name: "payments-api", domain: model.DomainK8s, typ: "namespace",
		org:   model.Org{Group: "示例集团", Project: "支付", Env: "prod", Module: "payments-api"},
		owner: "交易平台组", total: 320, allocated: 300, unit: "vCPU",
		base: 78, trend: 0.33, amp: 2.4, seed: 3, tags: []string{"tier-0", "regulated", "k8s"},
	},
	{
		id: "risk-scoring", name: "risk-scoring", domain: model.DomainK8s, typ: "namespace",
		org:   model.Org{Group: "示例集团", Project: "风控", Env: "prod", Module: "risk-scoring"},
		owner: "风控平台组", total: 160, allocated: 120, unit: "vCPU",
		base: 34, trend: -0.02, amp: 1.6, seed: 5, tags: []string{"tier-1", "k8s"},
	},
	{
		id: "prod-payments-k8s", name: "prod-payments-k8s", domain: model.DomainK8s, typ: "cluster",
		org:   model.Org{Group: "示例集团", Project: "支付", Env: "prod", Module: "payments-cluster"},
		owner: "交易平台组", total: 900, allocated: 820, unit: "vCPU",
		base: 68, trend: 0.05, amp: 3.0, seed: 7, tags: []string{"tier-0", "cluster"},
	},
	{
		id: "data-platform-k8s", name: "data-platform-k8s", domain: model.DomainK8s, typ: "cluster",
		org:   model.Org{Group: "示例集团", Project: "数据平台", Env: "prod", Module: "data-platform"},
		owner: "数据平台组", total: 2400, allocated: 2300, unit: "vCPU",
		base: 72, trend: 0.35, amp: 4.0, seed: 11, tags: []string{"tier-1", "cluster", "spark"},
	},
	{
		id: "vm-pay-core-01", name: "vm-pay-core-01", domain: model.DomainVM, typ: "vm",
		org:   model.Org{Group: "示例集团", Project: "核心", Env: "prod", Module: "core-ledger"},
		owner: "基础架构组", total: 64, allocated: 62, unit: "vCPU",
		base: 84, trend: 0.15, amp: 1.2, seed: 13, tags: []string{"tier-0", "vmware"},
	},
	{
		id: "vm-risk-batch-03", name: "vm-risk-batch-03", domain: model.DomainVM, typ: "vm",
		org:   model.Org{Group: "示例集团", Project: "风控", Env: "prod", Module: "risk-batch"},
		owner: "风控平台组", total: 96, allocated: 80, unit: "vCPU",
		base: 28, trend: 0.02, amp: 1.8, seed: 17, tags: []string{"tier-2", "batch"},
	},
	{
		id: "mysql-payments-core", name: "mysql-payments-core", domain: model.DomainMySQL, typ: "cluster",
		org:   model.Org{Group: "示例集团", Project: "支付", Env: "prod", Module: "payments-db"},
		owner: "数据库组", total: 4000, allocated: 3800, unit: "GB",
		base: 82, trend: 0.12, amp: 1.5, seed: 19, tags: []string{"tier-0", "mysql", "regulated"},
	},
	{
		id: "mysql-risk-ledger", name: "mysql-risk-ledger", domain: model.DomainMySQL, typ: "cluster",
		org:   model.Org{Group: "示例集团", Project: "风控", Env: "prod", Module: "risk-db"},
		owner: "数据治理组", total: 2000, allocated: 1500, unit: "GB",
		base: 33, trend: 0.03, amp: 1.2, seed: 23, tags: []string{"tier-1", "mysql"},
	},
	{
		id: "redis-payments-cache", name: "redis-payments-cache", domain: model.DomainRedis, typ: "instance",
		org:   model.Org{Group: "示例集团", Project: "支付", Env: "prod", Module: "payments-cache"},
		owner: "交易平台组", total: 512, allocated: 500, unit: "GB",
		base: 80, trend: 0.45, amp: 3.5, seed: 29, tags: []string{"tier-0", "redis", "regulated"},
	},
	{
		id: "redis-risk-session", name: "redis-risk-session", domain: model.DomainRedis, typ: "instance",
		org:   model.Org{Group: "示例集团", Project: "风控", Env: "prod", Module: "risk-session"},
		owner: "风控平台组", total: 256, allocated: 200, unit: "GB",
		base: 22, trend: 0.02, amp: 1.5, seed: 31, tags: []string{"tier-2", "redis"},
	},
	{
		id: "ceph-prod-rbd", name: "ceph-prod-rbd", domain: model.DomainCeph, typ: "pool",
		org:   model.Org{Group: "示例集团", Project: "数据平台", Env: "prod", Module: "ceph-rbd"},
		owner: "数据平台组", total: 1200, allocated: 1100, unit: "TB",
		base: 66, trend: 0.03, amp: 2.0, seed: 37, tags: []string{"tier-1", "ceph", "rbd"},
	},
	{
		id: "ceph-prod-cephfs", name: "ceph-prod-cephfs", domain: model.DomainCeph, typ: "pool",
		org:   model.Org{Group: "示例集团", Project: "数据平台", Env: "prod", Module: "cephfs"},
		owner: "数据平台组", total: 600, allocated: 580, unit: "TB",
		base: 79, trend: 0.30, amp: 2.8, seed: 41, tags: []string{"tier-1", "ceph", "cephfs"},
	},
	{
		id: "payments-worker", name: "payments-worker", domain: model.DomainK8s, typ: "namespace",
		org:   model.Org{Group: "示例集团", Project: "支付", Env: "prod", Module: "payments-worker"},
		owner: "交易平台组", total: 200, allocated: 190, unit: "vCPU",
		base: 55, trend: 0.04, amp: 2.0, seed: 43, tags: []string{"tier-1", "k8s"}, quality: "partial",
	},
	{
		id: "legacy-report-vm", name: "legacy-report-vm", domain: model.DomainVM, typ: "vm",
		org:   model.Org{Group: "示例集团", Project: "报表", Env: "legacy", Module: "report-vm"},
		owner: "基础架构组", total: 32, allocated: 32, unit: "vCPU",
		stale: true, tags: []string{"legacy", "unowned"},
	},
}

var (
	once      sync.Once
	resources []model.Resource
	resByID   map[string]model.Resource
	reviews   []model.Review
)

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func pctSeries(base, trend, amp float64, seed, days int) []model.Point {
	out := make([]model.Point, 0, days)
	start := demoToday.AddDate(0, 0, -days+1)
	for i := 0; i < days; i++ {
		noise := math.Sin(float64(i*7+seed))*amp*0.35 + math.Sin(float64(i*13+seed*3))*amp*0.2
		v := base + trend*float64(i) + amp*math.Sin(float64(i+seed)/3.2) + noise
		if v < 1 {
			v = 1
		}
		out = append(out, model.Point{
			Date: start.AddDate(0, 0, i).Format("2006-01-02"),
			P95:  round1(v),
			Max:  round1(v * 1.09),
		})
	}
	return out
}

func forecastSeries(last, trend float64, days int) []model.Point {
	out := make([]model.Point, 0, days)
	start := demoToday.AddDate(0, 0, 1)
	for i := 1; i <= days; i++ {
		v := last + trend*float64(i)
		if v > 110 {
			v = 110
		}
		out = append(out, model.Point{
			Date: start.AddDate(0, 0, i-1).Format("2006-01-02"),
			P95:  round1(v),
			Max:  round1(v * 1.06),
		})
	}
	return out
}

func queryFor(s spec) string {
	switch s.domain {
	case model.DomainK8s:
		if s.typ == "cluster" {
			return fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{cluster=%q}[5m])) / sum(kube_node_status_allocatable{cluster=%q,resource="cpu"}) * 100`, s.name, s.name)
		}
		return fmt.Sprintf(`sum(rate(container_cpu_usage_seconds_total{cluster=%q,namespace=%q}[5m])) / sum(kube_pod_container_resource_requests{cluster=%q,namespace=%q,resource="cpu"}) * 100`, s.name, s.name, s.name, s.name)
	case model.DomainVM:
		return fmt.Sprintf(`100 - avg(rate(node_cpu_seconds_total{mode="idle",instance=%q}[5m])) * 100`, s.name)
	case model.DomainRedis:
		return fmt.Sprintf(`redis_memory_used_bytes{instance=%q} / redis_memory_max_bytes{instance=%q} * 100`, s.name, s.name)
	case model.DomainMySQL:
		return fmt.Sprintf(`mysql_global_status_innodb_page_data_read / mysql_global_variables_innodb_buffer_pool_size * 100 /* %s */`, s.name)
	case model.DomainCeph:
		return fmt.Sprintf(`ceph_pool_bytes_used{pool=%q} / ceph_pool_stored_raw{pool=%q} * 100`, s.name, s.name)
	}
	return ""
}

func buildResource(s spec) model.Resource {
	threshold := model.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30}
	quality := s.quality
	if quality == "" {
		quality = "good"
	}
	samples, expected := 720, 720
	if quality == "partial" {
		samples = 610
	}
	if quality == "stale" {
		samples = 96
	}

	var series []model.Point
	var forecast []model.Point
	var levelPct, used, growth float64
	if !s.stale {
		series = pctSeries(s.base, s.trend, s.amp, s.seed, 30)
		levelPct = series[len(series)-1].P95
		used = round1(s.total * levelPct / 100)
		growth = round1(s.total*s.trend/100*10) / 10
		forecast = forecastSeries(levelPct, s.trend, 14)
	}

	r := model.Resource{
		ID:           s.id,
		Name:         s.name,
		Domain:       s.domain,
		Type:         s.typ,
		Org:          s.org,
		Owner:        s.owner,
		Total:        s.total,
		Allocated:    s.allocated,
		Used:         used,
		Unit:         s.unit,
		SourceID:     "demo",
		SourceKind:   "synthetic",
		WaterLevel:   levelPct,
		GrowthPerDay: growth,
		SafetyMargin: 0.9,
		DataQuality:  quality,
		Tags:         s.tags,
		Series:       series,
		Forecast:     forecast,
		Threshold:    threshold,
		Evidence: model.Evidence{
			Query:      queryFor(s),
			Window:     "30d",
			Step:       "1h",
			ComputedAt: demoToday.Add(6 * time.Hour).Format(time.RFC3339),
			Samples:    samples,
			Expected:   expected,
		},
	}
	if s.stale {
		r.Level = model.LevelUnknown
		r.WaterLevel = 0
		r.HeadroomDays = 0
		r.UpdatedAt = demoToday.AddDate(0, 0, -4).Format(time.RFC3339)
		r.Evidence.Samples = 96
	} else {
		r.Level = capacity.Classify(levelPct, threshold)
		r.GrowthTrend = capacity.Trend(s.trend)
		r.HeadroomDays = capacity.HeadroomDaysWithMargin(s.total, used, growth, 0.9)
		r.UpdatedAt = demoToday.Add(6 * time.Hour).Format(time.RFC3339)
	}
	return r
}

func load() {
	for _, s := range specs {
		r := buildResource(s)
		resources = append(resources, r)
		resByID[r.ID] = r
	}
	reviews = buildReviews()
}

func initData() {
	once.Do(func() {
		resByID = map[string]model.Resource{}
		load()
	})
}

// Resources returns a copy of the demo resource list.
func Resources() []model.Resource {
	initData()
	out := make([]model.Resource, len(resources))
	copy(out, resources)
	return out
}

// Resource returns one resource by id.
func Resource(id string) (model.Resource, bool) {
	initData()
	r, ok := resByID[id]
	return r, ok
}

// Reviews returns all demo reviews, newest first.
func Reviews() []model.Review {
	initData()
	out := make([]model.Review, len(reviews))
	copy(out, reviews)
	return out
}

// Review returns one review by id.
func Review(id string) (model.Review, bool) {
	initData()
	for _, r := range reviews {
		if r.ID == id {
			return r, true
		}
	}
	return model.Review{}, false
}

// OverviewData computes the landing-page payload from the demo resources.
// OverviewFor computes the landing-page payload from any resource set. It is
// shared by the demo provider and the live multi-source collector.
func OverviewFor(resources []model.Resource, reviews []model.Review) model.Overview {
	domains := map[model.Domain]struct{}{}
	kpi := model.KPIs{Resources: len(resources)}
	var headrooms []int
	var qualityGood, highCount int
	var cpuTotal, cpuUsed, storageTotalGB, storageUsedGB float64

	cells := make([]model.HeatmapCell, 0, len(resources))
	risks := make([]model.Resource, 0)
	reclaim := make([]model.Resource, 0)

	for _, r := range resources {
		domains[r.Domain] = struct{}{}
		cells = append(cells, model.HeatmapCell{
			Group: r.Org.Group, Module: r.Org.Module, Level: r.Level,
			WaterLevel: r.WaterLevel, ResourceID: r.ID, Domain: r.Domain,
		})
		if r.DataQuality == "good" {
			qualityGood++
		}
		switch r.Unit {
		case "vCPU":
			cpuTotal += r.Total
			cpuUsed += r.Used
		case "GB":
			storageTotalGB += r.Total
			storageUsedGB += r.Used
		case "TB":
			storageTotalGB += r.Total * 1024
			storageUsedGB += r.Used * 1024
		}
		switch r.Level {
		case model.LevelHigh:
			highCount++
			risks = append(risks, r)
		case model.LevelLow:
			if capacity.Reclaimable(r) > 0 {
				reclaim = append(reclaim, r)
			}
		}
		// Only rising resources can run out. Including flat ones would push
		// their 365-day cap into the P25 and make the fleet look safer than it is.
		if r.Level != model.LevelUnknown && r.GrowthTrend == model.TrendRising {
			headrooms = append(headrooms, r.HeadroomDays)
		}
	}

	sort.Slice(risks, func(i, j int) bool { return risks[i].HeadroomDays < risks[j].HeadroomDays })
	sort.Slice(reclaim, func(i, j int) bool {
		return capacity.Reclaimable(reclaim[i]) > capacity.Reclaimable(reclaim[j])
	})
	if len(risks) > 6 {
		risks = risks[:6]
	}

	sort.Ints(headrooms)
	p25 := 0
	if len(headrooms) > 0 {
		p25 = headrooms[len(headrooms)/4]
	}

	kpi.Domains = len(domains)
	kpi.AtRisk = highCount
	kpi.ReclaimableCount = len(reclaim)
	kpi.HeadroomP25 = p25
	kpi.DataQuality = round1(float64(qualityGood) / float64(len(resources)) * 100)
	kpi.CPUTotal = round1(cpuTotal)
	kpi.CPUUsed = round1(cpuUsed)
	kpi.StorageTotalTB = round1(storageTotalGB / 1024)
	kpi.StorageUsedTB = round1(storageUsedGB / 1024)

	pending := make([]model.Review, 0)
	for _, rv := range reviews {
		if rv.Status == "pending" {
			pending = append(pending, rv)
		}
	}
	kpi.PendingReviews = len(pending)

	return model.Overview{
		KPIs:           kpi,
		Heatmap:        cells,
		TopRisks:       risks,
		PendingReviews: pending,
		Reclaim:        reclaim,
	}
}

// OverviewData returns the overview for the built-in demo dataset.
func OverviewData() model.Overview {
	initData()
	return OverviewFor(resources, reviews)
}

// ReportData returns the weekly capacity review document for the demo.
func ReportData() model.Report {
	initData()
	return ReportFor(resources, reviews)
}

func mustResources(ids ...string) []model.Resource {
	out := make([]model.Resource, 0, len(ids))
	for _, id := range ids {
		if r, ok := resByID[id]; ok {
			out = append(out, r)
		}
	}
	return out
}

func buildReviews() []model.Review {
	return []model.Review{
		{
			ID: "R-1042", Title: "payments-api 扩容 40 个 Pod", Status: "pending",
			Owner: "交易平台组", Reviewer: "架构评审组", CreatedAt: "2026-12-12T09:20:00Z", DueDate: "2026-12-14",
			Summary: "支付接口命名空间连续 7 天高于 80% 水位，按当前增速 7 天后触及 90% 可用上限；建议扩容 40 个 Pod，并在扩容后复核 P95。",
			Action:  "scale_up", ResourceIDs: []string{"payments-api", "prod-payments-k8s"},
			Resources: mustResources("payments-api", "prod-payments-k8s"),
			Impact:    model.Impact{CostDelta: "+¥3.2k/月", RiskDelta: "高 → 中", LeadTime: "2 天", Confidence: "86%"},
			Evidence: []model.Evidence{
				resByID["payments-api"].Evidence,
				resByID["prod-payments-k8s"].Evidence,
			},
			Timeline: []model.TimelineEvent{
				{At: "2026-12-12 09:20", Actor: "交易平台组", Event: "创建评审，关联 30 天 P95 证据"},
				{At: "2026-12-12 10:05", Actor: "系统", Event: "数据质量校验通过（720/720 样本）"},
				{At: "2026-12-13 08:40", Actor: "架构评审组", Event: "待审批"},
			},
		},
		{
			ID: "R-1041", Title: "risk-scoring 缩容 30%", Status: "approved",
			Owner: "风控平台组", Reviewer: "架构评审组", CreatedAt: "2026-12-10T14:10:00Z", DueDate: "2026-12-15",
			Summary: "风控评分连续 21 天低于 40% 水位，P95 稳定在 33% 左右；建议缩容 30%，保留 1.3 倍峰值缓冲。",
			Action:  "reclaim", ResourceIDs: []string{"risk-scoring"},
			Resources: mustResources("risk-scoring"),
			Impact:    model.Impact{CostDelta: "-¥1.8k/月", RiskDelta: "低", LeadTime: "1 天", Confidence: "91%"},
			Evidence:  []model.Evidence{resByID["risk-scoring"].Evidence},
			Timeline: []model.TimelineEvent{
				{At: "2026-12-10 14:10", Actor: "风控平台组", Event: "创建评审"},
				{At: "2026-12-11 11:30", Actor: "架构评审组", Event: "批准，要求缩容后观察 48 小时"},
			},
		},
		{
			ID: "R-1040", Title: "mysql-payments-core 磁盘扩容 2TB", Status: "pending",
			Owner: "数据库组", Reviewer: "架构评审组", CreatedAt: "2026-12-11T16:45:00Z", DueDate: "2026-12-14",
			Summary: "支付核心库磁盘水位 85.5%，日均增长 4.8GB，预计 15 天触及 90% 上限；建议扩容 2TB，并同步清理 90 天前的 binlog。",
			Action:  "scale_up", ResourceIDs: []string{"mysql-payments-core"},
			Resources: mustResources("mysql-payments-core"),
			Impact:    model.Impact{CostDelta: "+¥1.1k/月", RiskDelta: "中 → 低", LeadTime: "1 天", Confidence: "94%"},
			Evidence:  []model.Evidence{resByID["mysql-payments-core"].Evidence},
			Timeline: []model.TimelineEvent{
				{At: "2026-12-11 16:45", Actor: "数据库组", Event: "创建评审"},
				{At: "2026-12-12 09:00", Actor: "系统", Event: "检测到 binlog 占用 380GB，已附清理建议"},
			},
		},
		{
			ID: "R-1039", Title: "redis-risk-session 迁移至新集群", Status: "draft",
			Owner: "风控平台组", Reviewer: "架构评审组", CreatedAt: "2026-12-09T10:00:00Z", DueDate: "2026-12-20",
			Summary: "会话集群水位仅 22.6%，但所在物理机已过保；建议迁移至新集群，迁移窗口 5 天。",
			Action:  "migrate", ResourceIDs: []string{"redis-risk-session"},
			Resources: mustResources("redis-risk-session"),
			Impact:    model.Impact{CostDelta: "+¥0.4k/月", RiskDelta: "低 → 低", LeadTime: "5 天", Confidence: "72%"},
			Evidence:  []model.Evidence{resByID["redis-risk-session"].Evidence},
			Timeline: []model.TimelineEvent{
				{At: "2026-12-09 10:00", Actor: "风控平台组", Event: "保存草稿"},
			},
		},
		{
			ID: "R-1038", Title: "ceph-prod-rbd 回收 200TB", Status: "rejected",
			Owner: "数据平台组", Reviewer: "架构评审组", CreatedAt: "2026-12-05T09:30:00Z", DueDate: "2026-12-08",
			Summary: "RBD 池水位 66.9%，拟回收 200TB 给新业务；但过去 30 天有 3 次突发写入尖峰，证据不足，评审拒绝。",
			Action:  "reclaim", ResourceIDs: []string{"ceph-prod-rbd"},
			Resources: mustResources("ceph-prod-rbd"),
			Impact:    model.Impact{CostDelta: "-¥6.0k/月", RiskDelta: "高", LeadTime: "7 天", Confidence: "54%"},
			Evidence:  []model.Evidence{resByID["ceph-prod-rbd"].Evidence},
			Timeline: []model.TimelineEvent{
				{At: "2026-12-05 09:30", Actor: "数据平台组", Event: "创建评审"},
				{At: "2026-12-06 15:20", Actor: "架构评审组", Event: "拒绝：尖峰样本被 P99 截断，需补 max 证据"},
			},
		},
		{
			ID: "R-1037", Title: "data-platform-k8s 新增 6 个节点", Status: "executed",
			Owner: "数据平台组", Reviewer: "架构评审组", CreatedAt: "2026-11-28T11:00:00Z", DueDate: "2026-12-12",
			Summary: "数据平台集群水位 82.2%，按 Spark 任务增长趋势预计 22 天后触及上限；已新增 6 个节点并完成调度验证。",
			Action:  "scale_up", ResourceIDs: []string{"data-platform-k8s"},
			Resources: mustResources("data-platform-k8s"),
			Impact:    model.Impact{CostDelta: "+¥8.4k/月", RiskDelta: "高 → 低", LeadTime: "14 天", Confidence: "88%"},
			Evidence:  []model.Evidence{resByID["data-platform-k8s"].Evidence},
			Timeline: []model.TimelineEvent{
				{At: "2026-11-28 11:00", Actor: "数据平台组", Event: "创建评审"},
				{At: "2026-11-29 10:00", Actor: "架构评审组", Event: "批准"},
				{At: "2026-12-12 18:00", Actor: "系统", Event: "执行完成，水位回落至 70.1%"},
			},
		},
	}
}

// ReportFor builds the weekly review from the current resource set. It is
// deliberately generated, not hand-written: a report that drifts from the
// numbers is worse than no report.
func ReportFor(resources []model.Resource, reviews []model.Review) model.Report {
	return ReportForAt(resources, reviews, time.Now())
}

// ReportForAt builds the same report for a specific instant. The report is
// generated, not stored, so its week boundary must follow the caller's clock.
func ReportForAt(resources []model.Resource, reviews []model.Review, now time.Time) model.Report {
	risks := make([]model.Resource, 0)
	decisions := make([]model.Review, 0)
	var highCount, lowHeadroom, pending, approved int
	var reclaimCount int
	var reclaimCPU, reclaimGB float64
	var good, partial, stale, valid int
	var qualityNotes []string
	var trailingPartial bool
	decisionItems := make([]model.Review, 0)

	for _, r := range resources {
		switch r.Level {
		case model.LevelHigh:
			highCount++
			risks = append(risks, r)
		case model.LevelLow:
			if q := capacity.Reclaimable(r); q > 0 {
				reclaimCount++
				switch r.Unit {
				case "vCPU":
					reclaimCPU += q
				case "GB":
					reclaimGB += q
				case "TB":
					reclaimGB += q * 1024
				}
			}
		}
		if r.Level != model.LevelUnknown {
			valid++
		}
		if r.Level != model.LevelUnknown && r.GrowthTrend == model.TrendRising && r.HeadroomDays < 7 {
			lowHeadroom++
		}
		if len(r.Series) > 0 && r.Series[len(r.Series)-1].Partial {
			trailingPartial = true
		}
		switch r.DataQuality {
		case "good":
			good++
		case "partial":
			partial++
			qualityNotes = append(qualityNotes, r.Name+" 覆盖率偏低，结论置信度中等")
		default:
			stale++
			qualityNotes = append(qualityNotes, r.Name+" 无有效样本，不参与水位判定")
		}
	}
	for _, rv := range reviews {
		switch rv.Status {
		case "pending":
			pending++
			decisions = append(decisions, rv)
			decisionItems = append(decisionItems, rv)
		case "approved":
			approved++
			decisions = append(decisions, rv)
		}
	}

	sort.Slice(risks, func(i, j int) bool { return risks[i].HeadroomDays < risks[j].HeadroomDays })
	sort.Slice(decisions, func(i, j int) bool { return decisions[i].CreatedAt > decisions[j].CreatedAt })

	conclusions := make([]string, 0, 4)
	if len(risks) == 0 {
		conclusions = append(conclusions, "本周没有资源进入高水位；继续观察增长最快的三个资源。")
	} else {
		for i, r := range risks {
			if i == 3 {
				break
			}
			conclusions = append(conclusions, fmt.Sprintf("%s：水位 %.1f%%，%s，负责人 %s。", r.Name, r.WaterLevel, headroomPhrase(r), r.Owner))
		}
	}
	if stale > 0 || partial > 0 {
		conclusions = append(conclusions, fmt.Sprintf("数据质量：%d 个完整、%d 个部分、%d 个 stale；stale 资源不进入本周结论。", good, partial, stale))
	}
	if trailingPartial {
		conclusions = append(conclusions, "当日数据尚未完整，增速与余量按最近一个完整日拟合，避免半日样本把趋势算平。")
	}

	pendingItems := make([]string, 0, len(decisionItems))
	for _, rv := range decisionItems {
		pendingItems = append(pendingItems, fmt.Sprintf("%s %s：%s，影响 %s。", rv.ID, rv.Title, rv.Status, rv.Impact.CostDelta))
	}

	reclaimItems := make([]string, 0, 3)
	for _, r := range resources {
		if r.Level != model.LevelLow {
			continue
		}
		if q := capacity.Reclaimable(r); q > 0 {
			reclaimItems = append(reclaimItems, fmt.Sprintf("%s：分配 %s %s，P95 使用 %s %s，可回收约 %s %s。", r.Name, formatNum(r.Allocated), r.Unit, formatNum(r.Used), r.Unit, formatNum(q), r.Unit))
		}
		if len(reclaimItems) == 3 {
			break
		}
	}
	if len(reclaimItems) == 0 {
		reclaimItems = append(reclaimItems, "没有低水位资源满足回收条件。")
	}

	if len(qualityNotes) == 0 {
		qualityNotes = append(qualityNotes, "所有资源样本完整，数据质量良好。")
	}

	weekday := int(now.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	weekStart := now.AddDate(0, 0, -(weekday - 1))
	weekEnd := weekStart.AddDate(0, 0, 6)
	isoYear, isoWeek := now.ISOWeek()
	reclaimText := "暂无可回收容量"
	switch {
	case reclaimGB > 0 && reclaimCPU > 0:
		reclaimText = fmt.Sprintf("约 %.0f GB 存储与 %.0f vCPU", reclaimGB, reclaimCPU)
	case reclaimGB > 0:
		reclaimText = fmt.Sprintf("约 %.0f GB 存储", reclaimGB)
	case reclaimCPU > 0:
		reclaimText = fmt.Sprintf("约 %.0f vCPU", reclaimCPU)
	}

	coverage := 0.0
	if len(resources) > 0 {
		coverage = round1(float64(valid) / float64(len(resources)) * 100)
	}
	incomplete := valid == 0 || (len(resources) > 0 && float64(valid)/float64(len(resources)) < 0.7)
	summary := fmt.Sprintf("本周 %d 个资源处于高水位，其中 %d 个余量不足 7 天；%d 个资源可回收，%s。待决策 %d 项，已批准 %d 项。",
		highCount, lowHeadroom, reclaimCount, reclaimText, pending, approved)
	if incomplete {
		summary = fmt.Sprintf("⚠ 数据覆盖不足（%d/%d 个资源有有效水位），本期结论不可直接用于决策。%s", valid, len(resources), summary)
		conclusions = append([]string{fmt.Sprintf("数据覆盖不足：%d/%d 个资源有有效水位，先修复数据源再评审。", valid, len(resources))}, conclusions...)
	}

	return model.Report{
		ID:          fmt.Sprintf("WR-%d-W%02d", isoYear, isoWeek),
		Title:       fmt.Sprintf("容量周报 · %d-W%02d", isoYear, isoWeek),
		Period:      fmt.Sprintf("%s — %s", weekStart.Format("2006-01-02"), weekEnd.Format("2006-01-02")),
		GeneratedAt: now.UTC().Format(time.RFC3339),
		Summary:     summary,
		Sections:    reportSections(conclusions, pendingItems, reclaimItems, qualityNotes),
		Risks:       risks,
		Decisions:   decisions,
		Coverage:    coverage,
		Incomplete:  incomplete,
	}
}

func reportSections(conclusions, pendingItems, reclaimItems, qualityNotes []string) []model.ReportSection {
	sections := []model.ReportSection{{Title: "本周结论", Items: conclusions}}
	if len(pendingItems) > 0 {
		sections = append(sections, model.ReportSection{Title: "待决策", Items: pendingItems})
	}
	return append(sections,
		model.ReportSection{Title: "可以回收", Items: reclaimItems},
		model.ReportSection{Title: "数据质量", Items: qualityNotes},
	)
}

// headroomPhrase turns a resource into the one sentence a report reader needs.
// A capped 365 is replaced with the truth: it is not growing.
func headroomPhrase(r model.Resource) string {
	switch r.GrowthTrend {
	case model.TrendFlat:
		return fmt.Sprintf("近期没有明显增长，余量充足（当前 %.1f%%）", r.WaterLevel)
	case model.TrendFalling:
		return fmt.Sprintf("水位在回落，暂不需要扩容（当前 %.1f%%）", r.WaterLevel)
	default:
		if r.HeadroomDays >= capacity.MaxHeadroomDays {
			return "可观测数据不足两个完整日，暂不给出余量天数"
		}
		return fmt.Sprintf("按当前增速余量 %d 天", r.HeadroomDays)
	}
}

func formatNum(v float64) string {
	if v >= 100 {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}

// Provider is the built-in synthetic dataset.
type Provider struct{}

func (Provider) Snapshot(ctx context.Context) model.Dataset {
	return model.Dataset{
		Resources: Resources(),
		Reviews:   Reviews(),
		Report:    ReportData(),
		Sources: []model.DataSource{{
			ID: "demo", Name: "内置示例数据", Kind: "synthetic", Role: "inventory",
			Status: "ok", Resources: len(Resources()),
			LastSync: demoToday.Add(6 * time.Hour).Format(time.RFC3339),
			Note:     "确定性合成数据，仅用于演示；不包含任何真实组织或个人信息。",
		}},
		Mode: "demo",
	}
}
