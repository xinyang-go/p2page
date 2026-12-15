// Package store implements SQLite persistence for p2page.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound       = errors.New("not found")
	ErrUsernameTaken  = errors.New("username already exists")
	ErrAppnameTaken   = errors.New("appname already exists")
	ErrInviteInvalid  = errors.New("invite is invalid or exhausted")
	ErrClientHasApps  = errors.New("client still has apps")
	ErrInviteCodeUsed = errors.New("invite code collision")
)

// Store wraps the SQLite connection pool.
type Store struct {
	db *sql.DB
}

// User is a dashboard account.
type User struct {
	ID           int64
	Username     string
	DisplayName  string
	PasswordHash string
	Role         string
	Disabled     bool
	CreatedAt    int64
	UpdatedAt    int64
}

// IsAdmin reports whether the user has the administrator role.
func (u *User) IsAdmin() bool { return u.Role == "admin" }

// Session is a browser dashboard login session.
type Session struct {
	TokenHash  string
	UserID     int64
	CreatedAt  int64
	ExpiresAt  int64
	LastSeenAt int64
	IP         string
	UserAgent  string
}

// Invite is an invitation code.
type Invite struct {
	ID              int64
	Code            string
	Note            string
	MaxUses         int
	Uses            int
	ExpiresAt       *int64
	Revoked         bool
	CreatedBy       int64
	CreatorUsername string
	CreatedAt       int64
}

// Client is a registered p2page-client instance.
type Client struct {
	ID         int64
	UserID     int64
	Name       string
	TokenHash  string
	TokenHint  string
	Enabled    bool
	CreatedAt  int64
	LastSeenAt *int64
	LastIP     string
}

// App is an upstream application exposed at <appname>-<username>.<domain>.
type App struct {
	ID             int64
	UserID         int64
	ClientID       int64
	Appname        string
	DisplayName    string
	UpstreamURL    string
	IsPublic       bool
	ICEServersJSON string
	CreatedAt      int64
	UpdatedAt      int64
}

// UserSummary is the admin-facing user listing row.
type UserSummary struct {
	ID          int64
	Username    string
	DisplayName string
	Role        string
	Disabled    bool
	CreatedAt   int64
	ClientCount int
	AppCount    int
}

