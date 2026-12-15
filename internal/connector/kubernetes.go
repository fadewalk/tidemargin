package connector

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fadewalk/tidemargin/internal/config"
	"github.com/fadewalk/tidemargin/internal/model"
)

// Kubernetes is a read-only inventory adapter. It answers "what exists and how
// much is it allowed to use", not "how busy is it": today's usage comes from a
// metrics source, so the two fact families stay separable.
type Kubernetes struct {
	id      string
	kind    string
	baseURL string
	cluster string
	token   string
	client  *http.Client
}

// KubernetesConfig configures the adapter. The bearer token is read from the
// environment by NewKubernetesFromSource and never persisted.
type KubernetesConfig struct {
	ID                 string
	Kind               string
	URL                string
	Cluster            string
	Token              string
	Timeout            time.Duration
	InsecureSkipVerify bool
}

// NewKubernetes builds the adapter. An empty URL means in-cluster: the service
// account token and CA are taken from the standard mount points.
func NewKubernetes(cfg KubernetesConfig) *Kubernetes {
	id := cfg.ID
	if id == "" {
		id = "kubernetes"
	}
	kind := cfg.Kind
	if kind == "" {
		kind = "kubernetes"
	}
	baseURL := strings.TrimRight(cfg.URL, "/")
	token := cfg.Token
	if baseURL == "" {
		baseURL = "https://kubernetes.default.svc"
	}
	if token == "" {
		if raw, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/token"); err == nil {
			token = strings.TrimSpace(string(raw))
		}
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.InsecureSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	} else if cfg.URL == "" {
		// In-cluster: trust the mounted CA instead of the system roots.
		if ca, err := loadServiceAccountCA(); err == nil {
			transport.TLSClientConfig = &tls.Config{RootCAs: ca}
		}
	}
	return &Kubernetes{
		id: id, kind: kind, baseURL: baseURL, cluster: cfg.Cluster, token: token,
		client: &http.Client{Timeout: timeout, Transport: transport},
	}
}

func (k *Kubernetes) ID() string   { return k.id }
func (k *Kubernetes) Kind() string { return k.kind }

// Health asks for /version: the cheapest endpoint that proves both reachability
// and token acceptance.
func (k *Kubernetes) Health(ctx context.Context) error {
	var version struct {
		GitVersion string `json:"gitVersion"`
	}
	if err := k.get(ctx, "/version", &version); err != nil {
		return err
	}
	if version.GitVersion == "" {
		return errors.New("kubernetes health: /version returned no gitVersion")
	}
	return nil
}

