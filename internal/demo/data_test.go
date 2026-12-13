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
