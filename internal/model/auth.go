package model

// Role is a fixed permission set. TideMargin deliberately starts with three
// roles instead of a free-form policy language: capacity management has a
// small, auditable set of actors, and a simple matrix is easier to review.
type Role string

const (
	RoleAdmin  Role = "admin"
	RoleEditor Role = "editor"
	RoleViewer Role = "viewer"
)

// User is an account that can authenticate against TideMargin. PasswordHash is
// never serialized: the API returns User, not the persistence record.
type User struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	DisplayName  string `json:"displayName"`
	Email        string `json:"email,omitempty"`
	Role         Role   `json:"role"`
	Source       string `json:"source"` // local | ldap
	Enabled      bool   `json:"enabled"`
	LastLoginAt  string `json:"lastLoginAt,omitempty"`
	CreatedAt    string `json:"createdAt,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
	PasswordHash string `json:"-"`
}

// Session is the persistence shape of a browser session. The raw token never
// reaches SQLite; only its SHA-256 hash is stored.
type Session struct {
	TokenHash  string
	UserID     string
	CreatedAt  string
	ExpiresAt  string
	LastSeenAt string
	UserAgent  string
	IP         string
}

// AuditEvent is an append-only record of an action that changed access or
// configuration. It is intentionally boring and queryable.
type AuditEvent struct {
	ID        int64  `json:"id"`
	At        string `json:"at"`
	ActorID   string `json:"actorId,omitempty"`
	ActorName string `json:"actorName,omitempty"`
	Action    string `json:"action"`
	Target    string `json:"target,omitempty"`
	Detail    string `json:"detail,omitempty"`
}
