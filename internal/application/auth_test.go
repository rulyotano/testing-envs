package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/rulyotano/testing-envs/internal/application"
	"github.com/rulyotano/testing-envs/internal/domain"
	"github.com/rulyotano/testing-envs/internal/testutil"
)

var secret = []byte("0123456789abcdef0123456789abcdef")

func newAuth(t *testing.T) *application.AuthService {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("pw"), bcrypt.MinCost)
	require.NoError(t, err)
	auth, err := application.NewAuthService(testutil.Users{
		"alice": {Username: "alice", PasswordHash: string(hash), Role: domain.RoleUser},
	}, secret)
	require.NoError(t, err)
	return auth
}

func TestLogin(t *testing.T) {
	ctx, auth := context.Background(), newAuth(t)
	token, err := auth.Login(ctx, "alice", "pw")
	require.NoError(t, err)
	user, err := auth.Authenticate(ctx, token)
	require.NoError(t, err)
	assert.Equal(t, "alice", user.Username)

	_, err = auth.Login(ctx, "alice", "wrong")
	require.ErrorIs(t, err, domain.ErrUnauthenticated)
	_, err = auth.Login(ctx, "nobody", "pw")
	require.ErrorIs(t, err, domain.ErrUnauthenticated)
}

func TestAuthenticateRejects(t *testing.T) {
	sign := func(method jwt.SigningMethod, key any, sub string, expires *jwt.NumericDate) string {
		s, err := jwt.NewWithClaims(method, jwt.RegisteredClaims{Subject: sub, ExpiresAt: expires}).SignedString(key)
		require.NoError(t, err)
		return s
	}
	later, earlier := jwt.NewNumericDate(time.Now().Add(time.Hour)), jwt.NewNumericDate(time.Now().Add(-time.Hour))
	tests := map[string]string{
		"garbage":      "x",
		"wrong secret": sign(jwt.SigningMethodHS256, []byte("another"), "alice", later),
		"expired":      sign(jwt.SigningMethodHS256, secret, "alice", earlier),
		"no expiry":    sign(jwt.SigningMethodHS256, secret, "alice", nil),
		"unsigned":     sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, "alice", later),
		"removed user": sign(jwt.SigningMethodHS256, secret, "gone", later),
	}
	auth := newAuth(t)
	for name, token := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := auth.Authenticate(context.Background(), token)
			require.ErrorIs(t, err, domain.ErrUnauthenticated)
		})
	}
}
