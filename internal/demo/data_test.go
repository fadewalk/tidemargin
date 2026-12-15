package demo

import (
	"strings"
	"testing"
	"time"

	"github.com/fadewalk/tidemargin/internal/model"
)

func TestReportForAtUsesISOWeek(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	report := ReportForAt(nil, nil, now)
	if report.ID != "WR-2026-W50" {
		t.Fatalf("report id = %q", report.ID)
	}
	if report.Period != "2026-12-07 — 2026-12-13" {
		t.Fatalf("report period = %q", report.Period)
	}
	if report.GeneratedAt != "2026-12-13T10:00:00Z" {
		t.Fatalf("generatedAt = %q", report.GeneratedAt)
	}
}

func TestReportOnlyListsPendingDecisions(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	report := ReportForAt(nil, []model.Review{{ID: "CR-1", Title: "approved item", Status: "approved"}}, now)
	for _, section := range report.Sections {
		if section.Title == "待决策" {
			t.Fatalf("approved-only report has pending section: %+v", report.Sections)
		}
	}
	if !strings.Contains(report.Summary, "已批准 1 项") || strings.Contains(report.Summary, "0 GB") {
		t.Fatalf("summary = %q", report.Summary)
	}
}

// A report generated while every source is down must not claim "0 resources at
// high water" as if that were good news.
func TestReportFlagsInsufficientCoverage(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	resources := []model.Resource{
		{ID: "a", Name: "a", Level: model.LevelUnknown, DataQuality: "stale"},
		{ID: "b", Name: "b", Level: model.LevelUnknown, DataQuality: "stale"},
		{ID: "c", Name: "c", Level: model.LevelNormal, WaterLevel: 55,
			Threshold: model.Threshold{Low: 40, High: 80}, GrowthTrend: model.TrendRising, HeadroomDays: 30},
	}
	report := ReportForAt(resources, nil, now)
	if !report.Incomplete {
		t.Fatalf("report should be marked incomplete: %+v", report)
	}
	if !strings.Contains(report.Summary, "数据覆盖不足") {
		t.Fatalf("summary must lead with the coverage warning: %q", report.Summary)
	}
	if len(report.Sections) == 0 || !strings.Contains(report.Sections[0].Items[0], "数据覆盖不足") {
		t.Fatalf("first conclusion must be the coverage warning: %+v", report.Sections)
	}

	healthy := []model.Resource{
		{ID: "d", Name: "d", Level: model.LevelNormal, WaterLevel: 55, DataQuality: "good",
			Threshold: model.Threshold{Low: 40, High: 80}, GrowthTrend: model.TrendRising, HeadroomDays: 30},
	}
	full := ReportForAt(healthy, nil, now)
	if full.Incomplete {
		t.Fatal("fully covered report must not be marked incomplete")
	}
}

// A flat resource has no runway number to report. It must not be described as
// "365 days of headroom" next to a high-water warning.
func TestHeadroomPhraseRespectsTrend(t *testing.T) {
	flat := headroomPhrase(model.Resource{WaterLevel: 21, GrowthTrend: model.TrendFlat, HeadroomDays: 365})
	if strings.Contains(flat, "365") || !strings.Contains(flat, "没有明显增长") {
		t.Fatalf("flat phrase = %q", flat)
	}
	falling := headroomPhrase(model.Resource{WaterLevel: 63, GrowthTrend: model.TrendFalling, HeadroomDays: 365})
	if strings.Contains(falling, "365") || !strings.Contains(falling, "回落") {
		t.Fatalf("falling phrase = %q", falling)
	}
	thin := headroomPhrase(model.Resource{WaterLevel: 88, GrowthTrend: model.TrendRising, HeadroomDays: 2})
	if !strings.Contains(thin, "2 天") {
		t.Fatalf("rising phrase = %q", thin)
	}
}
