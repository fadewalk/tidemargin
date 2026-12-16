package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fadewalk/tidemargin/internal/auth"
	"github.com/fadewalk/tidemargin/internal/model"
	"github.com/fadewalk/tidemargin/internal/store"
)

func newService(t *testing.T, cfg auth.Config) (*auth.Service, *store.Store) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return auth.New(st, cfg), st
}

func TestSetupLoginSessionAndLogout(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t, auth.Config{})

	required, err := svc.SetupRequired(ctx)
	if err != nil || !required {
		t.Fatalf("setup required = %v, %v", required, err)
	}
	result, err := svc.Setup(ctx, "admin", "平台管理员", "Test-Only-Passphrase-42", "", "test-agent", "127.0.0.1")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if result.User.Role != model.RoleAdmin || result.Token == "" {
		t.Fatalf("unexpected setup result: %+v", result)
	}
	if _, err := svc.Setup(ctx, "other", "", "Test-Only-Passphrase-42", "", "", ""); !errors.Is(err, auth.ErrConflict) {
		t.Fatalf("second setup should be conflict, got %v", err)
	}
	if _, err := svc.Login(ctx, "admin", "wrong-password", false, "", ""); !errors.Is(err, auth.ErrUnauthorized) {
		t.Fatalf("wrong password should be unauthorized, got %v", err)
	}
	login, err := svc.Login(ctx, "admin", "Test-Only-Passphrase-42", true, "test-agent", "127.0.0.1")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if login.ExpiresAt.Before(time.Now().Add(6 * 24 * time.Hour)) {
		t.Fatalf("remember session should live for 7 days, got %v", login.ExpiresAt)
	}
	user, err := svc.Authenticate(ctx, login.Token)
	if err != nil || user.Username != "admin" {
		t.Fatalf("authenticate: %+v, %v", user, err)
	}
	svc.Logout(ctx, login.Token)
	if _, err := svc.Authenticate(ctx, login.Token); !errors.Is(err, auth.ErrUnauthorized) {
		t.Fatalf("logged-out session should fail, got %v", err)
	}
}

func TestPasswordPolicyAndHashing(t *testing.T) {
	if err := auth.ValidatePassword("short"); err == nil {
		t.Fatal("short password should fail")
	}
	hash, err := auth.HashPassword("Test-Only-Passphrase-42")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if strings.Contains(hash, "Test-Only-Passphrase-42") {
		t.Fatal("hash must not contain the plaintext")
	}
	if !auth.VerifyPassword(hash, "Test-Only-Passphrase-42") {
		t.Fatal("correct password should verify")
	}
	if auth.VerifyPassword(hash, "TideMargin-Demo-2027") {
		t.Fatal("wrong password should not verify")
	}
}

func TestUserCRUDAndLastAdminGuard(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t, auth.Config{})
	admin, err := svc.Setup(ctx, "admin", "管理员", "Test-Only-Passphrase-42", "", "", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	viewer, err := svc.CreateUser(ctx, admin.User, "alice", "Alice", "alice@example.com", "Alice-Password-2026", model.RoleViewer)
	if err != nil {
		t.Fatalf("create viewer: %v", err)
	}
	if _, err := svc.CreateUser(ctx, admin.User, "ALICE", "", "", "Alice-Password-2026", model.RoleViewer); !errors.Is(err, auth.ErrConflict) {
		t.Fatalf("case-insensitive duplicate should conflict, got %v", err)
	}
	if _, err := svc.Login(ctx, "alice", "Alice-Password-2026", false, "", ""); err != nil {
		t.Fatalf("viewer login: %v", err)
	}
	if !auth.HasPermission(viewer.Role, auth.PermView) || auth.HasPermission(viewer.Role, auth.PermManageUsers) {
		t.Fatal("viewer permission matrix is wrong")
	}
	if !auth.HasPermission(model.RoleEditor, auth.PermManageSources) || !auth.HasPermission(model.RoleAdmin, auth.PermManageUsers) {
		t.Fatal("editor/admin permission matrix is wrong")
	}

	if _, err := svc.UpdateUser(ctx, admin.User, admin.User.ID, "", "", model.RoleViewer, true); !errors.Is(err, auth.ErrLastAdmin) {
		t.Fatalf("demoting last admin should fail, got %v", err)
	}
	if err := svc.DeleteUser(ctx, admin.User, admin.User.ID); !errors.Is(err, auth.ErrLastAdmin) {
		t.Fatalf("deleting last admin should fail, got %v", err)
	}

	promoted, err := svc.UpdateUser(ctx, admin.User, viewer.ID, "Alice", "", model.RoleAdmin, true)
	if err != nil || promoted.Role != model.RoleAdmin {
		t.Fatalf("promote viewer: %+v, %v", promoted, err)
	}
	if _, err := svc.UpdateUser(ctx, admin.User, admin.User.ID, "管理员", "", model.RoleViewer, true); err != nil {
		t.Fatalf("demote one of two admins: %v", err)
	}
}

