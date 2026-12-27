package usecase_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/accounts/usecase"
)

type anonymizationFixture struct {
	usecase.Repository
	account                                      domain.Account
	calls                                        []string
	profileErr, updateErr, cleanupErr, commitErr error
	inTransaction                                bool
}

func (f *anonymizationFixture) WithTx(ctx context.Context, fn func(context.Context) error) error {
	f.inTransaction = true
	err := fn(ctx)
	f.inTransaction = false
	if err != nil || f.commitErr != nil {
		return errors.Join(err, f.commitErr)
	}
	f.calls = append(f.calls, "commit")
	return nil
}

func (f *anonymizationFixture) GetForUpdate(context.Context, uuid.UUID) (*domain.Account, error) {
	f.calls = append(f.calls, "lock")
	return &f.account, nil
}

func (f *anonymizationFixture) DeleteProfile(context.Context, uuid.UUID) error {
	f.calls = append(f.calls, "profile")
	if !f.inTransaction {
		return errors.New("profile delete outside transaction")
	}
	return f.profileErr
}

func (f *anonymizationFixture) Anonymize(_ context.Context, _ uuid.UUID, now, cutoff time.Time) (*domain.Account, error) {
	f.calls = append(f.calls, "account")
	if !f.inTransaction || f.account.DeletedAt.After(cutoff) {
		return nil, errors.New("invalid anonymization transaction or cutoff")
	}
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	f.account.Email, f.account.AnonymizedAt = nil, &now
	f.account.AuthVersion++
	return &f.account, nil
}

func (f *anonymizationFixture) RevokeAccountSessions(_ context.Context, id uuid.UUID, version int64) error {
	f.calls = append(f.calls, "cleanup")
	if f.inTransaction || id != f.account.ID || version != f.account.AuthVersion-1 {
		return errors.New("invalid cleanup transaction, account or version")
	}
	return f.cleanupErr
}

func TestAnonymizeAccount(t *testing.T) {
	failure := errors.New("fixture failure")
	const grace = 168 * time.Hour
	for _, tc := range []struct {
		name    string
		age     time.Duration
		changed bool
		wantErr error
		calls   []string
	}{
		{"before grace", grace - time.Nanosecond, false, nil, []string{"lock", "commit"}},
		{"at grace", grace, true, nil, []string{"lock", "profile", "account", "commit", "cleanup"}},
		{"past grace", grace + time.Hour, true, nil, []string{"lock", "profile", "account", "commit", "cleanup"}},
		{"active", grace, false, nil, []string{"lock", "commit"}},
		{"anonymized", grace, false, nil, []string{"lock", "commit"}},
		{"profile failure", grace, false, failure, []string{"lock", "profile"}},
		{"account failure", grace, false, failure, []string{"lock", "profile", "account"}},
		{"commit failure", grace, false, failure, []string{"lock", "profile", "account"}},
		{"cleanup failure", grace, true, failure, []string{"lock", "profile", "account", "commit", "cleanup"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now().UTC()
			deleted := now.Add(-tc.age)
			f := &anonymizationFixture{account: domain.Account{ID: uuid.New(), Status: domain.StatusActive, DeletedAt: &deleted, AuthVersion: 2}}
			switch tc.name {
			case "active":
				f.account.DeletedAt = nil
			case "anonymized":
				f.account.AnonymizedAt = &now
			case "profile failure":
				f.profileErr = failure
			case "account failure":
				f.updateErr = failure
			case "commit failure":
				f.commitErr = failure
			case "cleanup failure":
				f.cleanupErr = failure
			}
			u := usecase.New(f).NewAnonymizer(f, f, f, grace)
			changed, err := u.AnonymizeAccount(t.Context(), f.account.ID, now)
			if changed != tc.changed || !errors.Is(err, tc.wantErr) || !slices.Equal(f.calls, tc.calls) {
				t.Fatalf("changed=%t err=%v calls=%v", changed, err, f.calls)
			}
			if !changed {
				return
			}
			f.calls = nil
			version, at := f.account.AuthVersion, *f.account.AnonymizedAt
			changed, err = u.AnonymizeAccount(t.Context(), f.account.ID, now.Add(time.Hour))
			if changed || err != nil || !slices.Equal(f.calls, []string{"lock", "commit"}) ||
				f.account.AuthVersion != version || !f.account.AnonymizedAt.Equal(at) {
				t.Fatal("repeat changed account or ran cleanup")
			}
		})
	}
}