// Open initialises the SQLite database at path.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// SQLite allows one writer at a time. A small pool keeps reads concurrent
	// while avoiding SQLITE_BUSY storms; busy_timeout handles the rest.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(0)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  username TEXT NOT NULL UNIQUE,
  display_name TEXT NOT NULL,
  password_hash TEXT NOT NULL,
  role TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('admin','user')),
  disabled INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS invites (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  code TEXT NOT NULL UNIQUE,
  note TEXT NOT NULL DEFAULT '',
  max_uses INTEGER NOT NULL DEFAULT 1,
  uses INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER,
  revoked INTEGER NOT NULL DEFAULT 0,
  created_by INTEGER,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS clients (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  token_hint TEXT NOT NULL,
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  last_seen_at INTEGER,
  last_ip TEXT NOT NULL DEFAULT '',
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_clients_user ON clients(user_id);
CREATE INDEX IF NOT EXISTS idx_clients_token ON clients(token_hash);
CREATE TABLE IF NOT EXISTS apps (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL,
  client_id INTEGER NOT NULL,
  appname TEXT NOT NULL,
  display_name TEXT NOT NULL,
  upstream_url TEXT NOT NULL,
  is_public INTEGER NOT NULL DEFAULT 1,
  ice_servers TEXT NOT NULL DEFAULT '[]',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  UNIQUE (user_id, appname),
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
  FOREIGN KEY (client_id) REFERENCES clients(id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS idx_apps_user ON apps(user_id);
CREATE INDEX IF NOT EXISTS idx_apps_client ON apps(client_id);
CREATE TABLE IF NOT EXISTS auth_sessions (
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL,
  ip TEXT NOT NULL DEFAULT '',
  user_agent TEXT NOT NULL DEFAULT '',
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_sessions_user ON auth_sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires ON auth_sessions(expires_at);
CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
`
	_, err := s.db.Exec(schema)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

func nowUnix() int64 { return time.Now().Unix() }

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) CountEnabledAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role='admin' AND disabled=0`).Scan(&n)
	return n, err
}

// CreateUser inserts a user. username must already be normalised.
func (s *Store) CreateUser(ctx context.Context, username, displayName, passwordHash, role string, now int64) (*User, error) {
	if now == 0 {
		now = nowUnix()
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO users(username, display_name, password_hash, role, disabled, created_at, updated_at)
		 VALUES(?,?,?,?,0,?,?)`, username, displayName, passwordHash, role, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: users.username") {
			return nil, ErrUsernameTaken
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &User{ID: id, Username: username, DisplayName: displayName, PasswordHash: passwordHash, Role: role, CreatedAt: now, UpdatedAt: now}, nil
}

func scanUser(scanner interface{ Scan(...any) error }) (*User, error) {
	var u User
	var disabled int
	err := scanner.Scan(&u.ID, &u.Username, &u.DisplayName, &u.PasswordHash, &u.Role, &disabled, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Disabled = disabled != 0
	return &u, nil
}

const userColumns = `id, username, display_name, password_hash, role, disabled, created_at, updated_at`

func (s *Store) GetUserByID(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id=?`, id))
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE username=?`, username))
}

func (s *Store) UpdateUserProfile(ctx context.Context, id int64, displayName string, now int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET display_name=?, updated_at=? WHERE id=?`, displayName, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateUserPassword(ctx context.Context, id int64, passwordHash string, now int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET password_hash=?, updated_at=? WHERE id=?`, passwordHash, now, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetUserDisabled(ctx context.Context, id int64, disabled bool, now int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET disabled=?, updated_at=? WHERE id=?`, boolToInt(disabled), now, id)
	return err
}

func (s *Store) SetUserRole(ctx context.Context, id int64, role string, now int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET role=?, updated_at=? WHERE id=?`, role, now, id)
	return err
}

func (s *Store) UpdateUserAdmin(ctx context.Context, id int64, displayName, role string, disabled bool, now int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE users SET display_name=?, role=?, disabled=?, updated_at=? WHERE id=?`,
		displayName, role, boolToInt(disabled), now, id)
	return err
}

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListUserSummaries(ctx context.Context) ([]UserSummary, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT u.id, u.username, u.display_name, u.role, u.disabled, u.created_at,
		       (SELECT COUNT(*) FROM clients c WHERE c.user_id=u.id),
		       (SELECT COUNT(*) FROM apps a WHERE a.user_id=u.id)
		FROM users u ORDER BY u.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserSummary
	for rows.Next() {
		var x UserSummary
		var disabled int
		if err := rows.Scan(&x.ID, &x.Username, &x.DisplayName, &x.Role, &disabled, &x.CreatedAt, &x.ClientCount, &x.AppCount); err != nil {
			return nil, err
		}
		x.Disabled = disabled != 0
		out = append(out, x)
	}
	return out, rows.Err()
}

// ---- Sessions ----

func (s *Store) CreateSession(ctx context.Context, tokenHash string, userID int64, now, expiresAt int64, ip, userAgent string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO auth_sessions(token_hash, user_id, created_at, expires_at, last_seen_at, ip, user_agent)
		 VALUES(?,?,?,?,?,?,?)`, tokenHash, userID, now, expiresAt, now, ip, userAgent)
	return err
}

func (s *Store) GetSession(ctx context.Context, tokenHash string) (*Session, error) {
	var ss Session
	err := s.db.QueryRowContext(ctx,
		`SELECT token_hash, user_id, created_at, expires_at, last_seen_at, ip, user_agent
		 FROM auth_sessions WHERE token_hash=?`, tokenHash).
		Scan(&ss.TokenHash, &ss.UserID, &ss.CreatedAt, &ss.ExpiresAt, &ss.LastSeenAt, &ss.IP, &ss.UserAgent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &ss, nil
}

func (s *Store) TouchSession(ctx context.Context, tokenHash string, now int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE auth_sessions SET last_seen_at=? WHERE token_hash=?`, now, tokenHash)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE token_hash=?`, tokenHash)
	return err
}

func (s *Store) DeleteUserSessions(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE user_id=?`, userID)
	return err
}

func (s *Store) DeleteOtherUserSessions(ctx context.Context, userID int64, keepHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE user_id=? AND token_hash<>?`, userID, keepHash)
	return err
}

func (s *Store) PurgeExpiredSessions(ctx context.Context, now int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE expires_at<=?`, now)
	return err
}

// ---- Invites ----

