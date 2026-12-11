package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/rulyotano/testing-envs/internal/domain"
)

const tokenTTL = 8 * time.Hour

// AuthService logs users in and checks their tokens.
type AuthService struct {
	users     domain.UserRepository
	secret    []byte
	dummyHash []byte
}

// NewAuthService returns an AuthService that signs tokens with secret.
func NewAuthService(users domain.UserRepository, secret []byte) (*AuthService, error) {
	// Compared against when a user does not exist, so that the response time does not reveal
	// which usernames are real.
	dummy, err := bcrypt.GenerateFromPassword(secret[:min(len(secret), 32)], bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("preparing password check: %w", err)
	}
	return &AuthService{users: users, secret: secret, dummyHash: dummy}, nil
}

// Login checks a password and returns a token.
func (s *AuthService) Login(ctx context.Context, username, password string) (string, error) {
	hash := s.dummyHash
	user, err := s.users.Get(ctx, username)
	switch {
	case err == nil:
		hash = []byte(user.PasswordHash)
	case !errors.Is(err, domain.ErrUserNotFound):
		return "", fmt.Errorf("finding user: %w", err)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil || user == nil {
		return "", fmt.Errorf("%w: wrong username or password", domain.ErrUnauthenticated)
	}
	now := time.Now()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.RegisteredClaims{
		Subject:   user.Username,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(tokenTTL)),
	}).SignedString(s.secret)
	if err != nil {
		return "", fmt.Errorf("signing token: %w", err)
	}
	return token, nil
}

// Authenticate returns the user a token belongs to. The role is looked up every time, so a
// removed or demoted user loses access when the API restarts.
func (s *AuthService) Authenticate(ctx context.Context, token string) (*domain.User, error) {
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return s.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired())
	if err != nil {
		return nil, fmt.Errorf("%w: invalid or expired token", domain.ErrUnauthenticated)
	}
	user, err := s.users.Get(ctx, claims.Subject)
	if errors.Is(err, domain.ErrUserNotFound) {
		return nil, fmt.Errorf("%w: unknown user", domain.ErrUnauthenticated)
	}
	if err != nil {
		return nil, fmt.Errorf("finding user: %w", err)
	}
	return user, nil
}
