package api

import (
	"encoding/csv"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/fadewalk/tidemargin/internal/model"
)

const (
	csvMaxBytes = 5 << 20 // 5 MiB of pasted/uploaded text
	csvMaxRows  = 5000
)

// csvMapping names the CSV column that carries each catalog field. Empty
// entries fall back to a default (or to "no value"), never to a guess.
type csvMapping struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Domain    string `json:"domain"`
	Type      string `json:"type"`
	Total     string `json:"total"`
	Allocated string `json:"allocated"`
	Unit      string `json:"unit"`
	Group     string `json:"group"`
	Project   string `json:"project"`
	Env       string `json:"env"`
	Module    string `json:"module"`
	Owner     string `json:"owner"`
	Tags      string `json:"tags"`
}

type csvRequest struct {
	CSV      string     `json:"csv"`
	Filename string     `json:"filename"`
	Source   string     `json:"source"`
	Mapping  csvMapping `json:"mapping"`
}

type csvRowSkip struct {
	Row    int    `json:"row"`
	Reason string `json:"reason"`
}

type parsedCSV struct {
	Columns  []string
	header   map[string]int
	rows     [][]string
	rowCount int
}

type csvPreviewResponse struct {
	SourceID            string               `json:"sourceId"`
	SourceName          string               `json:"sourceName"`
	Columns             []string             `json:"columns"`
	RowCount            int                  `json:"rowCount"`
	SuggestedMapping    csvMapping           `json:"suggestedMapping"`
	Specs               []model.ResourceSpec `json:"specs"`
	ExistingIds         []string             `json:"existingIds"`
	ExistingExternalIds []string             `json:"existingExternalIds"`
	MarkedStale         []model.ResourceSpec `json:"markedStale"`
	SkippedRows         []csvRowSkip         `json:"skippedRows"`
}

type csvImportResponse struct {
	SourceID    string               `json:"sourceId"`
	SourceName  string               `json:"sourceName"`
	ImportedAt  string               `json:"importedAt"`
	Created     []model.ResourceSpec `json:"created"`
	Updated     []model.ResourceSpec `json:"updated"`
	Skipped     []importSkip         `json:"skipped"`
	MarkedStale []model.ResourceSpec `json:"markedStale"`
	SkippedRows []csvRowSkip         `json:"skippedRows"`
}

// previewCSV parses an uploaded CSV and, when a mapping is supplied, reports
// what an import would do without writing anything. With an empty mapping it
// only returns the header columns and a suggested mapping so the UI can render
// the field pickers.
func (s *Server) previewCSV(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	var req csvRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	parsed, err := parseCSVText(req.CSV)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if parsed.rowCount > csvMaxRows {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("CSV 数据行超过 %d 行上限，请拆分后再导入", csvMaxRows))
		return
	}
	sourceID, sourceName := csvSourceIdentity(req)
	resp := csvPreviewResponse{
		SourceID:            sourceID,
		SourceName:          sourceName,
		Columns:             parsed.Columns,
		RowCount:            parsed.rowCount,
		SuggestedMapping:    suggestCSVMapping(parsed.Columns),
		Specs:               []model.ResourceSpec{},
		ExistingIds:         []string{},
		ExistingExternalIds: []string{},
		MarkedStale:         []model.ResourceSpec{},
		SkippedRows:         []csvRowSkip{},
	}
	if strings.TrimSpace(req.Mapping.ID) != "" {
		specs, skipped, err := buildCSVSpecs(parsed, req, sourceID)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		existing, err := s.store.ListResourceSpecs(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		ids := make([]string, 0, len(existing))
		externals := make([]string, 0, len(existing))
		for _, spec := range existing {
			ids = append(ids, spec.ID)
			if spec.ExternalID != "" {
				externals = append(externals, spec.ExternalID)
			}
		}
		sort.Strings(ids)
		sort.Strings(externals)
		seen := make(map[string]bool, len(specs))
		for _, spec := range specs {
			if spec.ExternalID != "" {
				seen[spec.ExternalID] = true
			}
		}
		resp.Specs = specs
		resp.SkippedRows = skipped
		resp.ExistingIds = ids
		resp.ExistingExternalIds = externals
		resp.MarkedStale = staleCandidates(existing, sourceID, seen)
	}
	writeJSON(w, http.StatusOK, resp)
}