func TestDisableRevokesSessions(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t, auth.Config{})
	admin, _ := svc.Setup(ctx, "admin", "", "Test-Only-Passphrase-42", "", "", "")
	viewer, err := svc.CreateUser(ctx, admin.User, "bob", "", "", "Bob-Password-2026", model.RoleViewer)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	login, err := svc.Login(ctx, "bob", "Bob-Password-2026", false, "", "")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if _, err := svc.UpdateUser(ctx, admin.User, viewer.ID, "", "", model.RoleViewer, false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := svc.Authenticate(ctx, login.Token); !errors.Is(err, auth.ErrUnauthorized) {
		t.Fatalf("disabled user session should be invalid, got %v", err)
	}
	if _, err := svc.Login(ctx, "bob", "Bob-Password-2026", false, "", ""); !errors.Is(err, auth.ErrUnauthorized) {
		t.Fatalf("disabled user login should fail, got %v", err)
	}
}

func TestExpiredSession(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t, auth.Config{SessionTTL: 20 * time.Millisecond})
	setup, err := svc.Setup(ctx, "admin", "", "Test-Only-Passphrase-42", "", "", "")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	time.Sleep(40 * time.Millisecond)
	if _, err := svc.Authenticate(ctx, setup.Token); !errors.Is(err, auth.ErrUnauthorized) {
		t.Fatalf("expired session should fail, got %v", err)
	}
}

func TestSetupTokenProtectsBootstrap(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t, auth.Config{SetupToken: "one-time-secret"})

	if !svc.SetupTokenRequired() {
		t.Fatal("SetupTokenRequired should be true when a token is configured")
	}
	base := []string{"admin", "管理员", "Test-Only-Passphrase-42"}
	if _, err := svc.Setup(ctx, base[0], base[1], base[2], "", "", ""); !errors.Is(err, auth.ErrSetupToken) {
		t.Fatalf("empty setup token = %v, want ErrSetupToken", err)
	}
	if _, err := svc.Setup(ctx, base[0], base[1], base[2], "wrong", "", ""); !errors.Is(err, auth.ErrSetupToken) {
		t.Fatalf("wrong setup token = %v, want ErrSetupToken", err)
	}
	if _, err := svc.SetupRequired(ctx); err != nil {
		t.Fatal(err)
	}
	if required, _ := svc.SetupRequired(ctx); !required {
		t.Fatal("failed setup attempts must not create an account")
	}
	result, err := svc.Setup(ctx, base[0], base[1], base[2], "  one-time-secret  ", "", "")
	if err != nil {
		t.Fatalf("setup with token: %v", err)
	}
	if result.User.Role != model.RoleAdmin || result.Token == "" {
		t.Fatalf("unexpected setup result: %+v", result)
	}
	if _, err := svc.Setup(ctx, "other", "", "Test-Only-Passphrase-42", "one-time-secret", "", ""); !errors.Is(err, auth.ErrConflict) {
		t.Fatalf("setup after bootstrap = %v, want ErrConflict", err)
	}
}
