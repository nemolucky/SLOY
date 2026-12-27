package mail

import (
	"context"
	"fmt"
	"time"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	mailpkg "github.com/nemolucky/SLOY/backend/pkg/mail"
)

type OTPMailer struct {
	ttl    time.Duration
	sender interface {
		Send(context.Context, mailpkg.Message) error
	}
}

func NewOTPMailer(sender interface {
	Send(context.Context, mailpkg.Message) error
}, ttl time.Duration) *OTPMailer {
	return &OTPMailer{sender: sender, ttl: ttl}
}

func (m *OTPMailer) SendOTP(ctx context.Context, email string, purpose domain.OTPPurpose, code string) error {
	subject, body := "SLOY — код подтверждения", "Ваш код подтверждения: "
	switch purpose {
	case domain.OTPPurposeRegister:
		subject, body = "SLOY — код регистрации", "Ваш код подтверждения регистрации: "
	case domain.OTPPurposeLogin:
		subject, body = "SLOY — код входа", "Ваш код входа: "
	case domain.OTPPurposeRestore:
		subject, body = "SLOY — код восстановления аккаунта", "Ваш код подтверждения восстановления аккаунта: "
	case domain.OTPPurposeDelete:
		subject, body = "SLOY — код удаления аккаунта", "Ваш код подтверждения удаления аккаунта: "
	}
	body += code
	if purpose == domain.OTPPurposeDelete || purpose == domain.OTPPurposeRestore {
		body += fmt.Sprintf("\nСрок действия кода: %s. Никому не передавайте этот код.", m.ttl)
	}
	return m.sender.Send(ctx, mailpkg.Message{To: email, Subject: subject, Body: body})
}
