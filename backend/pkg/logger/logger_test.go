package logger

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestJSONLevelFiltering(t *testing.T) {
	var output bytes.Buffer
	log, err := New(Config{Level: "warn", Output: &output})
	if err != nil {
		t.Fatal(err)
	}
	log.Info("filtered")
	if output.Len() != 0 {
		t.Fatal("info was not filtered")
	}
	log.Warn("available", "service", "backend")
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record["level"] != "WARN" || record["msg"] != "available" || record["service"] != "backend" {
		t.Fatalf("unexpected record: %v", record)
	}
}

func TestInvalidConfig(t *testing.T) {
	for _, tc := range []struct {
		cfg  Config
		want error
	}{
		{Config{Level: "invalid"}, ErrInvalidLevel},
		{Config{Format: "invalid"}, ErrInvalidFormat},
	} {
		log, err := New(tc.cfg)
		if log != nil || !errors.Is(err, tc.want) {
			t.Fatalf("expected %v, got %v", tc.want, err)
		}
	}
}

func TestTextSource(t *testing.T) {
	var output bytes.Buffer
	log, err := New(Config{Format: "text", AddSource: true, Output: &output})
	if err != nil {
		t.Fatal(err)
	}
	log.Info("ready")
	if !bytes.Contains(output.Bytes(), []byte("source=")) || !bytes.Contains(output.Bytes(), []byte("msg=ready")) {
		t.Fatalf("unexpected text output: %s", output.String())
	}
}
