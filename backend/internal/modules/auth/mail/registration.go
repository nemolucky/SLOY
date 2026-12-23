package mail

import (
	"context"

	mailpkg "github.com/nemolucky/SLOY/backend/pkg/mail"
)

type RegistrationMailer struct {
	sender interface {
		Send(context.Context, mailpkg.Message) error
	}
}

func NewRegistrationMailer(sender interface {
	Send(context.Context, mailpkg.Message) error
}) *RegistrationMailer {
	return &RegistrationMailer{sender: sender}
}

func (m *RegistrationMailer) SendRegistrationOTP(ctx context.Context, email, code string) error {
	return m.sender.Send(ctx, mailpkg.Message{
		To: email, Subject: "SLOY — код регистрации",
		Body: "Ваш код подтверждения регистрации: " + code,
	})
}
