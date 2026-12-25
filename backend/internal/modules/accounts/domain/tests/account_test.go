package domain_test

import (
	domain "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"testing"
	"time"
)

func TestAccountState(t *testing.T) {
	timestamp := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name                                                  string
		account                                               domain.Account
		active, blocked, deleted, anonymized, canAuthenticate bool
	}{
		{name: "active", account: domain.Account{Status: domain.StatusActive}, active: true, canAuthenticate: true},
		{name: "blocked", account: domain.Account{Status: domain.StatusBlocked}, blocked: true},
		{name: "deleted", account: domain.Account{Status: domain.StatusActive, DeletedAt: &timestamp}, active: true, deleted: true},
		{name: "anonymized", account: domain.Account{Status: domain.StatusActive, DeletedAt: &timestamp, AnonymizedAt: &timestamp}, active: true, deleted: true, anonymized: true},
		{name: "unknown status", account: domain.Account{Status: "unknown"}},
		{name: "anonymized without deletion timestamp", account: domain.Account{Status: domain.StatusActive, AnonymizedAt: &timestamp}, active: true, anonymized: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, check := range []struct {
				method    string
				got, want bool
			}{
				{"IsActive", tc.account.IsActive(), tc.active},
				{"IsBlocked", tc.account.IsBlocked(), tc.blocked},
				{"IsDeleted", tc.account.IsDeleted(), tc.deleted},
				{"IsAnonymized", tc.account.IsAnonymized(), tc.anonymized},
				{"CanAuthenticate", tc.account.CanAuthenticate(), tc.canAuthenticate},
			} {
				if check.got != check.want {
					t.Errorf("%s() = %t, want %t", check.method, check.got, check.want)
				}
			}
		})
	}
}

func TestAccountLifecycle(t *testing.T) {
	deletedAt := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	gracePeriod := 24 * time.Hour
	deadline := deletedAt.Add(gracePeriod)
	deleted := domain.Account{Status: domain.StatusActive, DeletedAt: &deletedAt}

	for _, tc := range []struct {
		name                         string
		account                      domain.Account
		now                          time.Time
		canRestore, anonymizationDue bool
	}{
		{"before deadline", deleted, deadline.Add(-time.Nanosecond), true, false},
		{"at deadline", deleted, deadline, false, true},
		{"after deadline", deleted, deadline.Add(time.Nanosecond), false, true},
		{"not deleted", domain.Account{Status: domain.StatusActive}, deadline, false, false},
		{"already anonymized", domain.Account{Status: domain.StatusActive, DeletedAt: &deletedAt, AnonymizedAt: &deadline}, deadline, false, false},
		{"blocked before deadline", domain.Account{Status: domain.StatusBlocked, DeletedAt: &deletedAt}, deletedAt, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.account.CanRestore(tc.now, gracePeriod); got != tc.canRestore {
				t.Errorf("CanRestore() = %t, want %t", got, tc.canRestore)
			}
			if got := tc.account.IsAnonymizationDue(tc.now, gracePeriod); got != tc.anonymizationDue {
				t.Errorf("IsAnonymizationDue() = %t, want %t", got, tc.anonymizationDue)
			}
		})
	}
}
