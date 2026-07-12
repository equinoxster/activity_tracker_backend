package store

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUsers_CreateListUpdateDelete(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	u, err := s.CreateUser(ctx, "okko", "hash1", "user")
	require.NoError(t, err)
	require.Equal(t, "okko", u.Username)
	require.Equal(t, "user", u.Role)
	require.False(t, u.Disabled)

	// Duplicate username (case-insensitive via citext).
	_, err = s.CreateUser(ctx, "OKKO", "hash2", "user")
	require.ErrorIs(t, err, ErrUsernameTaken)

	users, err := s.ListUsers(ctx)
	require.NoError(t, err)
	require.Len(t, users, 2) // placeholder admin + okko

	role := "admin"
	disabled := true
	require.NoError(t, s.UpdateUser(ctx, u.ID, nil, &role, &disabled))
	got, _, err := s.GetUserByUsername(ctx, "okko")
	require.NoError(t, err)
	require.Equal(t, "admin", got.Role)
	require.True(t, got.Disabled)

	require.NoError(t, s.DeleteUser(ctx, u.ID))
	gone, _, err := s.GetUserByUsername(ctx, "okko")
	require.NoError(t, err)
	require.Nil(t, gone)
}

func TestTokens_ResolveRevokeAndDisabledUser(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	u, err := s.CreateUser(ctx, "runner", "hash", "user")
	require.NoError(t, err)
	require.NoError(t, s.CreateToken(ctx, "tokhash1", u.ID))

	resolved, err := s.ResolveToken(ctx, "tokhash1")
	require.NoError(t, err)
	require.NotNil(t, resolved)
	require.Equal(t, u.ID, resolved.ID)

	// Unknown token.
	unknown, err := s.ResolveToken(ctx, "nope")
	require.NoError(t, err)
	require.Nil(t, unknown)

	// Disabling the user kills the token (deleted + join guard).
	disabled := true
	require.NoError(t, s.UpdateUser(ctx, u.ID, nil, nil, &disabled))
	dead, err := s.ResolveToken(ctx, "tokhash1")
	require.NoError(t, err)
	require.Nil(t, dead)

	// Deleting a user cascades their tokens.
	enabled := false
	require.NoError(t, s.UpdateUser(ctx, u.ID, nil, nil, &enabled))
	require.NoError(t, s.CreateToken(ctx, "tokhash2", u.ID))
	require.NoError(t, s.DeleteUser(ctx, u.ID))
	after, err := s.ResolveToken(ctx, "tokhash2")
	require.NoError(t, err)
	require.Nil(t, after)

	// Explicit revoke.
	admin, _, err := s.GetUserByUsername(ctx, "admin")
	require.NoError(t, err)
	require.NoError(t, s.CreateToken(ctx, "tokhash3", admin.ID))
	require.NoError(t, s.DeleteToken(ctx, "tokhash3"))
	revoked, err := s.ResolveToken(ctx, "tokhash3")
	require.NoError(t, err)
	require.Nil(t, revoked)
}

func TestBootstrapAdmin_FillsPlaceholderOnce(t *testing.T) {
	resetDB(t)
	ctx := context.Background()
	s := New(testPool)

	needs, err := s.NeedsBootstrapAdmin(ctx)
	require.NoError(t, err)
	require.True(t, needs)

	require.NoError(t, s.EnsureBootstrapAdmin(ctx, "okko", "realhash"))
	u, hash, err := s.GetUserByUsername(ctx, "okko")
	require.NoError(t, err)
	require.NotNil(t, u)
	require.Equal(t, int64(1), u.ID)
	require.Equal(t, "admin", u.Role)
	require.Equal(t, "realhash", hash)

	needs, err = s.NeedsBootstrapAdmin(ctx)
	require.NoError(t, err)
	require.False(t, needs)

	// Second call is a no-op.
	require.NoError(t, s.EnsureBootstrapAdmin(ctx, "other", "otherhash"))
	still, _, err := s.GetUserByUsername(ctx, "okko")
	require.NoError(t, err)
	require.NotNil(t, still)

	admins, err := s.CountAdmins(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, admins)
}