// importCSV reconciles every row of the uploaded file into the catalog. It
// follows the same identity rules as inventory sync: rows match on externalId,
// renamed rows update in place, and previously imported rows that are missing
// from this file are tagged stale rather than deleted.
func (s *Server) importCSV(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	var req csvRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	parsed, err := parseCSVText(req.CSV)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if parsed.rowCount > csvMaxRows {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("CSV 数据行超过 %d 行上限，请拆分后再导入", csvMaxRows))
		return
	}
	if strings.TrimSpace(req.Mapping.ID) == "" {
		writeError(w, http.StatusBadRequest, "请先选择稳定 ID 列")
		return
	}
	sourceID, sourceName := csvSourceIdentity(req)
	specs, skippedRows, err := buildCSVSpecs(parsed, req, sourceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	src := model.SourceConfig{ID: sourceID, Name: sourceName}
	out := csvImportResponse{
		SourceID:    sourceID,
		SourceName:  sourceName,
		ImportedAt:  time.Now().UTC().Format(time.RFC3339),
		Created:     []model.ResourceSpec{},
		Updated:     []model.ResourceSpec{},
		Skipped:     []importSkip{},
		MarkedStale: []model.ResourceSpec{},
		SkippedRows: skippedRows,
	}
	seen := make(map[string]bool, len(specs))
	changed := 0
	for _, spec := range specs {
		if spec.ExternalID != "" {
			seen[spec.ExternalID] = true
		}
		saved, action, reason, err := s.reconcileDiscovered(r.Context(), src, spec)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		switch action {
		case "created":
			out.Created = append(out.Created, saved)
			changed++
		case "updated":
			out.Updated = append(out.Updated, saved)
			changed++
		default:
			out.Skipped = append(out.Skipped, importSkip{ID: spec.ID, Reason: reason})
		}
	}
	all, err := s.store.ListResourceSpecs(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, spec := range staleCandidates(all, sourceID, seen) {
		updated := spec
		updated.Tags = appendUnique(spec.Tags, "stale")
		saved, err := s.store.UpsertResourceSpec(r.Context(), updated)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		out.MarkedStale = append(out.MarkedStale, saved)
		changed++
	}
	if changed > 0 {
		if err := s.reload(); err != nil {
			writeError(w, http.StatusInternalServerError, "资源已写入，但刷新缓存失败："+err.Error())
			return
		}
		s.appendAudit(r, "inventory.csv.import", sourceID, fmt.Sprintf("从 CSV「%s」导入：新建 %d、更新 %d、下线 %d、跳过 %d",
			sourceName, len(out.Created), len(out.Updated), len(out.MarkedStale), len(out.Skipped)))
	}
	writeJSON(w, http.StatusOK, out)
}

// parseCSVText accepts UTF-8 (with or without BOM) text, sniffs the delimiter
// among comma / tab / semicolon, and drops fully empty lines.
func parseCSVText(text string) (*parsedCSV, error) {
	if len(text) > csvMaxBytes {
		return nil, fmt.Errorf("CSV 超过 %d MB 上限，请拆分后再导入", csvMaxBytes>>20)
	}
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("CSV 内容为空")
	}
	delim := sniffDelimiter(text)
	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = delim
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("CSV 解析失败：%v", err)
	}
	if len(records) == 0 {
		return nil, errors.New("CSV 缺少表头行")
	}
	headerRec := records[0]
	columns := make([]string, len(headerRec))
	header := make(map[string]int, len(headerRec))
	for i, cell := range headerRec {
		name := strings.TrimSpace(strings.TrimPrefix(cell, "\ufeff"))
		columns[i] = name
		if name == "" {
			continue
		}
		if _, exists := header[name]; !exists {
			header[name] = i
		}
	}
	hasName := false
	for _, col := range columns {
		if col != "" {
			hasName = true
			break
		}
	}
	if !hasName {
		return nil, errors.New("CSV 表头为空，无法识别列")
	}
	rows := make([][]string, 0, len(records)-1)
	for _, rec := range records[1:] {
		trimmed := make([]string, len(rec))
		empty := true
		for i, cell := range rec {
			trimmed[i] = strings.TrimSpace(cell)
			if trimmed[i] != "" {
				empty = false
			}
		}
		if !empty {
			rows = append(rows, trimmed)
		}
	}
	return &parsedCSV{Columns: columns, header: header, rows: rows, rowCount: len(rows)}, nil
}

