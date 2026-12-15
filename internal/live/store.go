package live

import (
	"context"
	"fmt"
	"time"

	"github.com/fadewalk/tidemargin/internal/config"
	"github.com/fadewalk/tidemargin/internal/connector"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

// NewFromStore builds the managed provider used by the SQLite-backed UI. A
// reload re-reads source and resource specs, so a save in the console takes
// effect without restarting the process.
func NewFromStore(st *store.Store, reg *connector.Registry, refresh time.Duration) (*Provider, error) {
	if st == nil {
		return nil, fmt.Errorf("nil store")
	}
	if reg == nil {
		reg = connector.DefaultRegistry()
	}
	p := NewWithSources(nil, nil, nil, refresh, false)
	p.SetInventoryDescriptor("inventory", "资源目录（内置库）",
		"资源清单、归属与阈值来自 SQLite；未绑定指标的资源水位为未知。")
	retention := 90
	if settings, err := st.GetSettings(context.Background()); err == nil {
		retention = settings.RetentionDays
	}
	p.SetSnapshotSink(st, retention)
	p.SetLoader(func() (SnapshotSpec, error) {
		return loadFromStore(st, reg)
	})
	if err := p.Reload(); err != nil {
		return nil, err
	}
	return p, nil
}

func loadFromStore(st *store.Store, reg *connector.Registry) (SnapshotSpec, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	sourceConfigs, err := st.ListSources(ctx)
	if err != nil {
		return SnapshotSpec{}, fmt.Errorf("list sources: %w", err)
	}
	specs, err := st.ListResourceSpecs(ctx)
	if err != nil {
		return SnapshotSpec{}, fmt.Errorf("list resources: %w", err)
	}

	ordered := make([]Source, 0, len(sourceConfigs))
	byID := make(map[string]Source, len(sourceConfigs))
	for _, sc := range sourceConfigs {
		if !sc.Enabled {
			continue
		}
		d, _ := reg.Get(sc.Kind)
		capabilities := make([]string, 0, len(d.Capabilities))
		for _, capability := range d.Capabilities {
			capabilities = append(capabilities, string(capability))
		}
		s := Source{
			ID: sc.ID, Name: sc.Name, Kind: sc.Kind, URL: sc.URL,
			Capabilities: capabilities,
		}
		conn, buildErr := reg.Build(sc)
		switch {
		case buildErr != nil:
			s.BuildErr = buildErr
		default:
			s.Connector = conn
			if metrics, ok := conn.(connector.MetricsConnector); ok {
				s.Conn = metrics
			} else if _, ok := conn.(connector.InventoryConnector); ok {
				// Discovery-only sources are healthy on their own terms; they
				// simply have no series to contribute.
				s.InventoryOnly = true
			} else {
				s.BuildErr = fmt.Errorf("connector %s implements neither metrics nor inventory queries", sc.ID)
			}
		}
		ordered = append(ordered, s)
		byID[sc.ID] = s
	}

	now := time.Now().UTC().Format(time.RFC3339)
	base := make([]model.Resource, 0, len(specs))
	for _, spec := range specs {
		r := model.Resource{
			ID: spec.ID, Name: spec.Name, Domain: model.Domain(spec.Domain), Type: spec.Type,
			Org: spec.Org, Owner: spec.Owner, Total: spec.Total, Allocated: spec.Allocated,
			Unit: spec.Unit, SafetyMargin: spec.SafetyMargin, Tags: append([]string{}, spec.Tags...),
			Threshold: spec.Threshold, Level: model.LevelUnknown, DataQuality: "unknown",
			SourceID: spec.SourceID, SourceKind: "inventory", UpdatedAt: now,
			Series: []model.Point{}, Forecast: []model.Point{},
		}
		if spec.SourceID == "" {
			base = append(base, r)
			continue
		}
		src, ok := byID[spec.SourceID]
		if !ok {
			// The source is disabled or was detached. Keep the resource visible
			// as inventory instead of silently hiding it.
			r.SourceKind = "disabled"
			base = append(base, r)
			continue
		}
		r.SourceKind = src.Kind
		base = append(base, r)
		if spec.Query == "" {
			continue
		}
		window, err := config.ParseWindow(spec.Window)
		if err != nil {
			return SnapshotSpec{}, fmt.Errorf("resource %s window: %w", spec.ID, err)
		}
		step, err := config.ParseWindow(spec.Step)
		if err != nil {
			return SnapshotSpec{}, fmt.Errorf("resource %s step: %w", spec.ID, err)
		}
		src.Bindings = append(src.Bindings, Binding{
			ResourceID: spec.ID, Query: spec.Query, Window: window, Step: step,
		})
		byID[spec.SourceID] = src
	}

	for i := range ordered {
		ordered[i] = byID[ordered[i].ID]
	}
	return SnapshotSpec{
		Base: base, Sources: ordered, Reviews: nil, DemoInventory: false,
	}, nil
}
