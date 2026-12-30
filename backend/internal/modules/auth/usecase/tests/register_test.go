package usecase_test

import (
	"context"
	"errors"
	"github.com/nemolucky/SLOY/backend/internal/testutil"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	accounts "github.com/nemolucky/SLOY/backend/internal/modules/accounts/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	"github.com/nemolucky/SLOY/backend/internal/modules/auth/usecase"
)

type registerDouble struct {
	usecase.OTPRepository
	calls                                                []string
	email                                                string
	occupied                                             bool
	account                                              *accounts.Account
	reserveErr, lookupErr, createErr, sendErr, deleteErr error
	wait                                                 time.Duration
	challenge                                            domain.OTPChallenge
	deleted                                              uuid.UUID
	sentCode                                             string
	cancel                                               context.CancelFunc
}

func (d *registerDouble) Reserve(_ context.Context, email string, _ netip.Addr, _ usecase.OTPRateLimits) (time.Duration, error) {
	d.calls = append(d.calls, "reserve")
	d.email = email
	return d.wait, d.reserveErr
}

func (d *registerDouble) EmailExists(_ context.Context, email string) (bool, error) {
	d.calls = append(d.calls, "lookup")
	if email != d.email {
		return false, errors.New("lookup used different email")
	}
	return d.occupied, d.lookupErr
}

func (d *registerDouble) Create(_ context.Context, c domain.OTPChallenge, ttl time.Duration) error {
	d.calls = append(d.calls, "create")
	d.challenge = c
	if c.ExpiresAt.Sub(c.CreatedAt) != ttl {
		return errors.New("wrong OTP TTL")
	}
	return d.createErr
}

func (d *registerDouble) SendOTP(_ context.Context, email string, purpose domain.OTPPurpose, code string) error {
	d.calls = append(d.calls, "send")
	if email != d.challenge.Email || purpose != d.challenge.Purpose {
		return errors.New("wrong recipient")
	}
	d.sentCode = code
	if d.cancel != nil {
		d.cancel()
	}
	return d.sendErr
}

func (d *registerDouble) Delete(ctx context.Context, id uuid.UUID) error {
	d.calls = append(d.calls, "delete")
	d.deleted = id
	if err := ctx.Err(); err != nil {
		return err
	}
	return d.deleteErr
}

