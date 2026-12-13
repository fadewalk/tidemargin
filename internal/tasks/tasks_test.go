package tasks

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fadewalk/tidemargin/internal/model"
)

type fakeProvider struct {
	ds      model.Dataset
	started chan struct{}
	block   chan struct{}
	calls   int
}

func (f *fakeProvider) Refresh(context.Context) model.Dataset {
	f.calls++
	if f.started != nil {
		close(f.started)
	}
	if f.block != nil {
		<-f.block
	}
	return f.ds
}

type fakeStore struct {
	mu   sync.Mutex
	runs []model.TaskRun
}

func (f *fakeStore) CreateTaskRun(_ context.Context, run model.TaskRun) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, run)
	return nil
}

func (f *fakeStore) FinishTaskRun(_ context.Context, run model.TaskRun) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.runs {
		if f.runs[i].ID == run.ID {
			f.runs[i] = run
			return nil
		}
	}
	return errors.New("run not found")
}

func (f *fakeStore) LatestTaskRun(_ context.Context, kind string) (model.TaskRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var latest model.TaskRun
	for _, run := range f.runs {
		if run.Kind == kind {
			latest = run
		}
	}
	if latest.ID == "" {
		return model.TaskRun{}, errors.New("not found")
	}
	return latest, nil
}

func TestRunSnapshotRecordsSuccess(t *testing.T) {
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	ds := model.Dataset{Resources: []model.Resource{
		{ID: "api", Name: "api", DataQuality: "good", Series: []model.Point{{Date: "2026-12-13", P95: 72}}},
		{ID: "legacy", Name: "legacy", DataQuality: "unknown"},
	}}
	store := &fakeStore{}
	runner := NewRunner(&fakeProvider{ds: ds}, store)
	runner.now = func() time.Time { return at }
	run, err := runner.RunSnapshot(context.Background(), "manual")
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != "success" || run.Resources != 2 || run.Trigger != "manual" {
		t.Fatalf("run = %+v", run)
	}
	if !strings.Contains(run.Message, "1 个有有效序列") || !strings.Contains(run.Message, "1 个未知") {
		t.Fatalf("message = %q", run.Message)
	}
	if len(store.runs) != 1 || store.runs[0].FinishedAt == "" {
		t.Fatalf("persisted runs = %+v", store.runs)
	}
}

func TestRunSnapshotRejectsConcurrentRun(t *testing.T) {
	started := make(chan struct{})
	block := make(chan struct{})
	runner := NewRunner(&fakeProvider{
		ds:      model.Dataset{Resources: []model.Resource{{ID: "api", DataQuality: "good"}}},
		started: started,
		block:   block,
	}, &fakeStore{})

	done := make(chan struct{})
	go func() {
		_, _ = runner.RunSnapshot(context.Background(), "manual")
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first run did not start")
	}
	if _, err := runner.RunSnapshot(context.Background(), "manual"); !errors.Is(err, ErrBusy) {
		t.Fatalf("second run error = %v, want ErrBusy", err)
	}
	close(block)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("first run did not finish")
	}
}

func TestScheduledTickDoesNotDuplicateSameDay(t *testing.T) {
	at := time.Date(2026, 12, 13, 10, 0, 0, 0, time.Local)
	store := &fakeStore{}
	runner := NewRunner(&fakeProvider{ds: model.Dataset{Resources: []model.Resource{{ID: "api", DataQuality: "good"}}}}, store)
	runner.now = func() time.Time { return at }
	runner.scheduledTick(context.Background(), 2)
	if len(store.runs) != 1 || store.runs[0].Trigger != "scheduler" || store.runs[0].Status != "success" {
		t.Fatalf("scheduled runs = %+v", store.runs)
	}
	runner.scheduledTick(context.Background(), 2)
	if len(store.runs) != 1 {
		t.Fatalf("duplicate scheduled runs = %+v", store.runs)
	}
}
