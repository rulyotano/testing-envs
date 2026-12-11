package domain_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/rulyotano/testing-envs/internal/domain"
)

func TestNames(t *testing.T) {
	long := strings.Repeat("a", 30)
	tests := []struct {
		name     string
		validate func(string) error
		valid    []string
		invalid  []string
	}{
		{
			"environment", domain.ValidateEnvironmentName,
			[]string{"abc", "demo1", "null", long},
			[]string{"", "ab", "Demo", "1demo", "my-demo", "../x", "a/b", "demo\n", long + "a"},
		},
		{
			"service", domain.ValidateServiceName,
			[]string{"ab", "orders", "my-service", long},
			[]string{"", "a", "orders-", "../x", "rabbitmq", "orders-mongo", "orders-postgres", long + "a"},
		},
		{
			"user", func(s string) error { return (&domain.User{Username: s, Role: domain.RoleUser}).Validate() },
			[]string{"al", "alice"},
			[]string{"", "a", "Alice", "al.ice"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, v := range tt.valid {
				assert.NoError(t, tt.validate(v), v)
			}
			for _, v := range tt.invalid {
				assert.ErrorIs(t, tt.validate(v), domain.ErrInvalidInput, v)
			}
		})
	}
	assert.Error(t, (&domain.User{Username: "alice", Role: "root"}).Validate())
}

func TestCanModify(t *testing.T) {
	env := &domain.Environment{Owner: "alice"}
	assert.True(t, (&domain.User{Username: "alice", Role: domain.RoleUser}).CanModify(env))
	assert.False(t, (&domain.User{Username: "bob", Role: domain.RoleUser}).CanModify(env))
	assert.True(t, (&domain.User{Username: "bob", Role: domain.RoleAdmin}).CanModify(env))
}
