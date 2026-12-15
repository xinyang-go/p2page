package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestStoreUsersAndSessions(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	u, err := st.CreateUser(ctx, "admin", "Administrator", "hash", "admin", 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(ctx, "admin", "Dup", "hash", "user", 100); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("expected duplicate username error, got %v", err)
	}
	if got, _ := st.CountEnabledAdmins(ctx); got != 1 {
		t.Fatalf("admins = %d", got)
	}
	if err := st.CreateSession(ctx, "sesshash", u.ID, 100, 200, "127.0.0.1", "ua"); err != nil {
		t.Fatal(err)
	}
	ss, err := st.GetSession(ctx, "sesshash")
	if err != nil || ss.UserID != u.ID || ss.ExpiresAt != 200 {
		t.Fatalf("get session: %+v %v", ss, err)
	}
	if err := st.DeleteOtherUserSessions(ctx, u.ID, "other"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetSession(ctx, "sesshash"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session should be deleted, got %v", err)
	}
	if err := st.PurgeExpiredSessions(ctx, 1000); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateUserAdmin(ctx, u.ID, "New Name", "user", true, 150); err != nil {
		t.Fatal(err)
	}
	u2, _ := st.GetUserByID(ctx, u.ID)
	if u2.DisplayName != "New Name" || u2.Role != "user" || !u2.Disabled {
		t.Fatalf("unexpected updated user: %+v", u2)
	}
}

func TestInviteRegistration(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	inv, err := st.CreateInvite(ctx, "P2P-TEST-TEST-TEST-TEST", "note", 1, nil, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.RegisterWithInvite(ctx, inv.Code, "alice", "Alice", "hash", 101)
	if err != nil || u.Username != "alice" || u.Role != "user" {
		t.Fatalf("register: %+v %v", u, err)
	}
	if _, err := st.RegisterWithInvite(ctx, inv.Code, "bob", "Bob", "hash", 102); !errors.Is(err, ErrInviteInvalid) {
		t.Fatalf("exhausted invite should fail, got %v", err)
	}
	expired := int64(200)
	inv2, _ := st.CreateInvite(ctx, "P2P-EXPIRED-CODE-0000-0000", "", 5, &expired, 0, 100)
	if _, err := st.RegisterWithInvite(ctx, inv2.Code, "bob", "Bob", "hash", 200); !errors.Is(err, ErrInviteInvalid) {
		t.Fatalf("expired invite should fail, got %v", err)
	}
	inv3, _ := st.CreateInvite(ctx, "P2P-REVOKED-CODE-0000-0000", "", 5, nil, 0, 100)
	_ = st.RevokeInvite(ctx, inv3.ID)
	if _, err := st.RegisterWithInvite(ctx, inv3.Code, "bob", "Bob", "hash", 101); !errors.Is(err, ErrInviteInvalid) {
		t.Fatalf("revoked invite should fail, got %v", err)
	}
	inv4, _ := st.CreateInvite(ctx, "P2P-UNIQUE-CODE-0000-000", "", 2, nil, 0, 100)
	if _, err := st.RegisterWithInvite(ctx, inv4.Code, "alice", "Dup", "hash", 101); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate username should fail, got %v", err)
	}
	// Failed registration must not consume an invitation.
	list, _ := st.ListInvites(ctx)
	for _, x := range list {
		if x.ID == inv4.ID && x.Uses != 0 {
			t.Fatalf("failed registration consumed invite: %+v", x)
		}
	}
}

func TestClientsAppsAndCascade(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	u, _ := st.CreateUser(ctx, "alice", "Alice", "hash", "user", 100)
	c, err := st.CreateClient(ctx, u.ID, "NAS", "tokenhash", "hint", 100)
	if err != nil {
		t.Fatal(err)
	}
	app, err := st.CreateApp(ctx, &App{UserID: u.ID, ClientID: c.ID, Appname: "nas", DisplayName: "NAS", UpstreamURL: "http://127.0.0.1:8080", IsPublic: true, ICEServersJSON: "[]", CreatedAt: 100, UpdatedAt: 100})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateApp(ctx, &App{UserID: u.ID, ClientID: c.ID, Appname: "nas", DisplayName: "Dup", UpstreamURL: "http://x", IsPublic: true, ICEServersJSON: "[]", CreatedAt: 100, UpdatedAt: 100}); !errors.Is(err, ErrAppnameTaken) {
		t.Fatalf("expected appname conflict, got %v", err)
	}
	if err := st.DeleteClient(ctx, c.ID, u.ID); !errors.Is(err, ErrClientHasApps) {
		t.Fatalf("expected ErrClientHasApps, got %v", err)
	}
	gotApp, owner, err := st.GetAppByHost(ctx, "nas", "alice")
	if err != nil || gotApp.ID != app.ID || owner.Username != "alice" {
		t.Fatalf("GetAppByHost: %+v %+v %v", gotApp, owner, err)
	}
	if _, _, err := st.GetAppByHost(ctx, "missing", "alice"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing app error: %v", err)
	}
	if err := st.DeleteApp(ctx, app.ID, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteClient(ctx, c.ID, u.ID); err != nil {
		t.Fatal(err)
	}
	// Recreate and verify deleting the owner cascades.
	c2, _ := st.CreateClient(ctx, u.ID, "NAS2", "tokenhash2", "hint", 100)
	if _, err := st.CreateApp(ctx, &App{UserID: u.ID, ClientID: c2.ID, Appname: "nas2", DisplayName: "NAS2", UpstreamURL: "http://x", IsPublic: false, ICEServersJSON: "[]", CreatedAt: 100, UpdatedAt: 100}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUser(ctx, u.ID); err != nil {
		t.Fatalf("cascade delete user: %v", err)
	}
	if _, err := st.GetClient(ctx, c2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("client should be deleted, got %v", err)
	}
	if _, _, err := st.GetAppByHost(ctx, "nas2", "alice"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("app should be deleted, got %v", err)
	}
}

func TestSettings(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	if _, err := st.GetSetting(ctx, "k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	_ = st.SetSetting(ctx, "k", "v1")
	_ = st.SetSetting(ctx, "k", "v2")
	if v, err := st.GetSetting(ctx, "k"); err != nil || v != "v2" {
		t.Fatalf("setting = %q %v", v, err)
	}
}
