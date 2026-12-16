package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/tasks"
)

// errInventoryUpstream marks failures that came from the upstream system, so
// the HTTP layer can answer 502 instead of 500.
var errInventoryUpstream = errors.New("upstream inventory error")

// syncResponse is the result of one full reconciliation pass. Unlike import,
// sync walks every upstream object; objects that vanished upstream are not
// deleted but tagged "stale" so history and reviews keep pointing at a row.
type syncResponse struct {
	SourceID    string               `json:"sourceId"`
	SyncedAt    string               `json:"syncedAt"`
	Created     []model.ResourceSpec `json:"created"`
	Updated     []model.ResourceSpec `json:"updated"`
	Skipped     []importSkip         `json:"skipped"`
	MarkedStale []model.ResourceSpec `json:"markedStale"`
}

// syncConnection reconciles the whole catalog against one inventory source.
func (s *Server) syncConnection(w http.ResponseWriter, r *http.Request) {
	if !s.managedRequired(w) {
		return
	}
	conn, src, ok := s.inventoryConnector(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	out, err := s.runInventorySync(ctx, src, conn)
	if err != nil {
		if errors.Is(err, errInventoryUpstream) {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.appendAudit(r, "inventory.sync", src.ID, fmt.Sprintf("同步 %s：新建 %d、更新 %d、下线 %d、跳过 %d",
		src.Name, len(out.Created), len(out.Updated), len(out.MarkedStale), len(out.Skipped)))
	writeJSON(w, http.StatusOK, out)
}

// runInventorySync is shared by the HTTP handler and the scheduler. It never
// deletes: a resource whose upstream identity disappears is tagged stale, and
// the tag is removed again when the object comes back.
func (s *Server) runInventorySync(ctx context.Context, src model.SourceConfig, conn connector.InventoryConnector) (syncResponse, error) {
	specs, err := conn.Discover(ctx)
	if err != nil {
		return syncResponse{}, fmt.Errorf("%w：读取上游资源失败：%v", errInventoryUpstream, err)
	}
	out := syncResponse{
		SourceID:    src.ID,
		SyncedAt:    time.Now().UTC().Format(time.RFC3339),
		Created:     []model.ResourceSpec{},
		Updated:     []model.ResourceSpec{},
		Skipped:     []importSkip{},
		MarkedStale: []model.ResourceSpec{},
	}
	seen := make(map[string]bool, len(specs))
	changed := 0
	for _, spec := range specs {
		if spec.ExternalID != "" {
			seen[spec.ExternalID] = true
		}
		saved, action, reason, err := s.reconcileDiscovered(ctx, src, spec)
		if err != nil {
			return out, err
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

	all, err := s.store.ListResourceSpecs(ctx)
	if err != nil {
		return out, err
	}
	for _, spec := range staleCandidates(all, src.ID, seen) {
		updated := spec
		updated.Tags = appendUnique(spec.Tags, "stale")
		saved, err := s.store.UpsertResourceSpec(ctx, updated)
		if err != nil {
			return out, err
		}
		out.MarkedStale = append(out.MarkedStale, saved)
		changed++
	}
	if changed > 0 {
		if err := s.reload(); err != nil {
			return out, errors.New("资源已写入，但刷新缓存失败：" + err.Error())
		}
	}
	return out, nil
}

// staleCandidates lists rows this connection owns that are absent from the
// latest upstream snapshot. Ownership means the origin tag plus an externalId
// carrying the connection prefix: a row whose identity was edited by hand (or
// adopted from somewhere else) is left alone, and an already-stale row is not
// returned again.
func staleCandidates(all []model.ResourceSpec, sourceID string, seen map[string]bool) []model.ResourceSpec {
	originTag := "origin:" + sourceID
	prefix := sourceID + ":"
	out := []model.ResourceSpec{}
	for _, spec := range all {
		if !hasTag(spec.Tags, originTag) || hasTag(spec.Tags, "stale") {
			continue
		}
		if spec.ExternalID == "" || !strings.HasPrefix(spec.ExternalID, prefix) || seen[spec.ExternalID] {
			continue
		}
		out = append(out, spec)
	}
	return out
}

// inventoryScheduler runs runInventorySync for every enabled inventory
// connection on the interval stored in settings. It ticks once a minute; a
// change to the interval is picked up on the next tick without a restart.
type inventoryScheduler struct {
	server *Server
	now    func() time.Time

	busy        bool
	lastAttempt time.Time
}

func newInventoryScheduler(server *Server) *inventoryScheduler {
	return &inventoryScheduler{server: server, now: time.Now}
}

// StartInventoryScheduler checks once at startup and then once a minute.
func (s *Server) StartInventoryScheduler(ctx context.Context) {
	if s == nil || s.inventoryScheduler == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		s.inventoryScheduler.tick(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.inventoryScheduler.tick(ctx)
			}
		}
	}()
}

func (sch *inventoryScheduler) tick(ctx context.Context) {
	if sch == nil || sch.server == nil || sch.server.store == nil {
		return
	}
	settings, err := sch.server.store.GetSettings(ctx)
	if err != nil {
		log.Printf("inventory sync: read settings: %v", err)
		return
	}
	interval := time.Duration(settings.InventorySyncMinutes) * time.Minute
	if interval <= 0 {
		return
	}
	now := sch.now()
	if !sch.lastAttempt.IsZero() && now.Sub(sch.lastAttempt) < interval {
		return
	}
	if sch.busy {
		return
	}
	sch.busy = true
	sch.lastAttempt = now
	defer func() { sch.busy = false }()

	sources, err := sch.server.store.ListSources(ctx)
	if err != nil {
		log.Printf("inventory sync: list sources: %v", err)
		return
	}
	for _, src := range sources {
		if !src.Enabled {
			continue
		}
		conn, err := sch.server.registry.Build(src)
		if err != nil {
			continue
		}
		inventory, ok := conn.(connector.InventoryConnector)
		if !ok {
			continue
		}
		sch.syncOne(ctx, src, inventory)
	}
}

func (sch *inventoryScheduler) syncOne(ctx context.Context, src model.SourceConfig, conn connector.InventoryConnector) {
	start := sch.now()
	run := model.TaskRun{
		ID:        tasks.NewID(start),
		Kind:      tasks.InventorySyncKind,
		Trigger:   "scheduler",
		Status:    "running",
		StartedAt: start.UTC().Format(time.RFC3339),
	}
	if err := sch.server.store.CreateTaskRun(ctx, run); err != nil {
		log.Printf("inventory sync: create task run: %v", err)
		return
	}
	syncCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	out, err := sch.server.runInventorySync(syncCtx, src, conn)
	finish := sch.now()
	run.FinishedAt = finish.UTC().Format(time.RFC3339)
	run.DurationMs = finish.Sub(start).Milliseconds()
	if err != nil {
		run.Status = "failed"
		run.Message = src.Name + "：" + err.Error()
	} else {
		run.Status = "success"
		run.Resources = len(out.Created) + len(out.Updated)
		run.Message = fmt.Sprintf("%s：新建 %d、更新 %d、下线 %d、跳过 %d",
			src.Name, len(out.Created), len(out.Updated), len(out.MarkedStale), len(out.Skipped))
		_ = sch.server.store.AppendAudit(context.WithoutCancel(ctx), model.AuditEvent{
			ActorName: "系统调度", Action: "inventory.sync", Target: src.ID, Detail: run.Message,
		})
	}
	if err := sch.server.store.FinishTaskRun(context.WithoutCancel(ctx), run); err != nil {
		log.Printf("inventory sync: finish task run: %v", err)
	}
}
