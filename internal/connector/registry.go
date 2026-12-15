package connector

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/fadewalk/tidemargin/internal/model"
)

// Capability is a fact family a connector can contribute. The capacity model
// composes them; it does not require one vendor to own all three.
type Capability string

const (
	CapabilityMetrics   Capability = "metrics"
	CapabilityInventory Capability = "inventory"
	CapabilityOwnership Capability = "ownership"
)

// FieldType tells the UI which control to render.
type FieldType string

const (
	FieldText     FieldType = "text"
	FieldPassword FieldType = "password"
	FieldURL      FieldType = "url"
	FieldNumber   FieldType = "number"
	FieldSelect   FieldType = "select"
	FieldToggle   FieldType = "toggle"
)

// Option is one choice for a select field.
type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ConfigField is the declarative connection form. This is the part worth
// borrowing from mature alert platforms: the server owns the schema, the UI
// renders it, and adding a source does not require a bespoke page.
type ConfigField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Group is an optional form section title. It keeps long mapping forms
	// (a generic CMDB adapter has twenty-odd fields) readable instead of one
	// unbroken list.
	Group       string    `json:"group,omitempty"`
	Type        FieldType `json:"type"`
	Placeholder string    `json:"placeholder,omitempty"`
	Help        string    `json:"help,omitempty"`
	Required    bool      `json:"required"`
	Secret      bool      `json:"secret,omitempty"`
	Default     string    `json:"default,omitempty"`
	Options     []Option  `json:"options,omitempty"`
}

