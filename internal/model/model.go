// Package model defines the core vocabulary of TideMargin.
//
// The domain is intentionally small: a Resource has a capacity, an allocation
// and a measured usage; a water level turns those numbers into a decision; a
// Review turns a decision into something a human can approve and audit.
package model

import "context"

// Level is the water-line classification of a resource.
type Level string

const (
	LevelLow     Level = "low"
	LevelNormal  Level = "normal"
	LevelHigh    Level = "high"
	LevelUnknown Level = "unknown"
)

// Domain is the infrastructure domain a resource belongs to.
type Domain string

const (
	DomainK8s   Domain = "k8s"
	DomainVM    Domain = "vm"
	DomainRedis Domain = "redis"
	DomainMySQL Domain = "mysql"
	DomainCeph  Domain = "ceph"
)

// Org is the ownership dimension. Capacity without ownership is only a chart.
type Org struct {
	Group   string `json:"group"`
	Project string `json:"project"`
	Env     string `json:"env"`
	Module  string `json:"module"`
}

// Point is one aggregated day of a metric.
//
// Partial marks a bucket that does not cover a full day yet (usually today).
// It is still the best current water level, but it must not be used to fit a
// trend: a half day of samples almost always reads lower than a full day and
// would turn a rising resource into a flat or falling one.
type Point struct {
	Date    string  `json:"date"`
	P95     float64 `json:"p95"`
	Max     float64 `json:"max"`
	Partial bool    `json:"partial,omitempty"`
}

// Growth trend labels. They exist because "365 天" is a cap, not a forecast:
// calling a flat resource "365 days of headroom" is fake precision.
const (
	TrendRising  = "rising"
	TrendFlat    = "flat"
	TrendFalling = "falling"
)

// Threshold is a policy, not a constant in code.
type Threshold struct {
	Low                float64 `json:"low"`
	High               float64 `json:"high"`
	TargetHeadroomDays int     `json:"targetHeadroomDays"`
}

// Evidence makes a conclusion reviewable. Every water level links back to the
// query, window and sample coverage that produced it.
type Evidence struct {
	Query      string `json:"query"`
	Window     string `json:"window"`
	Step       string `json:"step"`
	ComputedAt string `json:"computedAt"`
	Samples    int    `json:"samples"`
	Expected   int    `json:"expected"`
}

// Resource is a capacity-bearing object: a cluster, namespace, VM, Redis
// instance, MySQL cluster or Ceph pool.
type Resource struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Domain       Domain    `json:"domain"`
	Type         string    `json:"type"`
	Org          Org       `json:"org"`
	Owner        string    `json:"owner"`
	Total        float64   `json:"total"`
	Allocated    float64   `json:"allocated"`
	Used         float64   `json:"used"`
	Unit         string    `json:"unit"`
	WaterLevel   float64   `json:"waterLevel"`
	Level        Level     `json:"level"`
	HeadroomDays int       `json:"headroomDays"`
	GrowthPerDay float64   `json:"growthPerDay"`
	GrowthTrend  string    `json:"growthTrend"`  // rising | flat | falling | "" when unknown
	SafetyMargin float64   `json:"safetyMargin"` // fraction of nameplate treated as usable; 0 means default
	DataQuality  string    `json:"dataQuality"`  // good | partial | stale | unknown
	UpdatedAt    string    `json:"updatedAt"`
	SourceID     string    `json:"sourceId"`
	SourceKind   string    `json:"sourceKind"`
	Tags         []string  `json:"tags"`
	Series       []Point   `json:"series"`
	Forecast     []Point   `json:"forecast"`
	Threshold    Threshold `json:"threshold"`
	Evidence     Evidence  `json:"evidence"`
}

// ResourceSnapshot is one daily aggregation of a resource. It exists so a
// capacity conclusion can be compared with yesterday's conclusion without
// replaying a 30-day Prometheus query, and so history survives a source
// outage. One row per resource per day; the collector upserts.
type ResourceSnapshot struct {
	ResourceID   string  `json:"resourceId"`
	Date         string  `json:"date"`
	P95          float64 `json:"p95"`
	Max          float64 `json:"max"`
	Used         float64 `json:"used"`
	Total        float64 `json:"total"`
	Allocated    float64 `json:"allocated"`
	WaterLevel   float64 `json:"waterLevel"`
	Level        Level   `json:"level"`
	HeadroomDays int     `json:"headroomDays"`
	DataQuality  string  `json:"dataQuality"`
	RecordedAt   string  `json:"recordedAt"`
}

// SnapshotHistory is the bounded read model for the resource detail page.
type SnapshotHistory struct {
	ResourceID    string             `json:"resourceId"`
	RetentionDays int                `json:"retentionDays"`
	Count         int                `json:"count"`
	FirstDate     string             `json:"firstDate"`
	LastDate      string             `json:"lastDate"`
	PartialDate   string             `json:"partialDate,omitempty"` // the date still accumulating, if any
	Points        []ResourceSnapshot `json:"points"`
}

// TaskRun is one execution of an operational job. The scheduler and the manual
// "run now" button write the same rows, so an audit never has to guess whether a
// snapshot came from a cron or a human.
type TaskRun struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Trigger    string `json:"trigger"`
	Status     string `json:"status"`
	StartedAt  string `json:"startedAt"`
	FinishedAt string `json:"finishedAt,omitempty"`
	DurationMs int64  `json:"durationMs"`
	Resources  int    `json:"resources"`
	Message    string `json:"message,omitempty"`
}

