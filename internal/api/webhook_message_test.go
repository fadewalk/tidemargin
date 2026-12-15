package api

import (
	"strings"
	"testing"

	"github.com/fadewalk/tidemargin/internal/model"
)

// Chat webhooks reject oversized payloads. A long weekly report must be
// truncated, keep the archive pointer, and stay within the documented limit.
func TestWebhookMessageTruncatesLongReports(t *testing.T) {
	report := model.Report{ID: "WR-2026-W51"}
	short := "## 本周容量\n一切正常"
	if got := webhookMessage(report, short); got != short {
		t.Fatalf("short report should pass through, got %q", got)
	}

	long := strings.Repeat("水位上升 ", 1200)
	got := webhookMessage(report, long)
	if n := len([]rune(got)); n > webhookMaxChars+120 {
		t.Fatalf("truncated message = %d runes, want <= %d + note", n, webhookMaxChars)
	}
	if !strings.Contains(got, report.ID) {
		t.Fatal("truncated message must point at the archived report")
	}
	if !strings.Contains(got, "已截断") {
		t.Fatal("truncated message must say it was truncated")
	}
}