// Scope is a read permission an operator must grant upstream. It is shown in
// the catalog before the form, so a failed health check is not the first time
// someone learns about a missing token scope.
type Scope struct {
	Name        string `json:"name"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
}

// Descriptor is the catalog entry for a connector kind.
type Descriptor struct {
	Kind         string        `json:"kind"`
	Name         string        `json:"name"`
	Vendor       string        `json:"vendor"`
	Description  string        `json:"description"`
	Status       string        `json:"status"` // stable, beta, planned
	Capabilities []Capability  `json:"capabilities"`
	ConfigFields []ConfigField `json:"configFields"`
	Scopes       []Scope       `json:"scopes"`
	Docs         string        `json:"docs,omitempty"`
}

// Factory constructs a live connector from a stored source definition.
type Factory func(model.SourceConfig) (Connector, error)

// Registry is a static registry. TideMargin is a single Go binary; dynamic
// imports would buy plugin discovery at the cost of a much larger security and
// packaging surface. A source kind is compiled in on purpose.
type Registry struct {
	order       []string
	descriptors map[string]Descriptor
	factories   map[string]Factory
}

func NewRegistry() *Registry {
	return &Registry{
		descriptors: map[string]Descriptor{},
		factories:   map[string]Factory{},
	}
}

func (r *Registry) Register(d Descriptor, factory Factory) error {
	kind := strings.TrimSpace(d.Kind)
	if kind == "" {
		return errors.New("connector kind is required")
	}
	if d.Name == "" {
		return fmt.Errorf("connector %s: name is required", kind)
	}
	if _, exists := r.descriptors[kind]; exists {
		return fmt.Errorf("connector %s already registered", kind)
	}
	if d.Status == "" {
		d.Status = "stable"
	}
	d.Kind = kind
	r.descriptors[kind] = d
	r.factories[kind] = factory
	r.order = append(r.order, kind)
	return nil
}

func (r *Registry) Get(kind string) (Descriptor, bool) {
	d, ok := r.descriptors[kind]
	return d, ok
}

func (r *Registry) List() []Descriptor {
	out := make([]Descriptor, 0, len(r.order))
	for _, kind := range r.order {
		out = append(out, r.descriptors[kind])
	}
	sort.SliceStable(out, func(i, j int) bool {
		rank := func(status string) int {
			switch status {
			case "stable":
				return 0
			case "beta":
				return 1
			default:
				return 2
			}
		}
		if rank(out[i].Status) != rank(out[j].Status) {
			return rank(out[i].Status) < rank(out[j].Status)
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (r *Registry) Capabilities(kind string) []Capability {
	if d, ok := r.descriptors[kind]; ok {
		return d.Capabilities
	}
	return nil
}

func (r *Registry) Build(src model.SourceConfig) (Connector, error) {
	d, ok := r.descriptors[src.Kind]
	if !ok {
		return nil, fmt.Errorf("unknown connector kind %q", src.Kind)
	}
	factory := r.factories[src.Kind]
	if factory == nil {
		return nil, fmt.Errorf("connector %s is %s and cannot be used yet", d.Name, d.Status)
	}
	return factory(src)
}

// Validate checks the descriptor-level requirements before a source is saved.
// Field-specific validation still belongs to the factory, because only it
// knows whether a URL is a Prometheus endpoint or a CMDB root.
func (r *Registry) Validate(src model.SourceConfig) error {
	d, ok := r.descriptors[src.Kind]
	if !ok {
		return fmt.Errorf("unknown connector kind %q", src.Kind)
	}
	if d.Status == "planned" || r.factories[src.Kind] == nil {
		return fmt.Errorf("connector %s is not available yet", d.Name)
	}
	if strings.TrimSpace(src.URL) == "" {
		return errors.New("endpoint URL is required")
	}
	return nil
}

// HealthReport is the normalized result of a connection test.
type HealthReport struct {
	OK      bool         `json:"ok"`
	Kind    string       `json:"kind"`
	Message string       `json:"message"`
	Checks  []HealthStep `json:"checks"`
}

type HealthStep struct {
	Name    string `json:"name"`
	Status  string `json:"status"` // ok, error
	Message string `json:"message"`
}

// Test builds a temporary connector, calls Health, and returns a report without
// touching the live provider cache.
func (r *Registry) Test(ctx context.Context, src model.SourceConfig) HealthReport {
	report := HealthReport{Kind: src.Kind, Checks: []HealthStep{}}
	conn, err := r.Build(src)
	if err != nil {
		report.Message = err.Error()
		report.Checks = append(report.Checks, HealthStep{Name: "构建连接器", Status: "error", Message: err.Error()})
		return report
	}
	report.Checks = append(report.Checks, HealthStep{Name: "配置", Status: "ok", Message: "连接器已构建"})
	healthErr := conn.Health(ctx)
	if healthErr != nil {
		report.Message = healthErr.Error()
		report.Checks = append(report.Checks, HealthStep{Name: "连通性", Status: "error", Message: healthErr.Error()})
		return report
	}
	report.OK = true
	report.Message = "连接正常"
	report.Checks = append(report.Checks, HealthStep{Name: "连通性", Status: "ok", Message: "上游返回成功"})
	return report
}

// DefaultRegistry is the process-wide catalog. New adapters register here; the
// UI and API read it instead of hard-coding a list of vendors.
func DefaultRegistry() *Registry {
	r := NewRegistry()
	mustRegister := func(d Descriptor, f Factory) {
		if err := r.Register(d, f); err != nil {
			panic(err)
		}
	}
	mustRegister(prometheusDescriptor("prometheus", "Prometheus", "Prometheus / Thanos / Mimir 兼容的指标端点"), NewPrometheusFromSource)
	mustRegister(prometheusDescriptor("victoriametrics", "VictoriaMetrics", "单机或集群版 VictoriaMetrics 指标端点"), NewPrometheusFromSource)
	mustRegister(Descriptor{
		Kind: "kubernetes", Name: "Kubernetes", Vendor: "CNCF", Status: "stable",
		Description:  "读取 Kubernetes API，把命名空间与 ResourceQuota 变成容量候选；只做资源发现，不采集使用率。",
		Capabilities: []Capability{CapabilityInventory},
		ConfigFields: []ConfigField{
			{Key: "url", Label: "API 地址", Type: FieldURL, Required: true, Placeholder: "https://kubernetes.default.svc", Help: "集群内可用 https://kubernetes.default.svc。"},
			{Group: "连接与鉴权", Key: "passwordEnv", Label: "Token 环境变量", Type: FieldText, Placeholder: "KUBE_TOKEN", Secret: true, Help: "只保存变量名，令牌由进程环境注入；留空则读 ServiceAccount。"},
			{Key: "cluster", Label: "集群标识", Type: FieldText, Placeholder: "prod-sh-01", Help: "多集群时用于区分资源 ID 与归属。"},
			{Key: "insecure", Label: "跳过 TLS 校验", Type: FieldToggle, Default: "false", Help: "仅实验环境使用。"},
			{Key: "timeout", Label: "请求超时", Type: FieldText, Default: "10s", Placeholder: "10s"},
		},
		Scopes: []Scope{
			{Name: "namespaces:list", Label: "命名空间列表", Description: "读取 /api/v1/namespaces", Required: true},
			{Name: "resourcequotas:list", Label: "资源配额", Description: "读取每个命名空间的 ResourceQuota", Required: true},
		},
	}, NewKubernetesFromSource)
	mustRegister(Descriptor{
		Kind: "http-inventory", Name: "通用清单 / CMDB", Vendor: "任意 REST / JSON", Status: "beta",
		Description:  "用字段映射把任意 CMDB 或资产清单接口接进来：不写厂商代码，只描述列表在哪、字段叫什么。",
		Capabilities: []Capability{CapabilityInventory, CapabilityOwnership},
		ConfigFields: []ConfigField{
			{Group: "连接与鉴权", Key: "url", Label: "列表接口地址", Type: FieldURL, Required: true, Placeholder: "https://cmdb.example.com/api/v1/hosts", Help: "GET 时可带固定查询参数；分页参数由下方配置追加。"},
			{Group: "连接与鉴权", Key: "method", Label: "请求方法", Type: FieldSelect, Default: "GET", Options: []Option{{Value: "GET", Label: "GET"}, {Value: "POST", Label: "POST（搜索式接口）"}}, Help: "只读接口；POST 用于必须传查询体的系统。"},
			{Group: "连接与鉴权", Key: "passwordEnv", Label: "Token 环境变量", Type: FieldText, Placeholder: "CMDB_TOKEN", Secret: true, Help: "只保存变量名，令牌由进程环境注入。"},
			{Group: "连接与鉴权", Key: "authHeader", Label: "鉴权请求头", Type: FieldText, Default: "Authorization", Help: "常见为 Authorization 或 X-API-Key。"},
			{Group: "连接与鉴权", Key: "authScheme", Label: "鉴权前缀", Type: FieldText, Default: "Bearer", Help: "Bearer 会拼成 “Bearer <token>”；留空则直接发送 token。"},
			{Group: "连接与鉴权", Key: "timeout", Label: "请求超时", Type: FieldText, Default: "12s", Placeholder: "12s", Help: "单页读取超时；大清单可调到 30s。"},
			{Group: "清单与身份", Key: "itemsPath", Label: "列表路径", Type: FieldText, Required: true, Placeholder: "data.items", Help: "响应里数组所在的位置；支持点号路径。"},
			{Group: "清单与身份", Key: "idPath", Label: "对象 ID 路径", Type: FieldText, Required: true, Placeholder: "id", Help: "上游稳定主键，身份对账以它为准；改显示名不会产生新资源。"},
			{Group: "清单与身份", Key: "namePath", Label: "名称路径", Type: FieldText, Default: "name", Placeholder: "name"},
			{Group: "容量映射", Key: "totalPath", Label: "容量上限字段", Type: FieldText, Placeholder: "cpu_cores", Help: "可留空；空值表示只同步归属，不提供容量上限。"},
			{Group: "容量映射", Key: "allocatedPath", Label: "已分配字段", Type: FieldText, Placeholder: "cpu_allocated", Help: "只作展示；水位仍来自指标，不拿它当使用率。"},
			{Group: "容量映射", Key: "unit", Label: "容量单位", Type: FieldText, Default: "vCPU", Placeholder: "vCPU / GB / TiB"},
			{Group: "容量映射", Key: "domain", Label: "资源域", Type: FieldSelect, Default: "vm", Options: []Option{{Value: "vm", Label: "虚拟机"}, {Value: "k8s", Label: "K8s"}, {Value: "redis", Label: "Redis"}, {Value: "mysql", Label: "MySQL"}, {Value: "ceph", Label: "Ceph"}, {Value: "storage", Label: "存储"}, {Value: "other", Label: "其他"}}},
			{Group: "容量映射", Key: "type", Label: "资源类型", Type: FieldText, Default: "host", Placeholder: "host / vm / instance"},
			{Group: "归属映射", Key: "groupPath", Label: "归属·组", Type: FieldText, Placeholder: "business.name"},
			{Group: "归属映射", Key: "projectPath", Label: "归属·项目", Type: FieldText, Placeholder: "project"},
			{Group: "归属映射", Key: "envPath", Label: "归属·环境", Type: FieldText, Placeholder: "env"},
			{Group: "归属映射", Key: "modulePath", Label: "归属·模块", Type: FieldText, Placeholder: "module"},
			{Group: "归属映射", Key: "ownerPath", Label: "负责人", Type: FieldText, Placeholder: "owner", Help: "留空或取不到时标为“未标注”，不猜。"},
			{Group: "归属映射", Key: "tagsPath", Label: "标签字段", Type: FieldText, Placeholder: "tags", Help: "数组或逗号分隔字符串；会与系统标签合并。"},
			{Group: "分页与请求体", Key: "pagination", Label: "分页方式", Type: FieldSelect, Default: "offset", Options: []Option{{Value: "offset", Label: "offset / limit"}, {Value: "page", Label: "page / limit"}, {Value: "none", Label: "不分页"}}},
			{Group: "分页与请求体", Key: "pageSize", Label: "每页条数", Type: FieldText, Default: "200", Placeholder: "200"},
			{Group: "分页与请求体", Key: "body", Label: "POST 请求体模板", Type: FieldText, Default: "{}", Placeholder: "{\"start\": {{offset}}, \"limit\": {{limit}}}", Help: "仅 POST 使用；支持 {{offset}} / {{limit}} / {{page}} 占位。"},
		},
		Scopes: []Scope{{Name: "inventory:read", Label: "清单读取", Description: "只读列表接口，不写回上游", Required: true}},
	}, NewHTTPInventoryFromSource)
	mustRegister(Descriptor{
		Kind: "cloud", Name: "Cloud Monitor", Vendor: "AWS / Azure / GCP / 阿里云", Status: "planned",
		Description:  "读取云资源池的指标与配额；需要处理 API 限流、延迟和账单口径。",
		Capabilities: []Capability{CapabilityMetrics, CapabilityInventory},
		ConfigFields: []ConfigField{
			{Key: "provider", Label: "云厂商", Type: FieldSelect, Required: true, Default: "aws", Options: []Option{{Value: "aws", Label: "AWS"}, {Value: "azure", Label: "Azure"}, {Value: "gcp", Label: "GCP"}, {Value: "aliyun", Label: "阿里云"}}},
			{Key: "region", Label: "区域（Region）", Type: FieldText, Required: true, Placeholder: "cn-shenzhen"},
			{Key: "credentialEnv", Label: "凭证环境变量", Type: FieldText, Placeholder: "CLOUD_CREDENTIALS"},
		},
		Scopes: []Scope{{Name: "monitoring:read", Label: "监控读取", Description: "读取云监控指标与资源配额", Required: true}},
	}, nil)
	mustRegister(Descriptor{
		Kind: "exporter", Name: "Middleware Exporter", Vendor: "社区", Status: "planned",
		Description:  "复用 MySQL / Redis / Ceph 等现有 exporter，优先采集而不是重造探针。",
		Capabilities: []Capability{CapabilityMetrics},
		ConfigFields: []ConfigField{
			{Key: "url", Label: "Exporter 地址", Type: FieldURL, Required: true, Placeholder: "http://redis-exporter:9121/metrics"},
			{Key: "engine", Label: "引擎", Type: FieldSelect, Required: true, Default: "redis", Options: []Option{{Value: "redis", Label: "Redis"}, {Value: "mysql", Label: "MySQL"}, {Value: "ceph", Label: "Ceph"}}},
		},
		Scopes: []Scope{{Name: "metrics:read", Label: "指标读取", Description: "拉取 exporter 的 /metrics", Required: true}},
	}, nil)
	return r
}

func prometheusDescriptor(kind, name, description string) Descriptor {
	return Descriptor{
		Kind: kind, Name: name, Vendor: "CNCF", Status: "stable",
		Description:  description,
		Capabilities: []Capability{CapabilityMetrics},
		ConfigFields: []ConfigField{
			{Key: "url", Label: "服务地址（Endpoint）", Type: FieldURL, Required: true, Placeholder: "http://127.0.0.1:9090", Help: "只读访问 /api/v1/query 与 /api/v1/query_range。"},
			{Key: "usernameEnv", Label: "用户名环境变量", Type: FieldText, Placeholder: "PROM_USER", Help: "可选；只保存变量名。"},
			{Key: "passwordEnv", Label: "密码环境变量", Type: FieldPassword, Placeholder: "PROM_PASSWORD", Help: "可选；密码不进入数据库。"},
			{Key: "timeout", Label: "请求超时", Type: FieldText, Default: "12s", Placeholder: "12s", Help: "支持 5s / 1m 这类写法。"},
		},
		Scopes: []Scope{
			{Name: "query", Label: "即时查询", Description: "健康检查使用 /api/v1/query?query=1", Required: true},
			{Name: "query_range", Label: "范围查询", Description: "容量趋势使用 /api/v1/query_range", Required: true},
		},
	}
}