// sniffDelimiter picks the separator that appears most often in the header
// line, ignoring quoted sections. Defaults to a comma.
func sniffDelimiter(text string) rune {
	line := text
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = line[:idx]
	}
	counts := map[rune]int{',': 0, '\t': 0, ';': 0}
	inQuote := false
	for _, r := range line {
		if r == '"' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if _, ok := counts[r]; ok {
			counts[r]++
		}
	}
	best := ','
	bestCount := counts[',']
	for _, candidate := range []rune{'\t', ';'} {
		if counts[candidate] > bestCount {
			best, bestCount = candidate, counts[candidate]
		}
	}
	return best
}

// suggestCSVMapping matches header names against the usual English and
// Chinese column names. It is only a starting point; the UI lets the operator
// change every picker before anything is written.
func suggestCSVMapping(columns []string) csvMapping {
	normalized := make([]string, len(columns))
	for i, col := range columns {
		normalized[i] = normalizeHeader(col)
	}
	pick := func(names ...string) string {
		for _, want := range names {
			for i, col := range normalized {
				if col == want {
					return columns[i]
				}
			}
		}
		return ""
	}
	return csvMapping{
		ID:        pick("id", "uid", "uuid", "assetid", "hostid", "instanceid", "cmdbid", "资产id", "资产编号", "主机id", "实例id", "编号", "唯一标识"),
		Name:      pick("name", "hostname", "host", "资产名称", "资源名称", "主机名", "实例名", "名称"),
		Domain:    pick("domain", "resourcedomain", "域", "资源域", "资源类型域"),
		Type:      pick("type", "resourcetype", "typename", "类型", "资源类型", "资产类型"),
		Total:     pick("total", "capacity", "cputotal", "cpucapacity", "vcores", "vcpu", "cores", "总容量", "容量上限", "总量", "总核数", "核数", "cpu核数"),
		Allocated: pick("allocated", "alloc", "cpualloc", "cpuallocated", "usedallocated", "已分配", "分配量", "已分配核数", "已分配容量"),
		Unit:      pick("unit", "单位"),
		Group:     pick("group", "biz", "business", "team", "groupname", "bizname", "所属组", "业务组", "部门", "组织", "团队", "业务"),
		Project:   pick("project", "projectname", "app", "application", "system", "项目", "项目名", "项目名称", "应用", "系统"),
		Env:       pick("env", "environment", "envname", "环境", "环境类型"),
		Module:    pick("module", "modulename", "subsystem", "模块", "子系统"),
		Owner:     pick("owner", "ownername", "contact", "assignee", "负责人", "责任人", "联系人", "维护人"),
		Tags:      pick("tags", "tag", "labels", "标签"),
	}
}

func normalizeHeader(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if unicode.IsSpace(r) || r == '_' || r == '-' || r == '　' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// csvSourceIdentity derives a stable connection-like identity from the
// operator's source label or the uploaded file name. Rows imported from the
// same source keep reconciling across uploads; a different file is a
// different source.
func csvSourceIdentity(req csvRequest) (id, name string) {
	name = strings.TrimSpace(req.Source)
	if name == "" {
		file := strings.TrimSpace(req.Filename)
		base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		name = strings.TrimSpace(base)
	}
	if name == "" {
		name = "CSV 清单"
	}
	slug := slugTokensCSV(name)
	slug = strings.TrimPrefix(slug, "csv-")
	slug = strings.TrimPrefix(slug, "csv")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		// A fully non-ASCII label (for example "资产导出") still needs a
		// stable, distinct identity; a short hash beats a shared "csv-import".
		hasher := fnv.New32a()
		_, _ = hasher.Write([]byte(name))
		slug = "import-" + strconv.FormatUint(uint64(hasher.Sum32()), 16)
	}
	if len(slug) > 40 {
		slug = slug[:40]
	}
	return "csv-" + slug, name
}

