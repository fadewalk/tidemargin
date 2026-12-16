package model

// SourceConfig is the editable definition of a data source. Secrets are never
// stored here: the config keeps only environment-variable names.
type SourceConfig struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Kind        string            `json:"kind"`
	URL         string            `json:"url"`
	UsernameEnv string            `json:"usernameEnv,omitempty"`
	PasswordEnv string            `json:"passwordEnv,omitempty"`
	Timeout     string            `json:"timeout"`
	Options     map[string]string `json:"options,omitempty"`
	Enabled     bool              `json:"enabled"`
	CreatedAt   string            `json:"createdAt,omitempty"`
	UpdatedAt   string            `json:"updatedAt,omitempty"`
}

// ResourceSpec is the editable inventory entry behind a Resource. It is
// deliberately separate from the evaluated Resource: a spec is what an
// operator owns; a Resource is what a query produced.
type ResourceSpec struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Domain       string    `json:"domain"`
	Type         string    `json:"type"`
	Org          Org       `json:"org"`
	Owner        string    `json:"owner"`
	Total        float64   `json:"total"`
	Allocated    float64   `json:"allocated"`
	Unit         string    `json:"unit"`
	Tags         []string  `json:"tags"`
	Threshold    Threshold `json:"threshold"`
	SafetyMargin float64   `json:"safetyMargin"`
	// ExternalID is the upstream identity, e.g. "prod-sh:namespace:payments".
	// It is what reconciliation matches on: a renamed object keeps its row,
	// while a new object with a colliding local ID is rejected instead of
	// silently overwriting someone else's resource.
	ExternalID string `json:"externalId,omitempty"`
	SourceID   string `json:"sourceId,omitempty"`
	Query      string `json:"query,omitempty"`
	Window     string `json:"window"`
	Step       string `json:"step"`
	CreatedAt  string `json:"createdAt,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
}

// Settings is the small set of instance-level preferences an operator can
// change without editing a file.
type Settings struct {
	OrgName         string `json:"orgName"`
	RefreshSeconds  int    `json:"refreshSeconds"`
	DefaultTheme    string `json:"defaultTheme"`
	RetentionDays   int    `json:"retentionDays"`
	DefaultHeadroom int    `json:"defaultHeadroomDays"`

	// Automation: the scheduler reads these on every tick, so saving the form
	// changes the next run without a process restart.
	SnapshotHour        int    `json:"snapshotHour"`
	ReportHour          int    `json:"reportHour"`
	WeeklyReportEnabled bool   `json:"weeklyReportEnabled"`
	ReportWebhookEnv    string `json:"reportWebhookEnv"`
	ReportWebhookKind   string `json:"reportWebhookKind"`

	// InventorySyncMinutes drives the periodic reconciliation of inventory
	// connections (CMDB / Kubernetes). 0 disables the schedule; a manual sync
	// and the "发现资源" import path stay available either way.
	InventorySyncMinutes int `json:"inventorySyncMinutes"`

	// TaskHistoryLimit bounds how many task_runs rows are kept. The store
	// trims after every run and when settings are saved.
	TaskHistoryLimit int `json:"taskHistoryLimit"`
}
