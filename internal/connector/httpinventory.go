package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fadewalk/tidemargin/internal/config"
	"github.com/fadewalk/tidemargin/internal/model"
)

// HTTPInventory is a declarative inventory adapter: the operator describes
// where the list lives and which JSON fields carry identity, capacity and
// ownership, and this adapter does the rest. It deliberately knows nothing
// about BlueKing, NetBox or any other vendor: a vendor integration is a field
// mapping, not a code change.
type HTTPInventory struct {
	id      string
	kind    string
	baseURL string
	method  string
	client  *http.Client

	token      string
	authHeader string
	authScheme string

	opts map[string]string
}

// HTTPInventoryConfig is the subset of SourceConfig the adapter needs.
type HTTPInventoryConfig struct {
	ID      string
	Kind    string
	URL     string
	Token   string
	Timeout time.Duration
	Options map[string]string
}

// NewHTTPInventory validates the mapping up front. A missing itemsPath or
// idPath is a configuration error, not an empty catalog: guessing here would
// produce resources with unstable identity.
func NewHTTPInventory(cfg HTTPInventoryConfig) (*HTTPInventory, error) {
	opts := map[string]string{}
	for k, v := range cfg.Options {
		opts[k] = strings.TrimSpace(v)
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.URL), "/")
	if base == "" {
		return nil, errors.New("清单接口地址不能为空")
	}
	if _, err := url.Parse(base); err != nil {
		return nil, fmt.Errorf("清单接口地址不合法：%w", err)
	}
	if opts["itemsPath"] == "" {
		return nil, errors.New("必须配置列表路径（itemsPath），例如 data.items")
	}
	if opts["idPath"] == "" {
		return nil, errors.New("必须配置对象 ID 路径（idPath），它是身份对账的依据")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	method := strings.ToUpper(strings.TrimSpace(opts["method"]))
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodPost {
		return nil, fmt.Errorf("不支持的请求方法 %q（只接受 GET 或 POST）", method)
	}
	id := cfg.ID
	if id == "" {
		id = "http-inventory"
	}
	kind := cfg.Kind
	if kind == "" {
		kind = "http-inventory"
	}
	return &HTTPInventory{
		id: id, kind: kind, baseURL: base, method: method,
		client:     &http.Client{Timeout: timeout},
		token:      cfg.Token,
		authHeader: defaultString(opts["authHeader"], "Authorization"),
		authScheme: strings.TrimSpace(opts["authScheme"]),
		opts:       opts,
	}, nil
}

func (h *HTTPInventory) ID() string   { return h.id }
func (h *HTTPInventory) Kind() string { return h.kind }

// Health asks for the first page with a page size of one: it proves the URL,
// the credentials and the list path without downloading a whole CMDB.
func (h *HTTPInventory) Health(ctx context.Context) error {
	items, err := h.fetchPage(ctx, 0, 1)
	if err != nil {
		return err
	}
	_ = items
	return nil
}

// Discover walks the configured pages and maps every object onto a resource
// candidate. It stops on a short page, on the declared total, or at maxPages.
func (h *HTTPInventory) Discover(ctx context.Context) ([]model.ResourceSpec, error) {
	pageSize := intOption(h.opts["pageSize"], 200, 1, 2000)
	maxPages := intOption(h.opts["maxPages"], 20, 1, 100)
	pagination := strings.ToLower(defaultString(h.opts["pagination"], "offset"))

	out := make([]model.ResourceSpec, 0, pageSize)
	for page := 0; page < maxPages; page++ {
		items, total, err := h.fetchPageWithTotal(ctx, page, pageSize)
		if err != nil {
			return nil, err
		}
		for _, raw := range items {
			spec, ok := h.mapItem(raw)
			if ok {
				out = append(out, spec)
			}
		}
		if len(items) < pageSize || pagination == "none" {
			break
		}
		if total > 0 && len(out) >= total {
			break
		}
	}
	return out, nil
}

