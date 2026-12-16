package api

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fadewalk/tidemargin/internal/auth"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

type userContextKey struct{}

func currentUser(r *http.Request) (model.User, bool) {
	user, ok := r.Context().Value(userContextKey{}).(model.User)
	return user, ok
}

func (s *Server) currentUser(r *http.Request) (model.User, error) {
	if s.auth == nil {
		return model.User{ID: "demo", Username: "demo", DisplayName: "演示模式", Role: model.RoleAdmin, Enabled: true, Source: "local"}, nil
	}
	token := requestToken(r)
	return s.auth.Authenticate(r.Context(), token)
}

func requestToken(r *http.Request) string {
	if header := r.Header.Get("Authorization"); strings.HasPrefix(header, "Bearer ") {
		return strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	}
	return auth.CookieTokenFromHeader(r.Header.Get("Cookie"))
}

func (s *Server) require(permission auth.Permission, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.auth == nil {
			next(w, r)
			return
		}
		// Cookie-authenticated state changes get a cheap same-origin check.
		// SameSite=Lax is the primary defense; this catches a misconfigured
		// proxy that forwards a cross-site Origin with credentials.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
			writeErrorCode(w, http.StatusForbidden, "跨站请求被拒绝", "origin_mismatch")
			return
		}
		user, err := s.currentUser(r)
		if err != nil {
			writeErrorCode(w, http.StatusUnauthorized, "请先登录", "login_required")
			return
		}
		if !auth.HasPermission(user.Role, permission) {
			writeErrorCode(w, http.StatusForbidden, "当前角色没有此操作权限", "forbidden")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userContextKey{}, user)))
	})
}

func sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // CLI/API clients and same-origin fetches may omit it.
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
}

type authStatusView struct {
	SetupRequired      bool              `json:"setupRequired"`
	SetupTokenRequired bool              `json:"setupTokenRequired,omitempty"`
	Authenticated      bool              `json:"authenticated"`
	AuthDisabled       bool              `json:"authDisabled,omitempty"`
	LDAPEnabled        bool              `json:"ldapEnabled"`
	User               *model.User       `json:"user,omitempty"`
	Permissions        []auth.Permission `json:"permissions,omitempty"`
}

func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeJSON(w, http.StatusOK, authStatusView{AuthDisabled: true, Authenticated: true})
		return
	}
	required, err := s.auth.SetupRequired(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	view := authStatusView{SetupRequired: required, LDAPEnabled: s.auth.LDAPEnabled()}
	if required {
		view.SetupTokenRequired = s.auth.SetupTokenRequired()
		writeJSON(w, http.StatusOK, view)
		return
	}
	user, err := s.currentUser(r)
	if err != nil {
		writeJSON(w, http.StatusOK, view)
		return
	}
	view.Authenticated = true
	view.User = &user
	view.Permissions = auth.PermissionsFor(user.Role)
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) authMe(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeErrorCode(w, http.StatusUnauthorized, "请先登录", "login_required")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user, "permissions": auth.PermissionsFor(user.Role)})
}

type setupRequest struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Password    string `json:"password"`
	SetupToken  string `json:"setupToken"`
}

