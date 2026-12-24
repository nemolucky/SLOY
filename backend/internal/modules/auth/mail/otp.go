package mail

import (
	"context"

	"github.com/nemolucky/SLOY/backend/internal/modules/auth/domain"
	mailpkg "github.com/nemolucky/SLOY/backend/pkg/mail"
)

type OTPMailer struct {
	sender interface {
		Send(context.Context, mailpkg.Message) error
	}
}

func NewOTPMailer(sender interface {
	Send(context.Context, mailpkg.Message) error
}) *OTPMailer {
	return &OTPMailer{sender: sender}
}

func (m *OTPMailer) SendOTP(ctx context.Context, email string, purpose domain.OTPPurpose, code string) error {
	subject, body := "SLOY — код подтверждения", "Ваш код подтверждения: "
	switch purpose {
	case domain.OTPPurposeRegister:
		subject, body = "SLOY — код регистрации", "Ваш код подтверждения регистрации: "
	case domain.OTPPurposeLogin:
		subject, body = "SLOY — код входа", "Ваш код входа: "
	}
	return m.sender.Send(ctx, mailpkg.Message{To: email, Subject: subject, Body: body + code})
}
