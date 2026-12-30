package usecase_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
)

func mustAuth(t *testing.T, deps usecase.Dependencies, cfg usecase.Config) *usecase.UseCase {
	t.Helper()
	service, err := usecase.New(deps, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func TestNewRejectsIncompleteAssembly(t *testing.T) {
	for _, tc := range []struct {
		field  string
		change func(*usecase.Dependencies, *usecase.Config)
	}{
		{"AccountLookup", func(d *usecase.Dependencies, _ *usecase.Config) { d.AccountLookup = nil }},
		{"AccountStore", func(d *usecase.Dependencies, _ *usecase.Config) { d.AccountStore = nil }},
		{"Deletion", func(d *usecase.Dependencies, _ *usecase.Config) { d.Deletion = nil }},
		{"Restoration", func(d *usecase.Dependencies, _ *usecase.Config) { d.Restoration = nil }},
		{"Profiles", func(d *usecase.Dependencies, _ *usecase.Config) { d.Profiles = nil }},
		{"Transactions", func(d *usecase.Dependencies, _ *usecase.Config) { d.Transactions = nil }},
		{"Challenges", func(d *usecase.Dependencies, _ *usecase.Config) { d.Challenges = nil }},
		{"Limiter", func(d *usecase.Dependencies, _ *usecase.Config) { d.Limiter = nil }},
		{"Mailer", func(d *usecase.Dependencies, _ *usecase.Config) { d.Mailer = nil }},
		{"GenerateOTP", func(d *usecase.Dependencies, _ *usecase.Config) { d.GenerateOTP = nil }},
		{"HashOTP", func(d *usecase.Dependencies, _ *usecase.Config) { d.HashOTP = nil }},
		{"Tokens", func(d *usecase.Dependencies, _ *usecase.Config) { d.Tokens = nil }},
		{"Sessions", func(d *usecase.Dependencies, _ *usecase.Config) { d.Sessions = nil }},
		{"OTPLength", func(_ *usecase.Dependencies, c *usecase.Config) { c.OTPLength++ }},
		{"OTPTTL", func(_ *usecase.Dependencies, c *usecase.Config) { c.OTPTTL = 0 }},
		{"OTPMaxAttempts", func(_ *usecase.Dependencies, c *usecase.Config) { c.OTPMaxAttempts = 0 }},
		{"DeletionGracePeriod", func(_ *usecase.Dependencies, c *usecase.Config) { c.DeletionGracePeriod = 0 }},
	} {
		t.Run(tc.field, func(t *testing.T) {
			deps, cfg := testutil.AuthFixture(t)
			tc.change(&deps, &cfg)
			service, err := usecase.New(deps, cfg)
			if service != nil || !errors.Is(err, usecase.ErrVerificationUnavailable) || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("New returned (%v, %v), want error for %s", service, err, tc.field)
			}
		})
	}
}