func slugTokensCSV(value string) string {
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

// csvSpecID builds a local resource ID from the source and the row's stable
// ID. Non-ASCII IDs (for example Chinese asset numbers) become a short fnv32a
// suffix instead of colliding on an empty slug.
func csvSpecID(sourceID, nativeID string) string {
	source := slugTokensCSV(sourceID)
	if source == "" {
		source = "csv"
	}
	native := slugTokensCSV(nativeID)
	if native == "" {
		hasher := fnv.New32a()
		_, _ = hasher.Write([]byte(nativeID))
		native = strconv.FormatUint(uint64(hasher.Sum32()), 16)
	}
	if len(native) > 48 {
		native = native[:48]
	}
	if max := 63 - len(native); len(source) > max {
		source = source[:max]
	}
	return source + "-" + native
}

// buildCSVSpecs maps rows to resource specs. Rows that cannot be trusted (no
// stable ID, duplicate ID, non-numeric capacity) are reported in skipped with
// their spreadsheet row number instead of being silently guessed.
func buildCSVSpecs(parsed *parsedCSV, req csvRequest, sourceID string) ([]model.ResourceSpec, []csvRowSkip, error) {
	m := req.Mapping
	required := map[string]string{"id": m.ID}
	optional := map[string]string{
		"名称": m.Name, "域": m.Domain, "类型": m.Type, "总容量": m.Total, "已分配": m.Allocated,
		"单位": m.Unit, "组": m.Group, "项目": m.Project, "环境": m.Env, "模块": m.Module,
		"负责人": m.Owner, "标签": m.Tags,
	}
	for key, label := range required {
		if strings.TrimSpace(label) == "" {
			return nil, nil, fmt.Errorf("缺少必需映射：%s", key)
		}
		if _, ok := parsed.header[label]; !ok {
			return nil, nil, fmt.Errorf("CSV 中没有列 %q（映射：%s）", label, key)
		}
	}
	for label, col := range optional {
		col = strings.TrimSpace(col)
		if col == "" {
			continue
		}
		if _, ok := parsed.header[col]; !ok {
			return nil, nil, fmt.Errorf("CSV 中没有列 %q（映射：%s）", col, label)
		}
	}
	cell := func(row []string, col string) string {
		col = strings.TrimSpace(col)
		if col == "" {
			return ""
		}
		idx, ok := parsed.header[col]
		if !ok || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}

	specs := make([]model.ResourceSpec, 0, len(parsed.rows))
	skipped := []csvRowSkip{}
	seenNative := map[string]int{}
	for i, row := range parsed.rows {
		rowNo := i + 2 // header is row 1 in a spreadsheet
		nativeID := cell(row, m.ID)
		if nativeID == "" {
			skipped = append(skipped, csvRowSkip{Row: rowNo, Reason: "缺少稳定 ID"})
			continue
		}
		if first, dup := seenNative[nativeID]; dup {
			skipped = append(skipped, csvRowSkip{Row: rowNo, Reason: fmt.Sprintf("稳定 ID 与第 %d 行重复：%s", first, nativeID)})
			continue
		}
		seenNative[nativeID] = rowNo

		total, err := parseCSVNumber(cell(row, m.Total))
		if err != nil {
			skipped = append(skipped, csvRowSkip{Row: rowNo, Reason: "总容量不是有效数字：" + cell(row, m.Total)})
			continue
		}
		allocated, err := parseCSVNumber(cell(row, m.Allocated))
		if err != nil {
			skipped = append(skipped, csvRowSkip{Row: rowNo, Reason: "已分配不是有效数字：" + cell(row, m.Allocated)})
			continue
		}

		name := cell(row, m.Name)
		if name == "" {
			name = nativeID
		}
		domain := cell(row, m.Domain)
		if domain == "" {
			domain = "vm"
		}
		kind := cell(row, m.Type)
		if kind == "" {
			kind = "host"
		}
		unit := cell(row, m.Unit)
		if unit == "" {
			unit = "vCPU"
		}
		owner := cell(row, m.Owner)
		if owner == "" {
			owner = "未标注"
		}
		tags := appendUnique(splitCSVTags(cell(row, m.Tags)), "discovered")
		specs = append(specs, model.ResourceSpec{
			ID:         csvSpecID(sourceID, nativeID),
			ExternalID: sourceID + ":csv:" + nativeID,
			Name:       name,
			Domain:     domain,
			Type:       kind,
			Org: model.Org{
				Group:   cell(row, m.Group),
				Project: cell(row, m.Project),
				Env:     cell(row, m.Env),
				Module:  cell(row, m.Module),
			},
			Owner:        owner,
			Total:        total,
			Allocated:    allocated,
			Unit:         unit,
			Tags:         tags,
			Threshold:    model.Threshold{Low: 40, High: 80, TargetHeadroomDays: 30},
			SafetyMargin: 0.9,
			Window:       "30d",
			Step:         "1h",
		})
	}
	return specs, skipped, nil
}

// parseCSVNumber tolerates thousands separators ("1,024") and underscores.
// Empty means "not provided" (0). Negative and non-finite values are errors.
func parseCSVNumber(raw string) (float64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	raw = strings.NewReplacer(",", "", "_", "", " ", "", "，", "").Replace(raw)
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return 0, errors.New("invalid number")
	}
	return value, nil
}

func splitCSVTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		switch r {
		case ',', ';', '|', '、', '，':
			return true
		}
		return false
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if trimmed := strings.TrimSpace(field); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