func (h *HTTPInventory) mapItem(raw any) (model.ResourceSpec, bool) {
	obj, ok := raw.(map[string]any)
	if !ok {
		return model.ResourceSpec{}, false
	}
	nativeID := asString(lookupPath(obj, h.opts["idPath"]))
	if nativeID == "" {
		return model.ResourceSpec{}, false
	}
	name := asString(lookupPath(obj, h.opts["namePath"]))
	if name == "" {
		name = nativeID
	}
	domain := defaultString(h.opts["domain"], "vm")
	objType := defaultString(h.opts["type"], "host")
	unit := h.opts["unit"]
	if h.opts["unitPath"] != "" {
		if v := asString(lookupPath(obj, h.opts["unitPath"])); v != "" {
			unit = v
		}
	}
	if unit == "" {
		unit = "vCPU"
	}

	spec := model.ResourceSpec{
		ID:         slugHTTPID(h.id, nativeID),
		ExternalID: h.id + ":" + objType + ":" + nativeID,
		Name:       name,
		Domain:     domain,
		Type:       objType,
		Org: model.Org{
			Group:   asString(lookupPath(obj, h.opts["groupPath"])),
			Project: asString(lookupPath(obj, h.opts["projectPath"])),
			Env:     asString(lookupPath(obj, h.opts["envPath"])),
			Module:  asString(lookupPath(obj, h.opts["modulePath"])),
		},
		Owner:        asString(lookupPath(obj, h.opts["ownerPath"])),
		Total:        asFloat(lookupPath(obj, h.opts["totalPath"])),
		Allocated:    asFloat(lookupPath(obj, h.opts["allocatedPath"])),
		Unit:         unit,
		Tags:         asStringSlice(lookupPath(obj, h.opts["tagsPath"])),
		Threshold:    model.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
		SafetyMargin: 0.9,
		Window:       "30d",
		Step:         "1h",
	}
	if spec.Owner == "" {
		spec.Owner = "未标注"
	}
	spec.Tags = appendUniqueStrings(spec.Tags, "discovered")
	return spec, true
}

func (h *HTTPInventory) fetchPage(ctx context.Context, page, pageSize int) ([]any, error) {
	items, _, err := h.fetchPageWithTotal(ctx, page, pageSize)
	return items, err
}

func (h *HTTPInventory) fetchPageWithTotal(ctx context.Context, page, pageSize int) ([]any, int, error) {
	pagination := strings.ToLower(defaultString(h.opts["pagination"], "offset"))
	offset := page * pageSize

	req, err := h.buildRequest(ctx, pagination, page, offset, pageSize)
	if err != nil {
		return nil, 0, err
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("请求清单接口失败：%w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, 0, fmt.Errorf("读取清单响应失败：%w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 200 {
			snippet = snippet[:200] + "…"
		}
		return nil, 0, fmt.Errorf("清单接口返回 %d：%s", resp.StatusCode, snippet)
	}
	var root any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&root); err != nil {
		return nil, 0, fmt.Errorf("清单响应不是合法 JSON：%w", err)
	}
	items, ok := lookupPath(root, h.opts["itemsPath"]).([]any)
	if !ok {
		return nil, 0, fmt.Errorf("列表路径 %q 不是数组", h.opts["itemsPath"])
	}
	total := 0
	if h.opts["totalPath"] != "" {
		total = int(asFloat(lookupPath(root, h.opts["totalPath"])))
	}
	return items, total, nil
}

