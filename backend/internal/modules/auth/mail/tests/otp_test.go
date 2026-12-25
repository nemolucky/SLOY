package mail_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	authmail "github.com/nemolucky/SLOY/backend/internal/modules/auth/mail"
	"github.com/nemolucky/SLOY/backend/pkg/mail"
)

type senderFunc func(context.Context, mail.Message) error

func (f senderFunc) Send(ctx context.Context, message mail.Message) error {
	return f(ctx, message)
}

func TestDeleteOTPMessage(t *testing.T) {
	const email = "owner@example.test"
	mailer := authmail.NewOTPMailer(senderFunc(func(_ context.Context, message mail.Message) error {
		if message.To != email || !strings.Contains(message.Subject, "удаления аккаунта") ||
			!strings.Contains(message.Body, "012345") || !strings.Contains(message.Body, "7m0s") ||
			!strings.Contains(message.Body, "Никому не передавайте") {
			t.Fatal("incorrect delete OTP message")
		}
		return nil
	}), 7*time.Minute)
	if err := mailer.SendOTP(t.Context(), email, domain.OTPPurposeDelete, "012345"); err != nil {
		t.Fatal(err)
	}
}