func (s *Server) authSetup(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeErrorCode(w, http.StatusConflict, "演示模式不需要初始化", "auth_disabled")
		return
	}
	var req setupRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	result, err := s.auth.Setup(r.Context(), req.Username, req.DisplayName, req.Password, req.SetupToken, r.UserAgent(), clientIP(r))
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	s.setSessionCookie(w, r, result)
	writeJSON(w, http.StatusCreated, map[string]any{"user": result.User, "expiresAt": result.ExpiresAt})
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeErrorCode(w, http.StatusConflict, "演示模式不需要登录", "auth_disabled")
		return
	}
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	key := loginThrottleKey(r, req.Username)
	if retry, ok := s.loginLimiter.allow(key); !ok {
		seconds := int(math.Ceil(retry.Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeErrorCode(w, http.StatusTooManyRequests, fmt.Sprintf("登录尝试过于频繁，请 %d 秒后再试", seconds), "rate_limited")
		return
	}
	result, err := s.auth.Login(r.Context(), req.Username, req.Password, req.Remember, r.UserAgent(), clientIP(r))
	if err != nil {
		if errors.Is(err, auth.ErrUnauthorized) {
			s.loginLimiter.fail(key)
		}
		s.writeAuthError(w, err)
		return
	}
	s.loginLimiter.reset(key)
	s.setSessionCookie(w, r, result)
	writeJSON(w, http.StatusOK, map[string]any{"user": result.User, "expiresAt": result.ExpiresAt})
}

func (s *Server) authLogout(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		s.auth.Logout(r.Context(), requestToken(r))
	}
	s.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, result auth.LoginResult) {
	maxAge := int(time.Until(result.ExpiresAt).Seconds())
	if maxAge < 60 {
		maxAge = 60
	}
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookieName,
		Value:    result.Token,
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
		Expires:  result.ExpiresAt,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: auth.SessionCookieName, Value: "", Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(0, 0),
	})
}

func requestIsHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if first := strings.TrimSpace(strings.Split(xff, ",")[0]); first != "" {
			return first
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

type createUserRequest struct {
	Username    string     `json:"username"`
	DisplayName string     `json:"displayName"`
	Email       string     `json:"email"`
	Password    string     `json:"password"`
	Role        model.Role `json:"role"`
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.auth.ListUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	var req createUserRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	user, err := s.auth.CreateUser(r.Context(), actor, req.Username, req.DisplayName, req.Email, req.Password, req.Role)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, user)
}

type updateUserRequest struct {
	DisplayName string     `json:"displayName"`
	Email       string     `json:"email"`
	Role        model.Role `json:"role"`
	Enabled     bool       `json:"enabled"`
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	var req updateUserRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	user, err := s.auth.UpdateUser(r.Context(), actor, r.PathValue("id"), req.DisplayName, req.Email, req.Role, req.Enabled)
	if err != nil {
		s.writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

type passwordRequest struct {
	Password string `json:"password"`
}

func (s *Server) resetUserPassword(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	var req passwordRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.auth.ResetPassword(r.Context(), actor, r.PathValue("id"), req.Password); err != nil {
		s.writeAuthError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := currentUser(r)
	if err := s.auth.DeleteUser(r.Context(), actor, r.PathValue("id")); err != nil {
		s.writeAuthError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) auditLog(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := time.ParseDuration(raw + "s"); err == nil {
			limit = int(n.Seconds())
		}
	}
	events, err := s.auth.ListAudit(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, events)
}

func (s *Server) writeAuthError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrSetupRequired):
		writeErrorCode(w, http.StatusConflict, "实例尚未初始化", "setup_required")
	case errors.Is(err, auth.ErrUnauthorized):
		writeErrorCode(w, http.StatusUnauthorized, "用户名或密码错误", "invalid_credentials")
	case errors.Is(err, auth.ErrSetupToken):
		writeErrorCode(w, http.StatusForbidden, "初始化令牌不正确，请查看服务启动日志或 TIDEMARGIN_SETUP_TOKEN", "setup_token_invalid")
	case errors.Is(err, auth.ErrForbidden):
		writeErrorCode(w, http.StatusForbidden, "当前角色没有此操作权限", "forbidden")
	case errors.Is(err, auth.ErrConflict):
		writeErrorCode(w, http.StatusConflict, "用户名已存在", "user_exists")
	case errors.Is(err, auth.ErrLastAdmin):
		writeErrorCode(w, http.StatusConflict, "不能停用或删除最后一个管理员", "last_admin")
	case errors.Is(err, store.ErrNotFound):
		writeErrorCode(w, http.StatusNotFound, "用户不存在", "not_found")
	default:
		writeErrorCode(w, http.StatusBadRequest, err.Error(), "invalid_request")
	}
}
