// Package auth owns identities, password login, sessions and the small
// role-permission matrix. It intentionally does not know HTTP or LDAP wire
// details; the api layer sets cookies and the ldap adapter speaks the protocol.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

var (
	ErrSetupRequired = errors.New("setup required")
	ErrUnauthorized  = errors.New("invalid username or password")
	ErrForbidden     = errors.New("permission denied")
	ErrConflict      = errors.New("user already exists")
	ErrLastAdmin     = errors.New("cannot remove the last enabled administrator")
	ErrLDAPDisabled  = errors.New("LDAP is not enabled")
	ErrSetupToken    = errors.New("invalid setup token")
)

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{2,31}$`)

// Permission is a capability checked by the HTTP middleware. Roles map to a
// fixed set of permissions; there is no per-object ACL in the current model.
type Permission string

const (
	PermView            Permission = "view"
	PermManageSources   Permission = "sources:manage"
	PermManageResources Permission = "resources:manage"
	PermManageSettings  Permission = "settings:manage"
	PermManageUsers     Permission = "users:manage"
	PermApproveReviews  Permission = "reviews:approve"
	PermWriteReviews    Permission = "reviews:write"
	PermReadAudit       Permission = "audit:read"
)

type Config struct {
	SessionTTL  time.Duration
	RememberTTL time.Duration
	LDAP        LDAPConfig
	// SetupToken protects the first-run administrator bootstrap. When set,
	// POST /api/auth/setup must present the same token. The binary always sets
	// it (from TIDEMARGIN_SETUP_TOKEN or a per-process random token printed to
	// the log) so an exposed fresh instance cannot be claimed by the first
	// visitor; tests and embedders can leave it empty.
	SetupToken string
}

func (c Config) normalized() Config {
	if c.SessionTTL <= 0 {
		c.SessionTTL = 12 * time.Hour
	}
	if c.RememberTTL <= 0 {
		c.RememberTTL = 7 * 24 * time.Hour
	}
	return c
}

type Service struct {
	store *store.Store
	cfg   Config
	ldap  *LDAPClient
}

func New(st *store.Store, cfg Config) *Service {
	cfg = cfg.normalized()
	return &Service{store: st, cfg: cfg, ldap: NewLDAPClient(cfg.LDAP)}
}

func (s *Service) Store() *store.Store { return s.store }

func (s *Service) LDAPEnabled() bool { return s.ldap.Enabled() }

// SetupTokenRequired reports whether the first-run bootstrap is guarded by a
// setup token. The setup form uses it to decide whether to ask for the token.
func (s *Service) SetupTokenRequired() bool { return s.cfg.SetupToken != "" }

// GenerateSetupToken returns a random, URL-safe first-run setup token.
func GenerateSetupToken() (string, error) {
	return randomToken(18)
}

func (s *Service) SetupRequired(ctx context.Context) (bool, error) {
	n, err := s.store.CountUsers(ctx)
	return n == 0, err
}

func (s *Service) ListUsers(ctx context.Context) ([]model.User, error) {
	return s.store.ListUsers(ctx)
}

func (s *Service) GetUser(ctx context.Context, id string) (model.User, error) {
	return s.store.GetUserByID(ctx, id)
}

func (s *Service) Audit(ctx context.Context, actor model.User, action, target, detail string) {
	_ = s.store.AppendAudit(ctx, model.AuditEvent{
		ActorID: actor.ID, ActorName: actor.Username, Action: action, Target: target, Detail: detail,
	})
}

func (s *Service) ListAudit(ctx context.Context, limit int) ([]model.AuditEvent, error) {
	return s.store.ListAudit(ctx, limit)
}

// CleanupExpiredSessions removes expired session rows. Authentication already
// rejects expired tokens; this keeps the table from growing forever.
func (s *Service) CleanupExpiredSessions(ctx context.Context) error {
	return s.store.CleanupExpiredSessions(ctx)
}

// PermissionsFor returns the complete capability set for a role. The frontend
// uses the same strings to hide controls; the backend always re-checks them.
func PermissionsFor(role model.Role) []Permission {
	switch role {
	case model.RoleAdmin:
		return []Permission{
			PermView, PermManageSources, PermManageResources, PermManageSettings,
			PermManageUsers, PermApproveReviews, PermWriteReviews, PermReadAudit,
		}
	case model.RoleEditor:
		return []Permission{PermView, PermManageSources, PermManageResources, PermWriteReviews}
	case model.RoleViewer:
		return []Permission{PermView}
	default:
		return nil
	}
}

func HasPermission(role model.Role, permission Permission) bool {
	for _, candidate := range PermissionsFor(role) {
		if candidate == permission {
			return true
		}
	}
	return false
}

func ValidRole(role model.Role) bool {
	return role == model.RoleAdmin || role == model.RoleEditor || role == model.RoleViewer
}

func validateUsername(username string) error {
	if !usernamePattern.MatchString(strings.TrimSpace(username)) {
		return errors.New("用户名需为 3-32 位字母、数字、点、下划线或连字符，且以字母或数字开头")
	}
	return nil
}

type LoginResult struct {
	User      model.User
	Token     string
	ExpiresAt time.Time
}

// Setup creates the first administrator. It is the only endpoint that can be
// called while the user table is empty; afterwards every account goes through
// Login.
func (s *Service) Setup(ctx context.Context, username, displayName, password, setupToken, ua, ip string) (LoginResult, error) {
	required, err := s.SetupRequired(ctx)
	if err != nil {
		return LoginResult{}, err
	}
	if !required {
		return LoginResult{}, ErrConflict
	}
	if s.cfg.SetupToken != "" && !constantTimeEqual(strings.TrimSpace(setupToken), s.cfg.SetupToken) {
		return LoginResult{}, ErrSetupToken
	}
	username = strings.TrimSpace(username)
	if err := validateUsername(username); err != nil {
		return LoginResult{}, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return LoginResult{}, err
	}
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = username
	}
	user, err := s.store.CreateUser(ctx, model.User{
		Username: username, DisplayName: displayName, Role: model.RoleAdmin,
		Source: "local", Enabled: true, PasswordHash: hash,
	})
	if err != nil {
		return LoginResult{}, err
	}
	_ = s.store.TouchUserLogin(ctx, user.ID)
	user.LastLoginAt = time.Now().UTC().Format(time.RFC3339)
	s.Audit(ctx, user, "auth.setup", user.Username, "创建首个管理员")
	return s.issueSession(ctx, user, false, ua, ip)
}

// Login tries a local password first, then LDAP if the account is an LDAP
// account or does not exist locally. A local account never falls through to
// LDAP, so a local admin can always recover a deployment even if LDAP is down.
func (s *Service) Login(ctx context.Context, username, password string, remember bool, ua, ip string) (LoginResult, error) {
	required, err := s.SetupRequired(ctx)
	if err != nil {
		return LoginResult{}, err
	}
	if required {
		return LoginResult{}, ErrSetupRequired
	}
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return LoginResult{}, ErrUnauthorized
	}

	user, lookupErr := s.store.GetUserByUsername(ctx, username)
	if lookupErr == nil {
		if !user.Enabled {
			s.auditLoginFailure(ctx, username, "账号已停用")
			return LoginResult{}, ErrUnauthorized
		}
		if user.Source == "local" {
			if !VerifyPassword(user.PasswordHash, password) {
				s.auditLoginFailure(ctx, username, "密码错误")
				return LoginResult{}, ErrUnauthorized
			}
			return s.finishLogin(ctx, user, remember, ua, ip)
		}
		// LDAP-backed account: verify with the directory, then keep the local
		// role/enabled flags under TideMargin's control.
		if identity, err := s.ldap.Authenticate(ctx, username, password); err == nil {
			return s.finishLDAPLogin(ctx, user, identity, remember, ua, ip)
		}
		s.auditLoginFailure(ctx, username, "LDAP 认证失败")
		return LoginResult{}, ErrUnauthorized
	}
	if !errors.Is(lookupErr, store.ErrNotFound) {
		return LoginResult{}, lookupErr
	}
	if !s.ldap.Enabled() {
		s.auditLoginFailure(ctx, username, "本地账号不存在")
		return LoginResult{}, ErrUnauthorized
	}
	identity, err := s.ldap.Authenticate(ctx, username, password)
	if err != nil {
		s.auditLoginFailure(ctx, username, "LDAP 认证失败")
		return LoginResult{}, ErrUnauthorized
	}
	// Auto-provision. The default role is deliberately viewer; an
	// administrator must promote the account after reviewing it.
	displayName := identity.DisplayName
	if displayName == "" {
		displayName = username
	}
	role := model.RoleViewer
	if s.ldap.IsAdminUser(username) {
		role = model.RoleAdmin
	}
	user, err = s.store.CreateUser(ctx, model.User{
		Username: username, DisplayName: displayName, Email: identity.Email,
		Role: role, Source: "ldap", Enabled: true,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return LoginResult{}, ErrUnauthorized
		}
		return LoginResult{}, err
	}
	s.Audit(ctx, user, "auth.provision", user.Username, "LDAP 首次登录自动创建账号")
	return s.finishLogin(ctx, user, remember, ua, ip)
}

func (s *Service) finishLDAPLogin(ctx context.Context, user model.User, identity LDAPIdentity, remember bool, ua, ip string) (LoginResult, error) {
	if identity.Email != "" && identity.Email != user.Email {
		user.Email = identity.Email
		if updated, err := s.store.UpdateUser(ctx, user); err == nil {
			user = updated
		}
	}
	return s.finishLogin(ctx, user, remember, ua, ip)
}

func (s *Service) finishLogin(ctx context.Context, user model.User, remember bool, ua, ip string) (LoginResult, error) {
	_ = s.store.TouchUserLogin(ctx, user.ID)
	user.LastLoginAt = time.Now().UTC().Format(time.RFC3339)
	s.Audit(ctx, user, "auth.login", user.Username, "登录成功")
	return s.issueSession(ctx, user, remember, ua, ip)
}

func (s *Service) issueSession(ctx context.Context, user model.User, remember bool, ua, ip string) (LoginResult, error) {
	raw, err := randomToken(32)
	if err != nil {
		return LoginResult{}, err
	}
	ttl := s.cfg.SessionTTL
	if remember {
		ttl = s.cfg.RememberTTL
	}
	now := time.Now().UTC()
	expires := now.Add(ttl)
	session := model.Session{
		TokenHash: hashToken(raw), UserID: user.ID,
		CreatedAt: now.Format(time.RFC3339), ExpiresAt: expires.Format(time.RFC3339),
		LastSeenAt: now.Format(time.RFC3339), UserAgent: truncate(ua, 512), IP: truncate(ip, 128),
	}
	if err := s.store.CreateSession(ctx, session); err != nil {
		return LoginResult{}, err
	}
	// Never leak the bcrypt hash through the API even if a caller serializes
	// the internal struct by accident.
	user.PasswordHash = ""
	return LoginResult{User: user, Token: raw, ExpiresAt: expires}, nil
}

// Authenticate resolves a raw cookie token into an active user. Sessions are
// sliding by last-seen time but have a hard expiry; expiry is checked here so
// a stolen cookie cannot live forever.
func (s *Service) Authenticate(ctx context.Context, token string) (model.User, error) {
	if token == "" {
		return model.User{}, ErrUnauthorized
	}
	session, err := s.store.GetSession(ctx, hashToken(token))
	if err != nil {
		return model.User{}, ErrUnauthorized
	}
	expires, err := time.Parse(time.RFC3339, session.ExpiresAt)
	if err != nil || time.Now().UTC().After(expires) {
		_ = s.store.DeleteSession(ctx, session.TokenHash)
		return model.User{}, ErrUnauthorized
	}
	user, err := s.store.GetUserByID(ctx, session.UserID)
	if err != nil || !user.Enabled {
		_ = s.store.DeleteSession(ctx, session.TokenHash)
		return model.User{}, ErrUnauthorized
	}
	_ = s.store.TouchSession(ctx, session.TokenHash)
	user.PasswordHash = ""
	return user, nil
}

func (s *Service) Logout(ctx context.Context, token string) {
	if token == "" {
		return
	}
	_ = s.store.DeleteSession(ctx, hashToken(token))
}

func (s *Service) CreateUser(ctx context.Context, actor model.User, username, displayName, email, password string, role model.Role) (model.User, error) {
	username = strings.TrimSpace(username)
	if err := validateUsername(username); err != nil {
		return model.User{}, err
	}
	if !ValidRole(role) {
		return model.User{}, errors.New("无效角色")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return model.User{}, err
	}
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = username
	}
	user, err := s.store.CreateUser(ctx, model.User{
		Username: username, DisplayName: displayName, Email: strings.TrimSpace(email),
		Role: role, Source: "local", Enabled: true, PasswordHash: hash,
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return model.User{}, ErrConflict
		}
		return model.User{}, err
	}
	s.Audit(ctx, actor, "user.create", user.Username, string(user.Role))
	return user, nil
}

func (s *Service) UpdateUser(ctx context.Context, actor model.User, id, displayName, email string, role model.Role, enabled bool) (model.User, error) {
	user, err := s.store.GetUserByID(ctx, id)
	if err != nil {
		return model.User{}, err
	}
	if !ValidRole(role) {
		return model.User{}, errors.New("无效角色")
	}
	wasAdmin := user.Role == model.RoleAdmin && user.Enabled
	willAdmin := role == model.RoleAdmin && enabled
	if wasAdmin && !willAdmin {
		n, err := s.store.CountEnabledAdmins(ctx)
		if err != nil {
			return model.User{}, err
		}
		if n <= 1 {
			return model.User{}, ErrLastAdmin
		}
	}
	user.DisplayName = strings.TrimSpace(displayName)
	user.Email = strings.TrimSpace(email)
	user.Role = role
	user.Enabled = enabled
	updated, err := s.store.UpdateUser(ctx, user)
	if err != nil {
		return model.User{}, err
	}
	if !enabled {
		_ = s.store.DeleteUserSessions(ctx, user.ID)
	}
	s.Audit(ctx, actor, "user.update", user.Username, fmt.Sprintf("role=%s enabled=%v", role, enabled))
	return updated, nil
}

func (s *Service) ResetPassword(ctx context.Context, actor model.User, id, password string) error {
	user, err := s.store.GetUserByID(ctx, id)
	if err != nil {
		return err
	}
	if user.Source != "local" {
		return errors.New("LDAP 账号的密码由目录服务管理")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	if err := s.store.SetUserPassword(ctx, id, hash); err != nil {
		return err
	}
	// Force re-login after a reset.
	_ = s.store.DeleteUserSessions(ctx, id)
	s.Audit(ctx, actor, "user.password_reset", user.Username, "")
	return nil
}

func (s *Service) DeleteUser(ctx context.Context, actor model.User, id string) error {
	user, err := s.store.GetUserByID(ctx, id)
	if err != nil {
		return err
	}
	if user.Role == model.RoleAdmin && user.Enabled {
		n, err := s.store.CountEnabledAdmins(ctx)
		if err != nil {
			return err
		}
		if n <= 1 {
			return ErrLastAdmin
		}
	}
	if err := s.store.DeleteUser(ctx, id); err != nil {
		return err
	}
	s.Audit(ctx, actor, "user.delete", user.Username, "")
	return nil
}

func (s *Service) auditLoginFailure(ctx context.Context, username, detail string) {
	_ = s.store.AppendAudit(ctx, model.AuditEvent{
		ActorName: username, Action: "auth.login_failed", Target: username, Detail: detail,
	})
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func truncate(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max]
}

// SessionCookieName is shared by the HTTP layer and tests.
const SessionCookieName = "tidemargin_session"

func CookieTokenFromHeader(value string) string {
	const prefix = SessionCookieName + "="
	for _, part := range strings.Split(value, ";") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, prefix) {
			return strings.TrimPrefix(part, prefix)
		}
	}
	return ""
}