type k8sObjectMeta struct {
	Name        string            `json:"name"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
}

type k8sList struct {
	Items []json.RawMessage `json:"items"`
}

type k8sNamespace struct {
	Metadata k8sObjectMeta `json:"metadata"`
	Spec     struct {
		Finalizers []string `json:"finalizers"`
	} `json:"spec"`
}

type k8sQuantity map[string]string

type k8sQuota struct {
	Metadata k8sObjectMeta `json:"metadata"`
	Spec     struct {
		Hard k8sQuantity `json:"hard"`
	} `json:"spec"`
	Status struct {
		Hard k8sQuantity `json:"hard"`
		Used k8sQuantity `json:"used"`
	} `json:"status"`
}

// Discover lists namespaces and turns each one into a capacity candidate. The
// namespace's ResourceQuota is treated as its capacity ceiling: without a quota
// there is no honest total, so the candidate says so instead of inventing one.
func (k *Kubernetes) Discover(ctx context.Context) ([]model.ResourceSpec, error) {
	namespaces, err := k.listNamespaces(ctx)
	if err != nil {
		return nil, err
	}
	sort.Slice(namespaces, func(i, j int) bool {
		return namespaces[i].Metadata.Name < namespaces[j].Metadata.Name
	})
	if len(namespaces) > 500 {
		namespaces = namespaces[:500]
	}
	if len(namespaces) == 0 {
		return []model.ResourceSpec{}, nil
	}

	specs := make([]model.ResourceSpec, len(namespaces))
	quotaErrs := make([]error, len(namespaces))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, ns := range namespaces {
		wg.Add(1)
		go func(i int, ns k8sNamespace) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			quotas, err := k.listQuotas(ctx, ns.Metadata.Name)
			quotaErrs[i] = err
			specs[i] = k.specFrom(ns, quotas, err)
		}(i, ns)
	}
	wg.Wait()

	// If every quota lookup failed, the token or the API is wrong. Returning a
	// catalog of "no quota" namespaces would hide that behind plausible data.
	failed := 0
	var firstErr error
	for _, err := range quotaErrs {
		if err != nil {
			failed++
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	if failed == len(namespaces) {
		return nil, firstErr
	}
	out := make([]model.ResourceSpec, 0, len(specs))
	for _, spec := range specs {
		if spec.ID != "" {
			out = append(out, spec)
		}
	}
	return out, nil
}

func (k *Kubernetes) listNamespaces(ctx context.Context) ([]k8sNamespace, error) {
	var list k8sList
	if err := k.get(ctx, "/api/v1/namespaces?limit=500", &list); err != nil {
		return nil, err
	}
	out := make([]k8sNamespace, 0, len(list.Items))
	for _, raw := range list.Items {
		var ns k8sNamespace
		if err := json.Unmarshal(raw, &ns); err != nil {
			return nil, fmt.Errorf("decode namespace: %w", err)
		}
		if ns.Metadata.Name != "" {
			out = append(out, ns)
		}
	}
	return out, nil
}

func (k *Kubernetes) listQuotas(ctx context.Context, namespace string) ([]k8sQuota, error) {
	var list k8sList
	path := "/api/v1/namespaces/" + namespace + "/resourcequotas"
	if err := k.get(ctx, path, &list); err != nil {
		return nil, err
	}
	out := make([]k8sQuota, 0, len(list.Items))
	for _, raw := range list.Items {
		var quota k8sQuota
		if err := json.Unmarshal(raw, &quota); err != nil {
			return nil, fmt.Errorf("decode resourcequota: %w", err)
		}
		out = append(out, quota)
	}
	return out, nil
}

// specFrom maps one namespace plus its quotas onto a resource definition.
// CPU is preferred because it is what requests are denominated in; memory is
// the fallback when a quota only bounds storage or RAM.
func (k *Kubernetes) specFrom(ns k8sNamespace, quotas []k8sQuota, quotaErr error) model.ResourceSpec {
	name := ns.Metadata.Name
	id := slugK8sID(k.cluster, name)
	owner := firstNonEmpty(
		ns.Metadata.Labels["tidemargin.io/owner"],
		ns.Metadata.Annotations["tidemargin.io/owner"],
		ns.Metadata.Labels["owner"],
		ns.Metadata.Labels["team"],
		"未标注",
	)
	group := firstNonEmpty(ns.Metadata.Labels["tidemargin.io/group"], k.cluster, "Kubernetes")
	project := firstNonEmpty(ns.Metadata.Labels["tidemargin.io/project"], name)
	module := firstNonEmpty(ns.Metadata.Labels["tidemargin.io/module"], name)
	env := firstNonEmpty(ns.Metadata.Labels["tidemargin.io/env"], ns.Metadata.Annotations["tidemargin.io/env"], "prod")

	tags := []string{"discovered"}
	if k.cluster != "" {
		tags = append(tags, "cluster:"+k.cluster)
	}
	if isSystemNamespace(name) {
		tags = append(tags, "system")
	}

	total, allocated, unit, quotaTag := quotaCapacity(quotas)
	if quotaErr != nil {
		// Partial discovery: keep the namespace visible, but say the capacity
		// ceiling could not be read instead of claiming there is none.
		quotaTag = "quota-unreadable"
	}
	tags = append(tags, quotaTag)

	return model.ResourceSpec{
		ID:           id,
		ExternalID:   k.id + ":namespace:" + name,
		Name:         name,
		Domain:       string(model.DomainK8s),
		Type:         "namespace",
		Org:          model.Org{Group: group, Project: project, Env: env, Module: module},
		Owner:        owner,
		Total:        total,
		Allocated:    allocated,
		Unit:         unit,
		Tags:         tags,
		Threshold:    model.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
		SafetyMargin: 0.9,
		Window:       "30d",
		Step:         "1h",
	}
}

// quotaCapacity picks the quota that actually bounds requests. A namespace can
// carry several quotas; the named capacity quota wins, then the first one with
// a requests.cpu ceiling.
func quotaCapacity(quotas []k8sQuota) (total, allocated float64, unit, tag string) {
	unit = "vCPU"
	chosen := -1
	for i, quota := range quotas {
		if quota.Metadata.Name == "tidemargin-capacity" && hasCPUQuota(quota) {
			chosen = i
			break
		}
	}
	if chosen < 0 {
		for i, quota := range quotas {
			if hasCPUQuota(quota) {
				chosen = i
				break
			}
		}
	}
	if chosen >= 0 {
		quota := quotas[chosen]
		hard := effectiveHard(quota)
		total, _ = parseQuantity(hard["requests.cpu"])
		allocated, _ = parseQuantity(quota.Status.Used["requests.cpu"])
		return round2(total), round2(allocated), unit, "quota:" + quota.Metadata.Name
	}
	for _, quota := range quotas {
		hard := effectiveHard(quota)
		if hard["requests.memory"] == "" && hard["limits.memory"] == "" {
			continue
		}
		memKey := "requests.memory"
		if hard[memKey] == "" {
			memKey = "limits.memory"
		}
		bytes, _ := parseQuantity(hard[memKey])
		usedBytes, _ := parseQuantity(quota.Status.Used[memKey])
		// Report GiB but label it GB: capacity maths only ever uses ratios, and
		// mixing decimal and binary units in one table would be worse.
		return round2(bytes / (1 << 30)), round2(usedBytes / (1 << 30)), "GB", "quota:" + quota.Metadata.Name
	}
	return 0, 0, unit, "no-quota"
}

func hasCPUQuota(quota k8sQuota) bool {
	hard := effectiveHard(quota)
	if hard["requests.cpu"] != "" {
		v, err := parseQuantity(hard["requests.cpu"])
		return err == nil && v > 0
	}
	return false
}

// effectiveHard prefers status.hard (what the controller enforced) and falls
// back to spec.hard for clusters that have not reconciled yet.
func effectiveHard(quota k8sQuota) k8sQuantity {
	if len(quota.Status.Hard) > 0 {
		return quota.Status.Hard
	}
	return quota.Spec.Hard
}

// parseQuantity reads a Kubernetes resource quantity: decimal or binary suffix,
// or a milli value such as 500m. It returns the value in base units (cores,
// bytes) so callers never have to remember which suffix was used.
func parseQuantity(raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, nil
	}
	suffixes := []struct {
		suffix string
		factor float64
	}{
		{"Ki", 1 << 10}, {"Mi", 1 << 20}, {"Gi", 1 << 30}, {"Ti", 1 << 40}, {"Pi", 1 << 50},
		{"k", 1e3}, {"K", 1e3}, {"M", 1e6}, {"G", 1e9}, {"T", 1e12}, {"P", 1e15},
		{"n", 1e-9}, {"u", 1e-6}, {"m", 1e-3},
	}
	for _, item := range suffixes {
		if strings.HasSuffix(s, item.suffix) {
			value, err := strconv.ParseFloat(strings.TrimSuffix(s, item.suffix), 64)
			if err != nil {
				return 0, fmt.Errorf("parse quantity %q: %w", raw, err)
			}
			return value * item.factor, nil
		}
	}
	value, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("parse quantity %q: %w", raw, err)
	}
	return value, nil
}

func (k *Kubernetes) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.baseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if k.token != "" {
		req.Header.Set("Authorization", "Bearer "+k.token)
	}
	resp, err := k.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("kubernetes %s: HTTP %d（检查 token 与 list 权限）", path, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("kubernetes %s: HTTP %d %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

func loadServiceAccountCA() (*x509.CertPool, error) {
	raw, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/ca.crt")
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(raw) {
		return nil, errors.New("kubernetes: service account CA is not valid PEM")
	}
	return pool, nil
}

func isSystemNamespace(name string) bool {
	switch name {
	case "kube-system", "kube-public", "kube-node-lease", "default":
		return true
	}
	return false
}

func slugK8sID(cluster, namespace string) string {
	raw := namespace
	if cluster != "" {
		raw = cluster + "-" + namespace
	}
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(raw) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		default:
			if b.Len() > 0 && !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "k8s-namespace"
	}
	if len(out) > 64 {
		out = out[:64]
	}
	return strings.Trim(out, "-")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func round2(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return math.Round(v*100) / 100
}

// NewKubernetesFromSource adapts a stored connection. Options carry the
// non-secret settings; the token comes from the environment variable named by
// passwordEnv, so it never enters the database.
func NewKubernetesFromSource(src model.SourceConfig) (Connector, error) {
	timeout, err := config.ParseWindow(src.Timeout)
	if err != nil {
		return nil, fmt.Errorf("timeout: %w", err)
	}
	token := ""
	if src.PasswordEnv != "" {
		token = os.Getenv(src.PasswordEnv)
	}
	options := src.Options
	if options == nil {
		options = map[string]string{}
	}
	cluster := strings.TrimSpace(options["cluster"])
	insecure := strings.EqualFold(options["insecure"], "true")
	return NewKubernetes(KubernetesConfig{
		ID: src.ID, Kind: src.Kind, URL: src.URL, Cluster: cluster, Token: token,
		Timeout: timeout, InsecureSkipVerify: insecure,
	}), nil
}