// ReportArchive is the immutable-ish copy of a weekly report as it was
// generated and delivered. The archive is what makes a weekly review auditable
// after the data source has moved on.
type ReportArchive struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Period          string `json:"period"`
	GeneratedAt     string `json:"generatedAt"`
	Summary         string `json:"summary"`
	Markdown        string `json:"markdown,omitempty"`
	HTML            string `json:"html,omitempty"`
	DeliveryStatus  string `json:"deliveryStatus"`
	DeliveryMessage string `json:"deliveryMessage,omitempty"`
}

// ReportArchiveMeta is the list projection without the full document body.
type ReportArchiveMeta struct {
	ID              string `json:"id"`
	Title           string `json:"title"`
	Period          string `json:"period"`
	GeneratedAt     string `json:"generatedAt"`
	Summary         string `json:"summary"`
	DeliveryStatus  string `json:"deliveryStatus"`
	DeliveryMessage string `json:"deliveryMessage,omitempty"`
}

// Impact is the decision delta a review proposes.
type Impact struct {
	CostDelta  string `json:"costDelta"`
	RiskDelta  string `json:"riskDelta"`
	LeadTime   string `json:"leadTime"`
	Confidence string `json:"confidence"`
}

// TimelineEvent is one step in a review's audit trail.
type TimelineEvent struct {
	At    string `json:"at"`
	Actor string `json:"actor"`
	Event string `json:"event"`
}

// Review is the core artifact of TideMargin: a capacity change proposal with
// evidence, impact, ownership and an approval trail.
type Review struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Status      string          `json:"status"` // draft | pending | approved | rejected | executed
	Owner       string          `json:"owner"`
	Reviewer    string          `json:"reviewer"`
	CreatedAt   string          `json:"createdAt"`
	DueDate     string          `json:"dueDate"`
	UpdatedAt   string          `json:"updatedAt,omitempty"`
	Summary     string          `json:"summary"`
	Action      string          `json:"action"` // scale_up | reclaim | migrate | observe
	ResourceIDs []string        `json:"resourceIds"`
	Resources   []Resource      `json:"resources"`
	Impact      Impact          `json:"impact"`
	Evidence    []Evidence      `json:"evidence"`
	Timeline    []TimelineEvent `json:"timeline"`
}

// HeatmapCell is one square in the capacity overview.
type HeatmapCell struct {
	Group      string  `json:"group"`
	Module     string  `json:"module"`
	Level      Level   `json:"level"`
	WaterLevel float64 `json:"waterLevel"`
	ResourceID string  `json:"resourceId"`
	Domain     Domain  `json:"domain"`
}

// KPIs are the numbers a capacity owner should see first.
//
// We deliberately do not sum vCPU and terabytes into one fake "capacity"
// number. Compute and storage are reported separately; everything else is a
// count or a ratio.
type KPIs struct {
	Resources        int     `json:"resources"`
	Domains          int     `json:"domains"`
	AtRisk           int     `json:"atRisk"`
	ReclaimableCount int     `json:"reclaimableCount"`
	HeadroomP25      int     `json:"headroomP25"`
	PendingReviews   int     `json:"pendingReviews"`
	DataQuality      float64 `json:"dataQuality"`
	CPUTotal         float64 `json:"cpuTotal"`
	CPUUsed          float64 `json:"cpuUsed"`
	StorageTotalTB   float64 `json:"storageTotalTb"`
	StorageUsedTB    float64 `json:"storageUsedTb"`
}

// Overview is the payload of the landing page.
type Overview struct {
	KPIs           KPIs          `json:"kpis"`
	Heatmap        []HeatmapCell `json:"heatmap"`
	TopRisks       []Resource    `json:"topRisks"`
	PendingReviews []Review      `json:"pendingReviews"`
	Reclaim        []Resource    `json:"reclaim"`
}

// ReportSection is one section of the weekly capacity review.
type ReportSection struct {
	Title string   `json:"title"`
	Items []string `json:"items"`
}

// Report is the weekly review document, designed to be sent to a human, not
// stared at on a dashboard.
type Report struct {
	ID          string          `json:"id"`
	Title       string          `json:"title"`
	Period      string          `json:"period"`
	GeneratedAt string          `json:"generatedAt"`
	Summary     string          `json:"summary"`
	Sections    []ReportSection `json:"sections"`
	Risks       []Resource      `json:"risks"`
	Decisions   []Review        `json:"decisions"`
	// Coverage is the fraction of resources with a usable water level. A
	// report built while a data source is down must not read like an all-clear.
	Coverage float64 `json:"coverage"`
	// Incomplete flags a report whose evidence is too thin for decisions.
	Incomplete bool `json:"incomplete"`
}

// DataSource describes where capacity facts came from. A resource can be
// backed by Prometheus, a CMDB, a cloud API, a database exporter or the
// built-in synthetic dataset; the evaluation model stays the same.
type DataSource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"` // prometheus | cmdb | cloud | database | synthetic
	Role      string `json:"role"` // metrics | inventory | ownership
	URL       string `json:"url,omitempty"`
	Status    string `json:"status"` // ok | degraded | error
	Resources int    `json:"resources"`
	LastSync  string `json:"lastSync,omitempty"`
	Note      string `json:"note,omitempty"`
}

// Dataset is one consistent read of the capacity world. The API serves a
// Dataset, not a live database session, so a slow source cannot make the UI
// inconsistent halfway through a page render.
type Dataset struct {
	Resources []Resource   `json:"resources"`
	Reviews   []Review     `json:"reviews"`
	Report    Report       `json:"report"`
	Sources   []DataSource `json:"sources"`
	Mode      string       `json:"mode"`
}

// Provider produces a Dataset. Demo and live collectors both implement it.
type Provider interface {
	Snapshot(ctx context.Context) Dataset
}
