// Package store persists the editable TideMargin configuration. It is the
// source of truth for data sources, resource specs and instance settings; the
// live provider reads it and the HTTP layer writes it.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/fadewalk/tidemargin/internal/config"
	"github.com/fadewalk/tidemargin/internal/model"
)

var (
	ErrNotFound = errors.New("not found")
	ErrNotEmpty = errors.New("store already has data")
	ErrConflict = errors.New("conflict")
)

// Store is a small SQLite-backed repository. One connection is intentional:
// it keeps SQLite writes serialized and makes in-memory tests deterministic.
type Store struct {
	db   *sql.DB
	path string
}

// Open creates the database file and applies the schema.
func Open(path string) (*Store, error) {
	if path == "" {
		path = "tidemargin.db"
	}
	if path != ":memory:" {
		if dir := filepath.Dir(path); dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create database directory: %w", err)
			}
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	st := &Store{db: db, path: path}
	if err := st.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return st, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Path() string { return s.path }

func (s *Store) migrate() error {
	stmts := []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA busy_timeout = 5000`,
		`PRAGMA foreign_keys = ON`,
		`CREATE TABLE IF NOT EXISTS sources (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			kind TEXT NOT NULL,
			url TEXT NOT NULL DEFAULT '',
			username_env TEXT NOT NULL DEFAULT '',
			password_env TEXT NOT NULL DEFAULT '',
			timeout TEXT NOT NULL DEFAULT '12s',
			options TEXT NOT NULL DEFAULT '{}',
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS resources (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			domain TEXT NOT NULL,
			type TEXT NOT NULL,
			org_group TEXT NOT NULL DEFAULT '',
			org_project TEXT NOT NULL DEFAULT '',
			org_env TEXT NOT NULL DEFAULT '',
			org_module TEXT NOT NULL DEFAULT '',
			owner TEXT NOT NULL DEFAULT '',
			total REAL NOT NULL DEFAULT 0,
			allocated REAL NOT NULL DEFAULT 0,
			unit TEXT NOT NULL DEFAULT '',
			tags TEXT NOT NULL DEFAULT '[]',
			threshold_low REAL NOT NULL DEFAULT 40,
			threshold_high REAL NOT NULL DEFAULT 80,
			target_headroom_days INTEGER NOT NULL DEFAULT 30,
			safety_margin REAL NOT NULL DEFAULT 0.9,
			external_id TEXT NOT NULL DEFAULT '',
			source_id TEXT NOT NULL DEFAULT '',
			query TEXT NOT NULL DEFAULT '',
			window TEXT NOT NULL DEFAULT '30d',
			step TEXT NOT NULL DEFAULT '1h',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_resources_source_id ON resources(source_id)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL UNIQUE COLLATE NOCASE,
			display_name TEXT NOT NULL DEFAULT '',
			email TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL DEFAULT '',
			role TEXT NOT NULL DEFAULT 'viewer',
			source TEXT NOT NULL DEFAULT 'local',
			enabled INTEGER NOT NULL DEFAULT 1,
			last_login_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_users_username ON users(username)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			token_hash TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL DEFAULT '',
			user_agent TEXT NOT NULL DEFAULT '',
			ip TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions(expires_at)`,
		`CREATE TABLE IF NOT EXISTS audit_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			at TEXT NOT NULL,
			actor_id TEXT NOT NULL DEFAULT '',
			actor_name TEXT NOT NULL DEFAULT '',
			action TEXT NOT NULL,
			target TEXT NOT NULL DEFAULT '',
			detail TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_events_at ON audit_events(at)`,
		`CREATE TABLE IF NOT EXISTS reviews (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'draft',
			owner TEXT NOT NULL DEFAULT '',
			reviewer TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			due_date TEXT NOT NULL DEFAULT '',
			summary TEXT NOT NULL DEFAULT '',
			action TEXT NOT NULL DEFAULT 'observe',
			resource_ids TEXT NOT NULL DEFAULT '[]',
			impact TEXT NOT NULL DEFAULT '{}',
			evidence TEXT NOT NULL DEFAULT '[]',
			timeline TEXT NOT NULL DEFAULT '[]',
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_reviews_status ON reviews(status)`,
		`CREATE INDEX IF NOT EXISTS idx_reviews_created_at ON reviews(created_at)`,
		`CREATE TABLE IF NOT EXISTS resource_snapshots (
			resource_id TEXT NOT NULL,
			date TEXT NOT NULL,
			p95 REAL NOT NULL,
			max REAL NOT NULL,
			used REAL NOT NULL DEFAULT 0,
			total REAL NOT NULL DEFAULT 0,
			allocated REAL NOT NULL DEFAULT 0,
			water_level REAL NOT NULL DEFAULT 0,
			level TEXT NOT NULL DEFAULT 'unknown',
			headroom_days INTEGER NOT NULL DEFAULT 0,
			data_quality TEXT NOT NULL DEFAULT '',
			recorded_at TEXT NOT NULL,
			PRIMARY KEY(resource_id, date)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_resource_snapshots_date ON resource_snapshots(date)`,
		`CREATE TABLE IF NOT EXISTS task_runs (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL,
			trigger TEXT NOT NULL,
			status TEXT NOT NULL,
			started_at TEXT NOT NULL,
			finished_at TEXT NOT NULL DEFAULT '',
			duration_ms INTEGER NOT NULL DEFAULT 0,
			resources INTEGER NOT NULL DEFAULT 0,
			message TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_task_runs_started_at ON task_runs(started_at)`,
		`CREATE INDEX IF NOT EXISTS idx_task_runs_kind_started_at ON task_runs(kind, started_at)`,
		`CREATE TABLE IF NOT EXISTS report_archives (
			id TEXT PRIMARY KEY,
			title TEXT NOT NULL,
			period TEXT NOT NULL,
			generated_at TEXT NOT NULL,
			summary TEXT NOT NULL DEFAULT '',
			markdown TEXT NOT NULL DEFAULT '',
			html TEXT NOT NULL DEFAULT '',
			delivery_status TEXT NOT NULL DEFAULT 'not_configured',
			delivery_message TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_report_archives_generated_at ON report_archives(generated_at)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	// v0.4.1 keeps connector-specific fields in a JSON map. Existing v0.4
	// databases get the column without losing their configured URL or secrets.
	var hasOptions int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('sources') WHERE name = 'options'`).Scan(&hasOptions); err != nil {
		return fmt.Errorf("inspect sources schema: %w", err)
	}
	if hasOptions == 0 {
		if _, err := s.db.Exec(`ALTER TABLE sources ADD COLUMN options TEXT NOT NULL DEFAULT '{}'`); err != nil {
			return fmt.Errorf("add sources.options: %w", err)
		}
	}
	// v0.12 adds the upstream identity used for reconciliation. Existing rows
	// keep an empty value and are still matched by local ID.
	var hasExternal int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('resources') WHERE name = 'external_id'`).Scan(&hasExternal); err != nil {
		return fmt.Errorf("inspect resources schema: %w", err)
	}
	if hasExternal == 0 {
		if _, err := s.db.Exec(`ALTER TABLE resources ADD COLUMN external_id TEXT NOT NULL DEFAULT ''`); err != nil {
			return fmt.Errorf("add resources.external_id: %w", err)
		}
	}
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_resources_external_id ON resources(external_id)`); err != nil {
		return fmt.Errorf("index resources.external_id: %w", err)
	}
	return nil
}

func (s *Store) Empty(ctx context.Context) (bool, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM sources) + (SELECT COUNT(*) FROM resources)`).Scan(&n); err != nil {
		return false, err
	}
	return n == 0, nil
}

func (s *Store) ListSources(ctx context.Context) ([]model.SourceConfig, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, kind, url, username_env, password_env, timeout, options, enabled, created_at, updated_at
		FROM sources ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.SourceConfig, 0)
	for rows.Next() {
		var src model.SourceConfig
		var enabled int
		var options string
		if err := rows.Scan(&src.ID, &src.Name, &src.Kind, &src.URL, &src.UsernameEnv, &src.PasswordEnv, &src.Timeout, &options, &enabled, &src.CreatedAt, &src.UpdatedAt); err != nil {
			return nil, err
		}
		src.Options = decodeOptions(options)
		src.Enabled = enabled != 0
		out = append(out, src)
	}
	return out, rows.Err()
}

func (s *Store) GetSource(ctx context.Context, id string) (model.SourceConfig, error) {
	var src model.SourceConfig
	var enabled int
	var options string
	err := s.db.QueryRowContext(ctx, `SELECT id, name, kind, url, username_env, password_env, timeout, options, enabled, created_at, updated_at
		FROM sources WHERE id = ?`, id).
		Scan(&src.ID, &src.Name, &src.Kind, &src.URL, &src.UsernameEnv, &src.PasswordEnv, &src.Timeout, &options, &enabled, &src.CreatedAt, &src.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return model.SourceConfig{}, ErrNotFound
	}
	if err != nil {
		return model.SourceConfig{}, err
	}
	src.Options = decodeOptions(options)
	src.Enabled = enabled != 0
	return src, nil
}

// UpsertSource creates or replaces a source definition. CreatedAt is kept for
// existing rows; UpdatedAt is always refreshed.
func (s *Store) UpsertSource(ctx context.Context, src model.SourceConfig) (model.SourceConfig, error) {
	src = normalizeSource(src)
	if err := ValidateSource(src); err != nil {
		return model.SourceConfig{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if src.CreatedAt == "" {
		src.CreatedAt = now
	}
	src.UpdatedAt = now
	enabled := 0
	if src.Enabled {
		enabled = 1
	}
	options, _ := json.Marshal(src.Options)
	_, err := s.db.ExecContext(ctx, `INSERT INTO sources
		(id, name, kind, url, username_env, password_env, timeout, options, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name, kind = excluded.kind, url = excluded.url,
			username_env = excluded.username_env, password_env = excluded.password_env,
			timeout = excluded.timeout, options = excluded.options, enabled = excluded.enabled, updated_at = excluded.updated_at`,
		src.ID, src.Name, src.Kind, src.URL, src.UsernameEnv, src.PasswordEnv, src.Timeout, string(options), enabled, src.CreatedAt, src.UpdatedAt)
	if err != nil {
		return model.SourceConfig{}, err
	}
	// Read back so callers get the persisted createdAt for an upsert.
	return s.GetSource(ctx, src.ID)
}

func (s *Store) DeleteSource(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `DELETE FROM sources WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	// Keep resource inventory useful: deleting a source detaches its bindings
	// instead of deleting the resources that pointed at it.
	if _, err := tx.ExecContext(ctx, `UPDATE resources SET source_id = '', query = '', updated_at = ? WHERE source_id = ?`, time.Now().UTC().Format(time.RFC3339), id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListResourceSpecs(ctx context.Context) ([]model.ResourceSpec, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, domain, type, org_group, org_project, org_env, org_module,
		owner, total, allocated, unit, tags, threshold_low, threshold_high, target_headroom_days,
		safety_margin, external_id, source_id, query, window, step, created_at, updated_at
		FROM resources ORDER BY org_group, org_project, org_module, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.ResourceSpec, 0)
	for rows.Next() {
		spec, err := scanResource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, spec)
	}
	return out, rows.Err()
}

func (s *Store) GetResourceSpec(ctx context.Context, id string) (model.ResourceSpec, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, name, domain, type, org_group, org_project, org_env, org_module,
		owner, total, allocated, unit, tags, threshold_low, threshold_high, target_headroom_days,
		safety_margin, external_id, source_id, query, window, step, created_at, updated_at
		FROM resources WHERE id = ?`, id)
	spec, err := scanResource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ResourceSpec{}, ErrNotFound
	}
	return spec, err
}

// GetResourceSpecByExternalID resolves the upstream identity. Reconciliation
// uses it before falling back to the local ID, so a renamed object updates its
// existing row instead of creating a second one.
func (s *Store) GetResourceSpecByExternalID(ctx context.Context, externalID string) (model.ResourceSpec, error) {
	if externalID == "" {
		return model.ResourceSpec{}, ErrNotFound
	}
	row := s.db.QueryRowContext(ctx, `SELECT id, name, domain, type, org_group, org_project, org_env, org_module,
		owner, total, allocated, unit, tags, threshold_low, threshold_high, target_headroom_days,
		safety_margin, external_id, source_id, query, window, step, created_at, updated_at
		FROM resources WHERE external_id = ?`, externalID)
	spec, err := scanResource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ResourceSpec{}, ErrNotFound
	}
	return spec, err
}

type scanner interface {
	Scan(dest ...any) error
}

func scanResource(row scanner) (model.ResourceSpec, error) {
	var spec model.ResourceSpec
	var tags string
	var targetHeadroom int
	if err := row.Scan(&spec.ID, &spec.Name, &spec.Domain, &spec.Type, &spec.Org.Group, &spec.Org.Project,
		&spec.Org.Env, &spec.Org.Module, &spec.Owner, &spec.Total, &spec.Allocated, &spec.Unit, &tags,
		&spec.Threshold.Low, &spec.Threshold.High, &targetHeadroom, &spec.SafetyMargin, &spec.ExternalID, &spec.SourceID,
		&spec.Query, &spec.Window, &spec.Step, &spec.CreatedAt, &spec.UpdatedAt); err != nil {
		return model.ResourceSpec{}, err
	}
	spec.Threshold.TargetHeadroomDays = targetHeadroom
	if tags != "" {
		_ = json.Unmarshal([]byte(tags), &spec.Tags)
	}
	if spec.Tags == nil {
		spec.Tags = []string{}
	}
	return spec, nil
}

// ValidationError marks operator-facing validation failures so the HTTP layer
// can answer 400 instead of 500 regardless of the message language.
type ValidationError struct{ Message string }

func (e ValidationError) Error() string { return e.Message }

func (s *Store) UpsertResourceSpec(ctx context.Context, spec model.ResourceSpec) (model.ResourceSpec, error) {
	spec = normalizeResource(spec)
	if err := ValidateResourceSpec(spec); err != nil {
		return model.ResourceSpec{}, ValidationError{Message: err.Error()}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if spec.CreatedAt == "" {
		spec.CreatedAt = now
	}
	spec.UpdatedAt = now
	tags, _ := json.Marshal(spec.Tags)
	_, err := s.db.ExecContext(ctx, `INSERT INTO resources
		(id, name, domain, type, org_group, org_project, org_env, org_module, owner, total, allocated,
		 unit, tags, threshold_low, threshold_high, target_headroom_days, safety_margin, external_id, source_id,
		 query, window, step, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name, domain = excluded.domain, type = excluded.type,
			org_group = excluded.org_group, org_project = excluded.org_project,
			org_env = excluded.org_env, org_module = excluded.org_module, owner = excluded.owner,
			total = excluded.total, allocated = excluded.allocated, unit = excluded.unit,
			tags = excluded.tags, threshold_low = excluded.threshold_low, threshold_high = excluded.threshold_high,
			target_headroom_days = excluded.target_headroom_days, safety_margin = excluded.safety_margin,
			external_id = excluded.external_id,
			source_id = excluded.source_id, query = excluded.query, window = excluded.window,
			step = excluded.step, updated_at = excluded.updated_at`,
		spec.ID, spec.Name, spec.Domain, spec.Type, spec.Org.Group, spec.Org.Project, spec.Org.Env,
		spec.Org.Module, spec.Owner, spec.Total, spec.Allocated, spec.Unit, string(tags),
		spec.Threshold.Low, spec.Threshold.High, spec.Threshold.TargetHeadroomDays, spec.SafetyMargin,
		spec.ExternalID, spec.SourceID, spec.Query, spec.Window, spec.Step, spec.CreatedAt, spec.UpdatedAt)
	if err != nil {
		return model.ResourceSpec{}, err
	}
	return s.GetResourceSpec(ctx, spec.ID)
}

func (s *Store) DeleteResourceSpec(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM resources WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM resource_snapshots WHERE resource_id = ?`, id); err != nil {
		return err
	}
	return nil
}

// SaveResourceSnapshots upserts daily snapshot rows in one transaction and
// applies retention in the same transaction. The collector calls this after a
// successful read; a failed read never overwrites a good historical row.
func (s *Store) SaveResourceSnapshots(ctx context.Context, points []model.ResourceSnapshot, retentionDays int) error {
	if retentionDays <= 0 {
		retentionDays = 90
	}
	if retentionDays > 3650 {
		retentionDays = 3650
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO resource_snapshots
		(resource_id, date, p95, max, used, total, allocated, water_level, level, headroom_days, data_quality, recorded_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(resource_id, date) DO UPDATE SET
			p95 = excluded.p95, max = excluded.max,
			used = ROUND(resource_snapshots.total * excluded.p95 / 100.0, 1),
			water_level = excluded.water_level, level = excluded.level,
			headroom_days = excluded.headroom_days, data_quality = excluded.data_quality,
			recorded_at = excluded.recorded_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, p := range points {
		if p.ResourceID == "" || p.Date == "" {
			continue
		}
		level := p.Level
		if level == "" {
			level = model.LevelUnknown
		}
		recordedAt := p.RecordedAt
		if recordedAt == "" {
			recordedAt = time.Now().UTC().Format(time.RFC3339)
		}
		if _, err := stmt.ExecContext(ctx, p.ResourceID, p.Date, p.P95, p.Max, p.Used, p.Total, p.Allocated,
			p.WaterLevel, string(level), p.HeadroomDays, p.DataQuality, recordedAt); err != nil {
			return err
		}
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays).Format("2006-01-02")
	if _, err := tx.ExecContext(ctx, `DELETE FROM resource_snapshots WHERE date < ?`, cutoff); err != nil {
		return err
	}
	return tx.Commit()
}

// CreateTaskRun records a task before work starts so a crash leaves a
// visible running row rather than a silent gap.
func (s *Store) CreateTaskRun(ctx context.Context, run model.TaskRun) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO task_runs
		(id, kind, trigger, status, started_at, finished_at, duration_ms, resources, message)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		run.ID, run.Kind, run.Trigger, run.Status, run.StartedAt, run.FinishedAt,
		run.DurationMs, run.Resources, run.Message)
	return err
}

// FinishTaskRun writes the terminal state of a run.
func (s *Store) FinishTaskRun(ctx context.Context, run model.TaskRun) error {
	res, err := s.db.ExecContext(ctx, `UPDATE task_runs SET status = ?, finished_at = ?,
		duration_ms = ?, resources = ?, message = ? WHERE id = ?`,
		run.Status, run.FinishedAt, run.DurationMs, run.Resources, run.Message, run.ID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	// Task history is an audit aid, not an archive: keep it bounded so a
	// long-running instance does not grow the SQLite file forever. The bound
	// comes from settings (default 500 rows, about two years of daily runs).
	_, _ = s.db.ExecContext(ctx, `DELETE FROM task_runs WHERE id NOT IN (
		SELECT id FROM task_runs ORDER BY started_at DESC, id DESC LIMIT ?)`, s.taskHistoryLimit(ctx))
	return nil
}

const (
	defaultTaskHistoryLimit = 500
	minTaskHistoryLimit     = 50
	maxTaskHistoryLimit     = 5000
)

// taskHistoryLimit reads the configured bound, falling back to the default
// when settings are unavailable or out of range.
func (s *Store) taskHistoryLimit(ctx context.Context) int {
	settings, err := s.GetSettings(ctx)
	if err != nil {
		return defaultTaskHistoryLimit
	}
	limit := settings.TaskHistoryLimit
	if limit < minTaskHistoryLimit || limit > maxTaskHistoryLimit {
		return defaultTaskHistoryLimit
	}
	return limit
}

// PruneTaskRuns trims task_runs to limit newest rows and returns how many
// rows were removed. Used when settings are saved so lowering the bound takes
// effect immediately instead of waiting for the next task run.
func (s *Store) PruneTaskRuns(ctx context.Context, limit int) (int64, error) {
	if limit < minTaskHistoryLimit || limit > maxTaskHistoryLimit {
		limit = defaultTaskHistoryLimit
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM task_runs WHERE id NOT IN (
		SELECT id FROM task_runs ORDER BY started_at DESC, id DESC LIMIT ?)`, limit)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListTaskRuns returns newest first.
func (s *Store) ListTaskRuns(ctx context.Context, limit int) ([]model.TaskRun, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, trigger, status, started_at,
		finished_at, duration_ms, resources, message FROM task_runs
		ORDER BY started_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.TaskRun, 0)
	for rows.Next() {
		var run model.TaskRun
		if err := rows.Scan(&run.ID, &run.Kind, &run.Trigger, &run.Status, &run.StartedAt,
			&run.FinishedAt, &run.DurationMs, &run.Resources, &run.Message); err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

// LatestTaskRun returns the most recent run of a kind, if any.
func (s *Store) LatestTaskRun(ctx context.Context, kind string) (model.TaskRun, error) {
	var run model.TaskRun
	err := s.db.QueryRowContext(ctx, `SELECT id, kind, trigger, status, started_at,
		finished_at, duration_ms, resources, message FROM task_runs
		WHERE kind = ? ORDER BY started_at DESC, id DESC LIMIT 1`, kind).
		Scan(&run.ID, &run.Kind, &run.Trigger, &run.Status, &run.StartedAt,
			&run.FinishedAt, &run.DurationMs, &run.Resources, &run.Message)
	if errors.Is(err, sql.ErrNoRows) {
		return model.TaskRun{}, ErrNotFound
	}
	if err != nil {
		return model.TaskRun{}, err
	}
	return run, nil
}

// ListResourceSnapshots returns daily rows in chronological order. The
// retention window is applied by the caller; this method only bounds the read.
// ListSnapshotSeries returns all snapshots in the retention window in one
// query, grouped by resource. The collector uses this to avoid one query per
// resource on every refresh.
func (s *Store) ListSnapshotSeries(ctx context.Context, days int) (map[string][]model.ResourceSnapshot, error) {
	if days <= 0 {
		days = 90
	}
	if days > 3650 {
		days = 3650
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02")
	rows, err := s.db.QueryContext(ctx, `SELECT resource_id, date, p95, max, used, total, allocated,
		water_level, level, headroom_days, data_quality, recorded_at
		FROM resource_snapshots WHERE date >= ? ORDER BY resource_id, date`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string][]model.ResourceSnapshot)
	for rows.Next() {
		var p model.ResourceSnapshot
		var level string
		if err := rows.Scan(&p.ResourceID, &p.Date, &p.P95, &p.Max, &p.Used, &p.Total, &p.Allocated,
			&p.WaterLevel, &level, &p.HeadroomDays, &p.DataQuality, &p.RecordedAt); err != nil {
			return nil, err
		}
		p.Level = model.Level(level)
		out[p.ResourceID] = append(out[p.ResourceID], p)
	}
	return out, rows.Err()
}

func (s *Store) ListResourceSnapshots(ctx context.Context, resourceID string, days int) ([]model.ResourceSnapshot, error) {
	if days <= 0 {
		days = 90
	}
	if days > 3650 {
		days = 3650
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -days).Format("2006-01-02")
	rows, err := s.db.QueryContext(ctx, `SELECT resource_id, date, p95, max, used, total, allocated,
		water_level, level, headroom_days, data_quality, recorded_at
		FROM resource_snapshots WHERE resource_id = ? AND date >= ? ORDER BY date`, resourceID, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.ResourceSnapshot, 0)
	for rows.Next() {
		var p model.ResourceSnapshot
		var level string
		if err := rows.Scan(&p.ResourceID, &p.Date, &p.P95, &p.Max, &p.Used, &p.Total, &p.Allocated,
			&p.WaterLevel, &level, &p.HeadroomDays, &p.DataQuality, &p.RecordedAt); err != nil {
			return nil, err
		}
		p.Level = model.Level(level)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetSettings(ctx context.Context) (model.Settings, error) {
	out := model.Settings{
		OrgName: "示例集团", RefreshSeconds: 30, DefaultTheme: "light",
		RetentionDays: 90, DefaultHeadroom: 30,
		SnapshotHour: 2, ReportHour: 8, WeeklyReportEnabled: true,
		ReportWebhookEnv: "TIDEMARGIN_REPORT_WEBHOOK", ReportWebhookKind: "feishu",
		TaskHistoryLimit: defaultTaskHistoryLimit,
	}
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return out, err
		}
		switch key {
		case "orgName":
			out.OrgName = value
		case "refreshSeconds":
			out.RefreshSeconds, _ = strconv.Atoi(value)
		case "defaultTheme":
			out.DefaultTheme = value
		case "retentionDays":
			out.RetentionDays, _ = strconv.Atoi(value)
		case "defaultHeadroomDays":
			out.DefaultHeadroom, _ = strconv.Atoi(value)
		case "snapshotHour":
			out.SnapshotHour, _ = strconv.Atoi(value)
		case "reportHour":
			out.ReportHour, _ = strconv.Atoi(value)
		case "weeklyReportEnabled":
			out.WeeklyReportEnabled, _ = strconv.ParseBool(value)
		case "reportWebhookEnv":
			out.ReportWebhookEnv = value
		case "reportWebhookKind":
			out.ReportWebhookKind = value
		case "inventorySyncMinutes":
			out.InventorySyncMinutes, _ = strconv.Atoi(value)
		case "taskHistoryLimit":
			out.TaskHistoryLimit, _ = strconv.Atoi(value)
		}
	}
	return out, rows.Err()
}

func (s *Store) SaveSettings(ctx context.Context, settings model.Settings) (model.Settings, error) {
	settings = normalizeSettings(settings)
	if err := ValidateSettings(settings); err != nil {
		return model.Settings{}, ValidationError{Message: err.Error()}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return model.Settings{}, err
	}
	defer tx.Rollback()
	values := map[string]string{
		"orgName":              settings.OrgName,
		"refreshSeconds":       strconv.Itoa(settings.RefreshSeconds),
		"defaultTheme":         settings.DefaultTheme,
		"retentionDays":        strconv.Itoa(settings.RetentionDays),
		"defaultHeadroomDays":  strconv.Itoa(settings.DefaultHeadroom),
		"snapshotHour":         strconv.Itoa(settings.SnapshotHour),
		"reportHour":           strconv.Itoa(settings.ReportHour),
		"weeklyReportEnabled":  strconv.FormatBool(settings.WeeklyReportEnabled),
		"reportWebhookEnv":     settings.ReportWebhookEnv,
		"reportWebhookKind":    settings.ReportWebhookKind,
		"inventorySyncMinutes": strconv.Itoa(settings.InventorySyncMinutes),
		"taskHistoryLimit":     strconv.Itoa(settings.TaskHistoryLimit),
	}
	for key, value := range values {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES(?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value); err != nil {
			return model.Settings{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return model.Settings{}, err
	}
	return settings, nil
}

// SeedFromConfig imports a capacity.yaml into an empty database. It is used on
// first boot; it never overwrites an existing installation.
func (s *Store) SeedFromConfig(ctx context.Context, cfg *config.Config) error {
	if cfg == nil {
		return errors.New("nil config")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM sources) + (SELECT COUNT(*) FROM resources)`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrNotEmpty
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, cs := range cfg.Sources {
		src := normalizeSource(model.SourceConfig{
			ID: cs.ID, Name: cs.Name, Kind: cs.Kind, URL: cs.URL,
			UsernameEnv: cs.UsernameEnv, PasswordEnv: cs.PasswordEnv,
			Timeout: cs.Timeout, Options: map[string]string{}, Enabled: true,
		})
		enabled := 0
		if src.Enabled {
			enabled = 1
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO sources
			(id, name, kind, url, username_env, password_env, timeout, enabled, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			src.ID, src.Name, src.Kind, src.URL, src.UsernameEnv, src.PasswordEnv, src.Timeout, enabled, now, now); err != nil {
			return err
		}
	}
	for _, cr := range cfg.Resources {
		spec := normalizeResource(model.ResourceSpec{
			ID: cr.ID, Name: cr.Name, Domain: cr.Domain, Type: cr.Type,
			Org:   model.Org{Group: cr.Org.Group, Project: cr.Org.Project, Env: cr.Org.Env, Module: cr.Org.Module},
			Owner: cr.Owner, Total: cr.Total, Allocated: cr.Allocated, Unit: cr.Unit, Tags: cr.Tags,
			Threshold:    model.Threshold{Low: cr.Threshold.Low, High: cr.Threshold.High, TargetHeadroomDays: cr.Threshold.TargetHeadroomDays},
			SafetyMargin: cr.SafetyMargin, SourceID: cr.Source, Query: cr.Query, Window: cr.Window, Step: cr.Step,
		})
		tags, _ := json.Marshal(spec.Tags)
		if _, err := tx.ExecContext(ctx, `INSERT INTO resources
			(id, name, domain, type, org_group, org_project, org_env, org_module, owner, total, allocated,
			 unit, tags, threshold_low, threshold_high, target_headroom_days, safety_margin, source_id,
			 query, window, step, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			spec.ID, spec.Name, spec.Domain, spec.Type, spec.Org.Group, spec.Org.Project, spec.Org.Env,
			spec.Org.Module, spec.Owner, spec.Total, spec.Allocated, spec.Unit, string(tags),
			spec.Threshold.Low, spec.Threshold.High, spec.Threshold.TargetHeadroomDays, spec.SafetyMargin,
			spec.SourceID, spec.Query, spec.Window, spec.Step, now, now); err != nil {
			return err
		}
	}
	settings := normalizeSettings(model.Settings{
		OrgName: firstGroup(cfg.Resources), RefreshSeconds: 30, DefaultTheme: "light",
		RetentionDays: 90, DefaultHeadroom: 30,
	})
	for key, value := range map[string]string{
		"orgName": settings.OrgName, "refreshSeconds": "30", "defaultTheme": settings.DefaultTheme,
		"retentionDays": "90", "defaultHeadroomDays": "30",
		"snapshotHour": "2", "reportHour": "8", "weeklyReportEnabled": "true",
		"reportWebhookEnv": "TIDEMARGIN_REPORT_WEBHOOK", "reportWebhookKind": "feishu",
	} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES(?, ?)`, key, value); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func firstGroup(resources []config.Resource) string {
	for _, r := range resources {
		if r.Org.Group != "" {
			return r.Org.Group
		}
	}
	return "示例集团"
}

func normalizeSource(src model.SourceConfig) model.SourceConfig {
	if src.Options == nil {
		src.Options = map[string]string{}
	}
	src.ID = strings.TrimSpace(src.ID)
	src.Name = strings.TrimSpace(src.Name)
	src.Kind = strings.TrimSpace(src.Kind)
	src.URL = strings.TrimSpace(src.URL)
	src.UsernameEnv = strings.TrimSpace(src.UsernameEnv)
	src.PasswordEnv = strings.TrimSpace(src.PasswordEnv)
	src.Timeout = strings.TrimSpace(src.Timeout)
	if src.Name == "" {
		src.Name = src.ID
	}
	if src.Kind == "" {
		src.Kind = "prometheus"
	}
	if src.Timeout == "" {
		src.Timeout = "12s"
	}
	return src
}

func normalizeResource(spec model.ResourceSpec) model.ResourceSpec {
	spec.ID = strings.TrimSpace(spec.ID)
	spec.Name = strings.TrimSpace(spec.Name)
	spec.Domain = strings.TrimSpace(spec.Domain)
	spec.Type = strings.TrimSpace(spec.Type)
	spec.Owner = strings.TrimSpace(spec.Owner)
	spec.Unit = strings.TrimSpace(spec.Unit)
	spec.SourceID = strings.TrimSpace(spec.SourceID)
	spec.Query = strings.TrimSpace(spec.Query)
	spec.Window = strings.TrimSpace(spec.Window)
	spec.Step = strings.TrimSpace(spec.Step)
	if spec.Name == "" {
		spec.Name = spec.ID
	}
	if spec.Window == "" {
		spec.Window = "30d"
	}
	if spec.Step == "" {
		spec.Step = "1h"
	}
	if spec.Threshold.Low == 0 && spec.Threshold.High == 0 {
		spec.Threshold.Low = 40
		spec.Threshold.High = 80
	}
	if spec.Threshold.TargetHeadroomDays == 0 {
		spec.Threshold.TargetHeadroomDays = 30
	}
	if spec.SafetyMargin == 0 {
		spec.SafetyMargin = 0.9
	}
	if spec.Tags == nil {
		spec.Tags = []string{}
	}
	return spec
}

func decodeOptions(raw string) map[string]string {
	out := map[string]string{}
	if raw == "" {
		return out
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]string{}
	}
	if out == nil {
		return map[string]string{}
	}
	return out
}

func normalizeSettings(settings model.Settings) model.Settings {
	settings.OrgName = strings.TrimSpace(settings.OrgName)
	if settings.OrgName == "" {
		settings.OrgName = "示例集团"
	}
	if settings.RefreshSeconds == 0 {
		settings.RefreshSeconds = 30
	}
	if settings.DefaultTheme == "" {
		settings.DefaultTheme = "light"
	}
	if settings.RetentionDays == 0 {
		settings.RetentionDays = 90
	}
	if settings.DefaultHeadroom == 0 {
		settings.DefaultHeadroom = 30
	}
	if settings.ReportWebhookEnv == "" {
		settings.ReportWebhookEnv = "TIDEMARGIN_REPORT_WEBHOOK"
	}
	if settings.ReportWebhookKind == "" {
		settings.ReportWebhookKind = "feishu"
	}
	if settings.TaskHistoryLimit == 0 {
		settings.TaskHistoryLimit = defaultTaskHistoryLimit
	}
	return settings
}

// ValidateSource checks the fields that would otherwise fail at query time.
func ValidateSource(src model.SourceConfig) error {
	if src.ID == "" {
		return errors.New("source id is required")
	}
	if src.Name == "" {
		return errors.New("source name is required")
	}
	if src.Kind == "" {
		return errors.New("source kind is required")
	}
	if src.URL == "" {
		return errors.New("source url is required")
	}
	u, err := url.Parse(src.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("source url must be an http(s) URL")
	}
	if _, err := config.ParseWindow(src.Timeout); err != nil {
		return fmt.Errorf("source timeout: %w", err)
	}
	return nil
}

// ValidateResourceSpec checks inventory semantics. Source existence is checked
// by the API because it needs the store context.
func ValidateResourceSpec(spec model.ResourceSpec) error {
	if spec.ID == "" {
		return errors.New("资源 ID 不能为空")
	}
	if spec.Name == "" {
		return errors.New("资源名称不能为空")
	}
	if spec.Domain == "" || spec.Type == "" {
		return errors.New("资源域和类型不能为空")
	}
	// Total 0 means "ownership only" for inventory-discovered resources (a
	// namespace without a quota, a CMDB row without capacity); water-level
	// math guards against dividing by it. Negative numbers are still invalid.
	if spec.Total < 0 {
		return errors.New("总容量不能为负数")
	}
	if spec.Allocated < 0 {
		return errors.New("已分配容量不能为负数")
	}
	if spec.Unit == "" {
		return errors.New("单位不能为空")
	}
	if spec.Threshold.Low < 0 || spec.Threshold.High > 100 || spec.Threshold.Low >= spec.Threshold.High {
		return errors.New("阈值需满足 0 ≤ 低水位 < 高水位 ≤ 100")
	}
	if spec.Threshold.TargetHeadroomDays <= 0 {
		return errors.New("目标余量天数必须大于 0")
	}
	if spec.SafetyMargin <= 0 || spec.SafetyMargin > 1 {
		return errors.New("安全余量需在 (0, 1] 区间，例如 0.9")
	}
	if spec.SourceID == "" && spec.Query != "" {
		return errors.New("填写查询语句前请先选择数据源")
	}
	if spec.SourceID != "" && spec.Query == "" {
		return errors.New("选择数据源后必须填写查询语句")
	}
	window, err := config.ParseWindow(spec.Window)
	if err != nil {
		return fmt.Errorf("window: %w", err)
	}
	step, err := config.ParseWindow(spec.Step)
	if err != nil {
		return fmt.Errorf("step: %w", err)
	}
	if step > window {
		return errors.New("步长不能大于统计窗口")
	}
	return nil
}

// ValidateSettings checks instance-level preferences.
func ValidateSettings(settings model.Settings) error {
	if settings.OrgName == "" {
		return errors.New("组织名称不能为空")
	}
	if settings.RefreshSeconds < 5 || settings.RefreshSeconds > 3600 {
		return errors.New("刷新间隔需在 5–3600 秒之间")
	}
	if settings.DefaultTheme != "dark" && settings.DefaultTheme != "light" {
		return errors.New("默认主题只能是浅色或深色")
	}
	if settings.RetentionDays < 1 || settings.RetentionDays > 3650 {
		return errors.New("数据保留天数需在 1–3650 天之间")
	}
	if settings.DefaultHeadroom < 1 || settings.DefaultHeadroom > 365 {
		return errors.New("默认目标余量需在 1–365 天之间")
	}
	if settings.SnapshotHour < 0 || settings.SnapshotHour > 23 {
		return errors.New("每日快照小时需在 0–23 之间")
	}
	if settings.ReportHour < 0 || settings.ReportHour > 23 {
		return errors.New("周报生成小时需在 0–23 之间")
	}
	switch settings.ReportWebhookKind {
	case "", "feishu", "slack", "json":
	default:
		return errors.New("Webhook 类型只能是飞书、Slack 或通用 JSON")
	}
	if settings.InventorySyncMinutes != 0 && (settings.InventorySyncMinutes < 5 || settings.InventorySyncMinutes > 1440) {
		return errors.New("清单自动同步间隔需为 0（关闭）或 5–1440 分钟")
	}
	if settings.TaskHistoryLimit < minTaskHistoryLimit || settings.TaskHistoryLimit > maxTaskHistoryLimit {
		return fmt.Errorf("任务历史保留条数需在 %d–%d 之间", minTaskHistoryLimit, maxTaskHistoryLimit)
	}
	if settings.ReportWebhookEnv != "" {
		for _, ch := range settings.ReportWebhookEnv {
			if !(ch == '_' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9') {
				return errors.New("Webhook 环境变量名只能包含大写字母、数字和下划线")
			}
		}
	}
	return nil
}