func (s *Store) CreateInvite(ctx context.Context, code, note string, maxUses int, expiresAt *int64, createdBy, now int64) (*Invite, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO invites(code, note, max_uses, uses, expires_at, revoked, created_by, created_at)
		 VALUES(?,?,?,0,?,0,?,?)`, code, note, maxUses, expiresAt, createdBy, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: invites.code") {
			return nil, ErrInviteCodeUsed
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &Invite{ID: id, Code: code, Note: note, MaxUses: maxUses, ExpiresAt: expiresAt, CreatedBy: createdBy, CreatedAt: now}, nil
}

func (s *Store) ListInvites(ctx context.Context) ([]Invite, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.code, i.note, i.max_uses, i.uses, i.expires_at, i.revoked, COALESCE(i.created_by,0), i.created_at,
		       COALESCE(u.username, '')
		FROM invites i LEFT JOIN users u ON u.id=i.created_by
		ORDER BY i.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		var inv Invite
		var revoked int
		var expires sql.NullInt64
		if err := rows.Scan(&inv.ID, &inv.Code, &inv.Note, &inv.MaxUses, &inv.Uses, &expires, &revoked, &inv.CreatedBy, &inv.CreatedAt, &inv.CreatorUsername); err != nil {
			return nil, err
		}
		if expires.Valid {
			v := expires.Int64
			inv.ExpiresAt = &v
		}
		inv.Revoked = revoked != 0
		out = append(out, inv)
	}
	return out, rows.Err()
}

func (s *Store) RevokeInvite(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE invites SET revoked=1 WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteInvite(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM invites WHERE id=?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RegisterWithInvite atomically validates/consumes an invitation and creates
// the user account.
func (s *Store) RegisterWithInvite(ctx context.Context, code, username, displayName, passwordHash string, now int64) (*User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var invID int64
	var maxUses, uses, revoked int
	var expires sql.NullInt64
	err = tx.QueryRowContext(ctx,
		`SELECT id, max_uses, uses, expires_at, revoked FROM invites WHERE code=?`, code).
		Scan(&invID, &maxUses, &uses, &expires, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInviteInvalid
	}
	if err != nil {
		return nil, err
	}
	if revoked != 0 || (maxUses > 0 && uses >= maxUses) || (expires.Valid && expires.Int64 <= now) {
		return nil, ErrInviteInvalid
	}
	if _, err := tx.ExecContext(ctx, `UPDATE invites SET uses=uses+1 WHERE id=?`, invID); err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx,
		`INSERT INTO users(username, display_name, password_hash, role, disabled, created_at, updated_at)
		 VALUES(?,?,?,'user',0,?,?)`, username, displayName, passwordHash, now, now)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: users.username") {
			return nil, ErrUsernameTaken
		}
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &User{ID: id, Username: username, DisplayName: displayName, PasswordHash: passwordHash, Role: "user", CreatedAt: now, UpdatedAt: now}, nil
}

// ---- Clients ----

func (s *Store) CreateClient(ctx context.Context, userID int64, name, tokenHash, tokenHint string, now int64) (*Client, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO clients(user_id, name, token_hash, token_hint, enabled, created_at)
		 VALUES(?,?,?,?,1,?)`, userID, name, tokenHash, tokenHint, now)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &Client{ID: id, UserID: userID, Name: name, TokenHash: tokenHash, TokenHint: tokenHint, Enabled: true, CreatedAt: now}, nil
}

const clientColumns = `id, user_id, name, token_hash, token_hint, enabled, created_at, last_seen_at, last_ip`

