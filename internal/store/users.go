// internal/store/users.go
package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// User is an account row without its password hash.
type User struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	Disabled  bool      `json:"disabled"`
	CreatedAt time.Time `json:"created_at"`
}

var ErrUsernameTaken = errors.New("username already taken")

func (s *PG) CreateUser(ctx context.Context, username, passwordHash, role string) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users (username, password_hash, role) VALUES ($1, $2, $3)
		 RETURNING id, username, role, disabled, created_at`,
		username, passwordHash, role,
	).Scan(&u.ID, &u.Username, &u.Role, &u.Disabled, &u.CreatedAt)
	if err != nil && isUniqueViolation(err) {
		return User{}, ErrUsernameTaken
	}
	return u, err
}

func isUniqueViolation(err error) bool {
	// pgconn.PgError code 23505; string match keeps the import surface small.
	return err != nil &&
		(strings.Contains(err.Error(), "23505") || strings.Contains(err.Error(), "duplicate key"))
}

// GetUserByUsername returns the user and password hash, or (nil, "", nil) when absent.
func (s *PG) GetUserByUsername(ctx context.Context, username string) (*User, string, error) {
	var u User
	var hash string
	err := s.pool.QueryRow(ctx,
		`SELECT id, username, role, disabled, created_at, password_hash
		 FROM users WHERE username = $1`,
		username,
	).Scan(&u.ID, &u.Username, &u.Role, &u.Disabled, &u.CreatedAt, &hash)
	switch {
	case err == nil:
		return &u, hash, nil
	case errors.Is(err, pgx.ErrNoRows):
		return nil, "", nil
	default:
		return nil, "", err
	}
}

// GetUserByID returns the user, or nil when absent.
func (s *PG) GetUserByID(ctx context.Context, id int64) (*User, error) {
	var u User
	err := s.pool.QueryRow(ctx,
		`SELECT id, username, role, disabled, created_at FROM users WHERE id = $1`,
		id,
	).Scan(&u.ID, &u.Username, &u.Role, &u.Disabled, &u.CreatedAt)
	switch {
	case err == nil:
		return &u, nil
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	default:
		return nil, err
	}
}

func (s *PG) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, username, role, disabled, created_at FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.Role, &u.Disabled, &u.CreatedAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// UpdateUser patches the provided fields; nil fields stay untouched.
func (s *PG) UpdateUser(ctx context.Context, id int64, passwordHash *string, role *string, disabled *bool) error {
	if passwordHash != nil {
		if _, err := s.pool.Exec(ctx, `UPDATE users SET password_hash = $1 WHERE id = $2`, *passwordHash, id); err != nil {
			return err
		}
	}
	if role != nil {
		if _, err := s.pool.Exec(ctx, `UPDATE users SET role = $1 WHERE id = $2`, *role, id); err != nil {
			return err
		}
	}
	if disabled != nil {
		if _, err := s.pool.Exec(ctx, `UPDATE users SET disabled = $1 WHERE id = $2`, *disabled, id); err != nil {
			return err
		}
		if *disabled {
			// A disabled user must not keep live sessions.
			if _, err := s.pool.Exec(ctx, `DELETE FROM auth_tokens WHERE user_id = $1`, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// DeleteUser removes the user; all their data and tokens cascade.
func (s *PG) DeleteUser(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	return err
}

func (s *PG) CountAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM users WHERE role = 'admin' AND NOT disabled AND password_hash <> ''`).Scan(&n)
	return n, err
}

func (s *PG) CreateToken(ctx context.Context, tokenHash string, userID int64) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO auth_tokens (token_hash, user_id) VALUES ($1, $2)`, tokenHash, userID)
	return err
}

// ResolveToken returns the token's user, or nil when the token is unknown or
// the user is disabled. last_used_at updates best-effort.
func (s *PG) ResolveToken(ctx context.Context, tokenHash string) (*User, error) {
	var u User
	err := s.pool.QueryRow(ctx,
		`SELECT u.id, u.username, u.role, u.disabled, u.created_at
		 FROM auth_tokens t INNER JOIN users u ON u.id = t.user_id
		 WHERE t.token_hash = $1 AND NOT u.disabled AND t.expires_at > now()`,
		tokenHash,
	).Scan(&u.ID, &u.Username, &u.Role, &u.Disabled, &u.CreatedAt)
	switch {
	case err == nil:
		// Sliding expiry: every authenticated use renews the 90-day window,
		// piggybacking on the last_used_at write that already happens here.
		_, _ = s.pool.Exec(ctx,
			`UPDATE auth_tokens SET last_used_at = now(), expires_at = now() + interval '90 days'
			 WHERE token_hash = $1`, tokenHash)
		return &u, nil
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	default:
		return nil, err
	}
}

func (s *PG) DeleteToken(ctx context.Context, tokenHash string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM auth_tokens WHERE token_hash = $1`, tokenHash)
	return err
}

// NeedsBootstrapAdmin reports whether the placeholder admin still has no
// password and no real user exists yet.
func (s *PG) NeedsBootstrapAdmin(ctx context.Context) (bool, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM users WHERE password_hash <> ''`).Scan(&n)
	return n == 0, err
}

// EnsureBootstrapAdmin turns the migration's placeholder admin (user 1, empty
// hash) into the real admin account. No-op once any real user exists.
func (s *PG) EnsureBootstrapAdmin(ctx context.Context, username, passwordHash string) error {
	needs, err := s.NeedsBootstrapAdmin(ctx)
	if err != nil || !needs {
		return err
	}
	_, err = s.pool.Exec(ctx,
		`UPDATE users SET username = $1, password_hash = $2, role = 'admin', disabled = false
		 WHERE id = 1 AND password_hash = ''`,
		username, passwordHash)
	return err
}

// LoginAttempt is one audit row for a login try (successful or not).
type LoginAttempt struct {
	ID       int64     `json:"id"`
	At       time.Time `json:"at"`
	IP       string    `json:"ip"`
	Username string    `json:"username"`
	Success  bool      `json:"success"`
}

func (s *PG) RecordLoginAttempt(ctx context.Context, ip, username string, success bool) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO login_attempts (ip, username, success) VALUES ($1, $2, $3)`,
		ip, username, success)
	return err
}

func (s *PG) ListLoginAttempts(ctx context.Context, limit int) ([]LoginAttempt, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, at, ip, username, success FROM login_attempts ORDER BY at DESC, id DESC LIMIT $1`,
		limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	attempts := []LoginAttempt{}
	for rows.Next() {
		var a LoginAttempt
		if err := rows.Scan(&a.ID, &a.At, &a.IP, &a.Username, &a.Success); err != nil {
			return nil, err
		}
		attempts = append(attempts, a)
	}
	return attempts, rows.Err()
}