func TestRegister(t *testing.T) {
	unavailable := errors.New("dependency unavailable")
	generatorErr := errors.New("entropy unavailable")
	sendErr := errors.New("send failed")
	deleteErr := errors.New("delete failed")
	cases := []struct {
		name, email       string
		double            registerDouble
		generateErr, want error
		calls             []string
	}{
		{name: "normalized free email", email: "  OWNER@EXAMPLE.TEST ", calls: []string{"reserve", "lookup", "generate", "hash", "create", "send"}},
		{name: "invalid email", email: "Owner <owner@example.test>", want: usecase.ErrInvalidEmail},
		{name: "cooldown", double: registerDouble{reserveErr: domain.ErrRateLimitExceeded, wait: time.Minute}, want: domain.ErrRateLimitExceeded, calls: []string{"reserve"}},
		{name: "hourly rate limit", double: registerDouble{reserveErr: domain.ErrRateLimitExceeded, wait: time.Hour}, want: domain.ErrRateLimitExceeded, calls: []string{"reserve"}},
		{name: "Redis reservation failure", double: registerDouble{reserveErr: unavailable}, want: unavailable, calls: []string{"reserve"}},
		{name: "Accounts failure", double: registerDouble{lookupErr: unavailable}, want: unavailable, calls: []string{"reserve", "lookup"}},
		{name: "OTP generation failure", generateErr: generatorErr, want: generatorErr, calls: []string{"reserve", "lookup", "generate"}},
		{name: "Redis creation failure", double: registerDouble{createErr: unavailable}, want: unavailable, calls: []string{"reserve", "lookup", "generate", "hash", "create"}},
		{name: "mail failure", double: registerDouble{sendErr: sendErr}, want: sendErr, calls: []string{"reserve", "lookup", "generate", "hash", "create", "send", "delete"}},
		{name: "mail and cleanup failures", double: registerDouble{sendErr: sendErr, deleteErr: deleteErr}, want: sendErr, calls: []string{"reserve", "lookup", "generate", "hash", "create", "send", "delete"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := tc.double
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if d.sendErr != nil {
				d.cancel = cancel
			}
			r := newTestUseCase(t, &d, tc.generateErr)
			email := tc.email
			if email == "" {
				email = "owner@example.test"
			}
			output, err := r.Register(ctx, usecase.RegisterInput{Email: email, IP: netip.MustParseAddr("192.0.2.1")})
			if !errors.Is(err, tc.want) || !reflect.DeepEqual(d.calls, tc.calls) {
				t.Fatalf("error %v, calls %v; want %v, %v", err, d.calls, tc.want, tc.calls)
			}
			if tc.want == nil {
				if output == nil || d.email != "owner@example.test" || output.ChallengeID == uuid.Nil ||
					output.ExpiresIn != 300 || output.ResendAfter != 60 || d.challenge.ID != output.ChallengeID ||
					d.challenge.Purpose != domain.OTPPurposeRegister || d.challenge.CodeHash != "fixture-hash" ||
					d.sentCode != "012345" {
					t.Fatal("incorrect register result")
				}
			} else if output != nil {
				t.Fatal("failed request returned a challenge")
			}
			if d.sendErr != nil && d.deleted != d.challenge.ID {
				t.Fatal("created challenge was not cleaned up")
			}
			if d.deleteErr != nil && !errors.Is(err, d.deleteErr) {
				t.Fatal("cleanup error was lost")
			}
			if tc.want == domain.ErrRateLimitExceeded {
				var limit *usecase.RateLimitError
				if !errors.As(err, &limit) || limit.RetryAfter != d.wait {
					t.Fatal("retry delay was lost")
				}
			}
		})
	}
}

func TestRegisterOccupiedEmail(t *testing.T) {
	input := usecase.RegisterInput{Email: "owner@example.test", IP: netip.MustParseAddr("192.0.2.1")}
	free, err := newTestUseCase(t, &registerDouble{}, nil).Register(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	d := &registerDouble{occupied: true}
	r := newTestUseCase(t, d, nil)
	previous := free.ChallengeID
	for range 2 {
		got, err := r.Register(context.Background(), input)
		if err != nil {
			t.Fatal(err)
		}
		if got == nil || free == nil || got.ExpiresIn != free.ExpiresIn || got.ResendAfter != free.ResendAfter ||
			got.ChallengeID == uuid.Nil || got.ChallengeID == previous ||
			!reflect.DeepEqual(d.calls, []string{"reserve", "lookup"}) {
			t.Fatal("occupied email did not receive a neutral, unusable challenge")
		}
		previous = got.ChallengeID
		d.calls = nil
	}
}

func newTestUseCase(t *testing.T, d *registerDouble, generatorErr error) *usecase.UseCase {
	t.Helper()
	deps, cfg := testutil.AuthFixture(t)
	deps.AccountLookup, deps.Limiter, deps.Challenges, deps.Mailer = d, d, d, d
	deps.GenerateOTP = func(length int) (string, error) {
		d.calls = append(d.calls, "generate")
		if length != 6 {
			t.Errorf("wrong configured length: %d", length)
		}
		return "012345", generatorErr
	}
	deps.HashOTP = func(id uuid.UUID, code string) domain.Secret {
		d.calls = append(d.calls, "hash")
		if id == uuid.Nil || code != "012345" {
			t.Error("incorrect hash input")
		}
		return "fixture-hash"
	}
	return mustAuth(t, deps, cfg)
}
