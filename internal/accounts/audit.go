package accounts

import (
	"context"
	"time"
)

// AuditEntry is one write someone made. It records who, what and when, and never a body, header or token.
type AuditEntry struct {
	ID        int
	At        time.Time
	UserID    int // 0 when no signed-in user made the request
	Method    string
	Path      string
	Route     string // the route pattern, e.g. POST /api/v4/projects/{id}/repository/files/{path...}
	ProjectID int    // 0 when the write was not about one project
	Status    int
}

func (s *Store) Audit(ctx context.Context, e AuditEntry) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO audit_log (created_at, user_id, method, path, route, project_id, status) VALUES (?, NULLIF(?, 0), ?, ?, ?, NULLIF(?, 0), ?)",
		s.now().UTC().Format(time.RFC3339), e.UserID, e.Method, e.Path, e.Route, e.ProjectID, e.Status)
	return err
}

func (s *Store) AuditCount(ctx context.Context) (n int, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_log").Scan(&n)
	return
}

// AuditPage returns entries newest first.
func (s *Store) AuditPage(ctx context.Context, offset, limit int) ([]AuditEntry, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, created_at, COALESCE(user_id, 0), method, path, route, COALESCE(project_id, 0), status FROM audit_log ORDER BY id DESC LIMIT ? OFFSET ?", limit, offset)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var at string
		if err := rows.Scan(&e.ID, &at, &e.UserID, &e.Method, &e.Path, &e.Route, &e.ProjectID, &e.Status); err != nil {
			return nil, err
		}
		e.At, _ = time.Parse(time.RFC3339, at)
		out = append(out, e)
	}
	return out, rows.Err()
}
