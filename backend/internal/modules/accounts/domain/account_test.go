package domain

import (
	"testing"
	"time"
)

func TestAccountState(t *testing.T) {
	timestamp := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name                                                  string
		account                                               Account
		active, blocked, deleted, anonymized, canAuthenticate bool
	}{
		{name: "active", account: Account{Status: StatusActive}, active: true, canAuthenticate: true},
		{name: "blocked", account: Account{Status: StatusBlocked}, blocked: true},
		{name: "deleted", account: Account{Status: StatusActive, DeletedAt: &timestamp}, active: true, deleted: true},
		{name: "anonymized", account: Account{Status: StatusActive, DeletedAt: &timestamp, AnonymizedAt: &timestamp}, active: true, deleted: true, anonymized: true},
		{name: "unknown status", account: Account{Status: "unknown"}},
		{name: "anonymized without deletion timestamp", account: Account{Status: StatusActive, AnonymizedAt: &timestamp}, active: true, anonymized: true},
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
	deleted := Account{Status: StatusActive, DeletedAt: &deletedAt}

	for _, tc := range []struct {
		name                         string
		account                      Account
		now                          time.Time
		canRestore, anonymizationDue bool
	}{
		{"before deadline", deleted, deadline.Add(-time.Nanosecond), true, false},
		{"at deadline", deleted, deadline, false, true},
		{"after deadline", deleted, deadline.Add(time.Nanosecond), false, true},
		{"not deleted", Account{Status: StatusActive}, deadline, false, false},
		{"already anonymized", Account{Status: StatusActive, DeletedAt: &deletedAt, AnonymizedAt: &deadline}, deadline, false, false},
		{"blocked before deadline", Account{Status: StatusBlocked, DeletedAt: &deletedAt}, deletedAt, true, false},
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
