package mail_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	mail "github.com/nemolucky/SLOY/backend/pkg/mail"
	"log/slog"
	"testing"
)

func TestLogProvider(t *testing.T) {
	var output bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&output, nil)).With("component", "existing")
	provider := mail.NewLogProvider(log)
	message := mail.Message{To: "recipient@example.test", Subject: "Test email", Body: "OTP fixture: 012345"}
	if err := provider.Send(context.Background(), message); err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record["component"] != "existing" || record["to"] != message.To || record["subject"] != message.Subject || record["body"] != message.Body {
		t.Fatal("message was not written to the supplied logger")
	}
	output.Reset()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := provider.Send(ctx, message); !errors.Is(err, context.Canceled) || output.Len() != 0 {
		t.Fatal("canceled send must emit no log")
	}
}
