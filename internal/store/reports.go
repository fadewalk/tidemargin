package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/fadewalk/tidemargin/internal/model"
)

// SaveReportArchive upserts a weekly report. Re-running the same ISO week
// replaces the archived copy instead of creating a second "WR-..." entry.
func (s *Store) SaveReportArchive(ctx context.Context, report model.ReportArchive) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO report_archives
		(id, title, period, generated_at, summary, markdown, html, delivery_status, delivery_message)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			title = excluded.title,
			period = excluded.period,
			generated_at = excluded.generated_at,
			summary = excluded.summary,
			markdown = excluded.markdown,
			html = excluded.html,
			delivery_status = excluded.delivery_status,
			delivery_message = excluded.delivery_message`,
		report.ID, report.Title, report.Period, report.GeneratedAt, report.Summary,
		report.Markdown, report.HTML, report.DeliveryStatus, report.DeliveryMessage)
	return err
}

// UpdateReportDelivery records the outcome after the document has been
// archived, so a webhook failure never loses the generated report.
func (s *Store) UpdateReportDelivery(ctx context.Context, id, status, message string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE report_archives
		SET delivery_status = ?, delivery_message = ? WHERE id = ?`, status, message, id)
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
	return nil
}

// ListReportArchives returns newest first. The document bodies are included;
// the HTTP list handler projects them down to metadata before responding.
func (s *Store) ListReportArchives(ctx context.Context, limit int) ([]model.ReportArchive, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, title, period, generated_at, summary,
		markdown, html, delivery_status, delivery_message FROM report_archives
		ORDER BY generated_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.ReportArchive, 0)
	for rows.Next() {
		var report model.ReportArchive
		if err := rows.Scan(&report.ID, &report.Title, &report.Period, &report.GeneratedAt,
			&report.Summary, &report.Markdown, &report.HTML, &report.DeliveryStatus,
			&report.DeliveryMessage); err != nil {
			return nil, err
		}
		out = append(out, report)
	}
	return out, rows.Err()
}

func (s *Store) GetReportArchive(ctx context.Context, id string) (model.ReportArchive, error) {
	var report model.ReportArchive
	err := s.db.QueryRowContext(ctx, `SELECT id, title, period, generated_at, summary,
		markdown, html, delivery_status, delivery_message FROM report_archives WHERE id = ?`, id).
		Scan(&report.ID, &report.Title, &report.Period, &report.GeneratedAt, &report.Summary,
			&report.Markdown, &report.HTML, &report.DeliveryStatus, &report.DeliveryMessage)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ReportArchive{}, ErrNotFound
	}
	if err != nil {
		return model.ReportArchive{}, err
	}
	return report, nil
}
