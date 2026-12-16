// Package tasks runs the small set of operational jobs that keep the capacity
// evidence fresh. It deliberately stays independent of HTTP and SQLite: the
// runner depends on narrow interfaces so the scheduler and the manual "run
// now" button exercise exactly the same path.
package tasks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/fadewalk/tidemargin/internal/model"
)

const (
	// SnapshotKind refreshes every source and writes the daily snapshot rows as
	// a side effect of the normal collection path.
	SnapshotKind = "snapshot_daily"
	// ReportKind generates and archives the weekly capacity review.
	ReportKind = "report_weekly"
	// InventorySyncKind reconciles inventory connections on a schedule. Each
	// scheduled run writes one row per source so a failing CMDB is visible in
	// the task history.
	InventorySyncKind = "inventory_sync"
	// DefaultHour is the local server hour for the daily snapshot job.
	DefaultHour = 2
)

// ErrBusy means another task is already running in this process.
var ErrBusy = errors.New("a capacity task is already running")

// Provider is the narrow read side the task needs. Refresh must bypass the
// short-lived page cache.
type Provider interface {
	Refresh(ctx context.Context) model.Dataset
}

// Store is the persistence seam for task history.
type Store interface {
	CreateTaskRun(ctx context.Context, run model.TaskRun) error
	FinishTaskRun(ctx context.Context, run model.TaskRun) error
	LatestTaskRun(ctx context.Context, kind string) (model.TaskRun, error)
}

// Runner executes tasks and serializes them so a manual run cannot race the
// nightly scheduler.
type Runner struct {
	provider Provider
	store    Store
	now      func() time.Time

	mu                sync.Mutex
	lastScheduledDate string

	hourMu sync.RWMutex
	hour   int
}

func NewRunner(provider Provider, store Store) *Runner {
	return &Runner{provider: provider, store: store, now: time.Now, hour: DefaultHour}
}

// NewID returns a sortable task id. It is exported so the weekly report
// scheduler records runs in the same format as snapshot runs.
func NewID(t time.Time) string { return newTaskID(t) }

// SetHour changes the daily snapshot hour for the next scheduler tick. The
// settings API calls this after a save, so the form is effective without a
// restart.
func (r *Runner) SetHour(hour int) {
	if r == nil {
		return
	}
	if hour < 0 || hour > 23 {
		hour = DefaultHour
	}
	r.hourMu.Lock()
	r.hour = hour
	r.hourMu.Unlock()
}

func (r *Runner) Hour() int {
	if r == nil {
		return DefaultHour
	}
	r.hourMu.RLock()
	defer r.hourMu.RUnlock()
	return r.hour
}

// RunSnapshot forces a source refresh and records the run. The snapshot write
// itself happens inside Provider.Refresh, which means the exact same code path
// serves a manual refresh and the scheduler.
func (r *Runner) RunSnapshot(ctx context.Context, trigger string) (model.TaskRun, error) {
	if r == nil || r.provider == nil || r.store == nil {
		return model.TaskRun{}, errors.New("task runner is not configured")
	}
	if trigger == "" {
		trigger = "manual"
	}
	if !r.mu.TryLock() {
		return model.TaskRun{}, ErrBusy
	}
	defer r.mu.Unlock()

	start := r.now()
	run := model.TaskRun{
		ID:        newTaskID(start),
		Kind:      SnapshotKind,
		Trigger:   trigger,
		Status:    "running",
		StartedAt: start.UTC().Format(time.RFC3339),
	}
	if err := r.store.CreateTaskRun(ctx, run); err != nil {
		return run, err
	}

	taskCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	ds := r.provider.Refresh(taskCtx)

	finish := r.now()
	run.FinishedAt = finish.UTC().Format(time.RFC3339)
	run.DurationMs = finish.Sub(start).Milliseconds()
	run.Resources = len(ds.Resources)
	valid, unknown := 0, 0
	for _, res := range ds.Resources {
		if len(res.Series) > 0 && res.DataQuality != "unknown" {
			valid++
		}
		if res.DataQuality == "unknown" {
			unknown++
		}
	}
	if err := taskCtx.Err(); err != nil {
		run.Status = "failed"
		run.Message = fmt.Sprintf("任务超时或取消：%v", err)
	} else {
		run.Status = "success"
		run.Message = fmt.Sprintf("已重算 %d 个资源，%d 个有有效序列，%d 个未知。", len(ds.Resources), valid, unknown)
	}
	if err := r.store.FinishTaskRun(context.WithoutCancel(ctx), run); err != nil {
		return run, err
	}
	return run, nil
}

// StartScheduler runs the daily snapshot job at the given local hour and
// catches up once after a restart. It retries a failed run three times with a
// short backoff, then waits for the next day instead of hammering a broken
// source every minute.
func (r *Runner) StartScheduler(ctx context.Context, hour int) {
	if r == nil {
		return
	}
	r.SetHour(hour)
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		r.scheduledTick(ctx, r.Hour())
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.scheduledTick(ctx, r.Hour())
			}
		}
	}()
}

func (r *Runner) scheduledTick(ctx context.Context, hour int) {
	now := r.now()
	if now.Hour() < hour {
		return
	}
	date := now.Format("2006-01-02")

	r.mu.Lock()
	if r.lastScheduledDate == date {
		r.mu.Unlock()
		return
	}
	r.lastScheduledDate = date
	r.mu.Unlock()

	// A restart after the scheduled hour should not duplicate a successful run.
	if latest, err := r.store.LatestTaskRun(ctx, SnapshotKind); err == nil && latest.Status == "success" {
		if started, err := time.Parse(time.RFC3339, latest.StartedAt); err == nil &&
			started.In(time.Local).Format("2006-01-02") == date {
			return
		}
	}

	for attempt := 1; attempt <= 3; attempt++ {
		run, err := r.RunSnapshot(ctx, "scheduler")
		if err == nil && run.Status == "success" {
			log.Printf("daily snapshot task %s succeeded on attempt %d", run.ID, attempt)
			return
		}
		if err != nil {
			log.Printf("daily snapshot task attempt %d failed: %v", attempt, err)
		} else {
			log.Printf("daily snapshot task attempt %d ended with %s: %s", attempt, run.Status, run.Message)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(attempt) * 2 * time.Second):
		}
	}
}

func newTaskID(now time.Time) string {
	buf := make([]byte, 2)
	_, _ = rand.Read(buf)
	return "TR-" + now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(buf)
}