func (h *HTTPInventory) buildRequest(ctx context.Context, pagination string, page, offset, pageSize int) (*http.Request, error) {
	target := h.baseURL
	var body io.Reader
	switch h.method {
	case http.MethodPost:
		template := stringOrDefault(h.opts["body"], "{}")
		replaced := strings.NewReplacer(
			"{{offset}}", strconv.Itoa(offset),
			"{{limit}}", strconv.Itoa(pageSize),
			"{{page}}", strconv.Itoa(page+1),
		).Replace(template)
		if !json.Valid([]byte(replaced)) {
			return nil, errors.New("请求体模板不是合法 JSON")
		}
		body = strings.NewReader(replaced)
	default:
		parsed, err := url.Parse(target)
		if err != nil {
			return nil, err
		}
		query := parsed.Query()
		switch pagination {
		case "offset":
			query.Set(defaultString(h.opts["offsetParam"], "offset"), strconv.Itoa(offset))
			query.Set(defaultString(h.opts["limitParam"], "limit"), strconv.Itoa(pageSize))
		case "page":
			query.Set(defaultString(h.opts["pageParam"], "page"), strconv.Itoa(page+1))
			query.Set(defaultString(h.opts["limitParam"], "limit"), strconv.Itoa(pageSize))
		}
		parsed.RawQuery = query.Encode()
		target = parsed.String()
	}

	req, err := http.NewRequestWithContext(ctx, h.method, target, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if h.method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if h.token != "" {
		value := h.token
		if h.authScheme != "" {
			value = h.authScheme + " " + h.token
		}
		req.Header.Set(h.authHeader, value)
	}
	return req, nil
}

// lookupPath reads a dotted path such as "data.items" or "metadata.owner".
// An empty path returns the value itself.
func lookupPath(root any, path string) any {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	current := root
	for _, part := range strings.Split(path, ".") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		obj, ok := current.(map[string]any)
		if !ok {
			return nil
		}
		current, ok = obj[part]
		if !ok {
			return nil
		}
	}
	return current
}

func asString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(v)
	case json.Number:
		return v.String()
	case float64:
		if v == float64(int64(v)) {
			return strconv.FormatInt(int64(v), 10)
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		return ""
	}
}

func asFloat(value any) float64 {
	switch v := value.(type) {
	case nil:
		return 0
	case float64:
		return v
	case int:
		return float64(v)
	case json.Number:
		f, _ := v.Float64()
		return f
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 0
		}
		return f
	default:
		return 0
	}
}

func asStringSlice(value any) []string {
	switch v := value.(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s := asString(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		out := make([]string, 0)
		for _, item := range strings.Split(v, ",") {
			if s := strings.TrimSpace(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

// slugHTTPID derives a readable local ID. When the upstream ID is not ASCII
// (common in domestic CMDBs) it falls back to a stable hash, never to a random
// suffix: the same object must always produce the same local ID. The hash is
// keyed on the native ID alone, so two ASCII-empty IDs never collapse into the
// source slug.
func slugHTTPID(sourceID, nativeID string) string {
	source := slugTokens(sourceID)
	if source == "" {
		source = "res"
	}
	native := slugTokens(nativeID)
	if native == "" {
		hasher := fnv.New32a()
		_, _ = hasher.Write([]byte(nativeID))
		native = strconv.FormatUint(uint64(hasher.Sum32()), 16)
	}
	// Keep the native part intact and trim the source prefix instead: two
	// objects from the same source must never truncate to the same ID.
	if len(native) > 48 {
		native = native[:48]
	}
	if max := 63 - len(native); len(source) > max {
		source = source[:max]
	}
	return source + "-" + native
}

func slugTokens(value string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(value) {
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
	return strings.Trim(b.String(), "-")
}

func appendUniqueStrings(base []string, extra ...string) []string {
	seen := make(map[string]bool, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, item := range append(append([]string{}, base...), extra...) {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func stringOrDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func intOption(value string, fallback, min, max int) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < min {
		return fallback
	}
	if n > max {
		return max
	}
	return n
}

// NewHTTPInventoryFromSource is the registry factory. The token is read from
// the environment by name and never persisted.
func NewHTTPInventoryFromSource(src model.SourceConfig) (Connector, error) {
	timeout, err := config.ParseWindow(src.Timeout)
	if err != nil {
		return nil, fmt.Errorf("timeout: %w", err)
	}
	token := ""
	if src.PasswordEnv != "" {
		token = os.Getenv(src.PasswordEnv)
	}
	if src.UsernameEnv != "" && token == "" {
		token = os.Getenv(src.UsernameEnv)
	}
	return NewHTTPInventory(HTTPInventoryConfig{
		ID: src.ID, Kind: src.Kind, URL: src.URL, Token: token,
		Timeout: timeout, Options: src.Options,
	})
}
