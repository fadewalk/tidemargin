package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/fadewalk/tidemargin/internal/model"
)

// Reviews are stored as a small relational shell plus JSON documents for the
// impact/evidence/timeline. That keeps status queries and joins cheap without
// inventing seven tables for fields that only the review screen reads.

func (s *Store) CreateReview(ctx context.Context, review model.Review) (model.Review, error) {
	if strings.TrimSpace(review.ID) == "" || strings.TrimSpace(review.Title) == "" {
		return model.Review{}, errors.New("review id and title are required")
	}
	if review.Status == "" {
		review.Status = "draft"
	}
	if review.Action == "" {
		review.Action = "observe"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if review.CreatedAt == "" {
		review.CreatedAt = now
	}
	review.UpdatedAt = now
	resourceIDs, _ := json.Marshal(review.ResourceIDs)
	impact, _ := json.Marshal(review.Impact)
	evidence, _ := json.Marshal(review.Evidence)
	timeline, _ := json.Marshal(review.Timeline)
	_, err := s.db.ExecContext(ctx, `INSERT INTO reviews
		(id, title, status, owner, reviewer, created_at, due_date, summary, action, resource_ids, impact, evidence, timeline, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		review.ID, review.Title, review.Status, review.Owner, review.Reviewer, review.CreatedAt,
		review.DueDate, review.Summary, review.Action, string(resourceIDs), string(impact), string(evidence), string(timeline), review.UpdatedAt)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return model.Review{}, ErrConflict
		}
		return model.Review{}, err
	}
	return review, nil
}

func (s *Store) GetReview(ctx context.Context, id string) (model.Review, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, title, status, owner, reviewer, created_at, due_date, summary, action,
		resource_ids, impact, evidence, timeline, updated_at FROM reviews WHERE id = ?`, id)
	review, err := scanReview(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Review{}, ErrNotFound
	}
	return review, err
}

func (s *Store) ListReviews(ctx context.Context, status string) ([]model.Review, error) {
	query := `SELECT id, title, status, owner, reviewer, created_at, due_date, summary, action,
		resource_ids, impact, evidence, timeline, updated_at FROM reviews`
	args := []any{}
	if strings.TrimSpace(status) != "" {
		query += ` WHERE status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY created_at DESC, id DESC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]model.Review, 0)
	for rows.Next() {
		review, err := scanReview(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, review)
	}
	return out, rows.Err()
}

func (s *Store) UpdateReview(ctx context.Context, review model.Review) (model.Review, error) {
	resourceIDs, _ := json.Marshal(review.ResourceIDs)
	impact, _ := json.Marshal(review.Impact)
	evidence, _ := json.Marshal(review.Evidence)
	timeline, _ := json.Marshal(review.Timeline)
	review.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `UPDATE reviews SET title = ?, status = ?, owner = ?, reviewer = ?, due_date = ?, summary = ?, action = ?,
		resource_ids = ?, impact = ?, evidence = ?, timeline = ?, updated_at = ? WHERE id = ?`,
		review.Title, review.Status, review.Owner, review.Reviewer, review.DueDate, review.Summary, review.Action,
		string(resourceIDs), string(impact), string(evidence), string(timeline), review.UpdatedAt, review.ID)
	if err != nil {
		return model.Review{}, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return model.Review{}, ErrNotFound
	}
	return s.GetReview(ctx, review.ID)
}

func (s *Store) DeleteReview(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM reviews WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

type reviewScanner interface {
	Scan(dest ...any) error
}

func scanReview(row reviewScanner) (model.Review, error) {
	var review model.Review
	var resourceIDs, impact, evidence, timeline string
	if err := row.Scan(&review.ID, &review.Title, &review.Status, &review.Owner, &review.Reviewer, &review.CreatedAt,
		&review.DueDate, &review.Summary, &review.Action, &resourceIDs, &impact, &evidence, &timeline, &review.UpdatedAt); err != nil {
		return model.Review{}, err
	}
	if resourceIDs != "" {
		_ = json.Unmarshal([]byte(resourceIDs), &review.ResourceIDs)
	}
	if impact != "" {
		_ = json.Unmarshal([]byte(impact), &review.Impact)
	}
	if evidence != "" {
		_ = json.Unmarshal([]byte(evidence), &review.Evidence)
	}
	if timeline != "" {
		_ = json.Unmarshal([]byte(timeline), &review.Timeline)
	}
	if review.ResourceIDs == nil {
		review.ResourceIDs = []string{}
	}
	if review.Evidence == nil {
		review.Evidence = []model.Evidence{}
	}
	if review.Timeline == nil {
		review.Timeline = []model.TimelineEvent{}
	}
	return review, nil
}