func scanClient(scanner interface{ Scan(...any) error }) (*Client, error) {
	var c Client
	var enabled int
	var lastSeen sql.NullInt64
	err := scanner.Scan(&c.ID, &c.UserID, &c.Name, &c.TokenHash, &c.TokenHint, &enabled, &c.CreatedAt, &lastSeen, &c.LastIP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.Enabled = enabled != 0
	if lastSeen.Valid {
		v := lastSeen.Int64
		c.LastSeenAt = &v
	}
	return &c, nil
}

func (s *Store) GetClient(ctx context.Context, id int64) (*Client, error) {
	return scanClient(s.db.QueryRowContext(ctx, `SELECT `+clientColumns+` FROM clients WHERE id=?`, id))
}

func (s *Store) GetClientByTokenHash(ctx context.Context, tokenHash string) (*Client, error) {
	return scanClient(s.db.QueryRowContext(ctx, `SELECT `+clientColumns+` FROM clients WHERE token_hash=?`, tokenHash))
}

func (s *Store) ListClientsByUser(ctx context.Context, userID int64) ([]Client, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+clientColumns+` FROM clients WHERE user_id=? ORDER BY id ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Client
	for rows.Next() {
		var c Client
		var enabled int
		var lastSeen sql.NullInt64
		if err := rows.Scan(&c.ID, &c.UserID, &c.Name, &c.TokenHash, &c.TokenHint, &enabled, &c.CreatedAt, &lastSeen, &c.LastIP); err != nil {
			return nil, err
		}
		c.Enabled = enabled != 0
		if lastSeen.Valid {
			v := lastSeen.Int64
			c.LastSeenAt = &v
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) UpdateClientName(ctx context.Context, id, userID int64, name string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE clients SET name=? WHERE id=? AND user_id=?`, name, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetClientEnabled(ctx context.Context, id, userID int64, enabled bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE clients SET enabled=? WHERE id=? AND user_id=?`, boolToInt(enabled), id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) RotateClientToken(ctx context.Context, id, userID int64, tokenHash, tokenHint string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE clients SET token_hash=?, token_hint=? WHERE id=? AND user_id=?`, tokenHash, tokenHint, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteClient(ctx context.Context, id, userID int64) error {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM apps WHERE client_id=?`, id).Scan(&count)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrClientHasApps
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM clients WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) TouchClientSeen(ctx context.Context, id int64, now int64, ip string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE clients SET last_seen_at=?, last_ip=? WHERE id=?`, now, ip, id)
	return err
}

// ---- Apps ----

const appColumns = `id, user_id, client_id, appname, display_name, upstream_url, is_public, ice_servers, created_at, updated_at`

func scanApp(scanner interface{ Scan(...any) error }) (*App, error) {
	var a App
	var pub int
	err := scanner.Scan(&a.ID, &a.UserID, &a.ClientID, &a.Appname, &a.DisplayName, &a.UpstreamURL, &pub, &a.ICEServersJSON, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a.IsPublic = pub != 0
	return &a, nil
}

func (s *Store) CreateApp(ctx context.Context, a *App) (*App, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO apps(user_id, client_id, appname, display_name, upstream_url, is_public, ice_servers, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?)`,
		a.UserID, a.ClientID, a.Appname, a.DisplayName, a.UpstreamURL, boolToInt(a.IsPublic), a.ICEServersJSON, a.CreatedAt, a.UpdatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: apps.user_id, apps.appname") {
			return nil, ErrAppnameTaken
		}
		if strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
			return nil, ErrNotFound
		}
		return nil, err
	}
	a.ID, _ = res.LastInsertId()
	return a, nil
}

func (s *Store) ListAppsByUser(ctx context.Context, userID int64) ([]App, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+appColumns+` FROM apps WHERE user_id=? ORDER BY id ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []App
	for rows.Next() {
		var a App
		var pub int
		if err := rows.Scan(&a.ID, &a.UserID, &a.ClientID, &a.Appname, &a.DisplayName, &a.UpstreamURL, &pub, &a.ICEServersJSON, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		a.IsPublic = pub != 0
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) GetApp(ctx context.Context, id int64) (*App, error) {
	return scanApp(s.db.QueryRowContext(ctx, `SELECT `+appColumns+` FROM apps WHERE id=?`, id))
}

func (s *Store) UpdateApp(ctx context.Context, a *App) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE apps SET client_id=?, appname=?, display_name=?, upstream_url=?, is_public=?, ice_servers=?, updated_at=?
		 WHERE id=? AND user_id=?`,
		a.ClientID, a.Appname, a.DisplayName, a.UpstreamURL, boolToInt(a.IsPublic), a.ICEServersJSON, a.UpdatedAt, a.ID, a.UserID)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed: apps.user_id, apps.appname") {
			return ErrAppnameTaken
		}
		if strings.Contains(err.Error(), "FOREIGN KEY constraint failed") {
			return ErrNotFound
		}
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteApp(ctx context.Context, id, userID int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM apps WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetAppByHost resolves hostname components to an app and its owner.
func (s *Store) GetAppByHost(ctx context.Context, appname, username string) (*App, *User, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT a.id, a.user_id, a.client_id, a.appname, a.display_name, a.upstream_url, a.is_public, a.ice_servers, a.created_at, a.updated_at,
		       u.id, u.username, u.display_name, u.password_hash, u.role, u.disabled, u.created_at, u.updated_at
		FROM apps a JOIN users u ON u.id=a.user_id
		WHERE a.appname=? AND u.username=?`, appname, username)
	var a App
	var pub int
	var u User
	var disabled int
	err := row.Scan(&a.ID, &a.UserID, &a.ClientID, &a.Appname, &a.DisplayName, &a.UpstreamURL, &pub, &a.ICEServersJSON, &a.CreatedAt, &a.UpdatedAt,
		&u.ID, &u.Username, &u.DisplayName, &u.PasswordHash, &u.Role, &disabled, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	a.IsPublic = pub != 0
	u.Disabled = disabled != 0
	return &a, &u, nil
}

// ---- Settings ----

func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO settings(key, value) VALUES(?,?)
		 ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}
