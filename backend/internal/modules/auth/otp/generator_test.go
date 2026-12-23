package otp

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

func TestGenerate(t *testing.T) {
	for _, tc := range []struct {
		length int
		input  []byte
		want   string
	}{
		{6, []byte{250, 255, 0, 1, 2, 3, 4, 5}, "012345"},
		{7, []byte{249, 248, 247, 246, 245, 244, 243}, "9876543"},
		{8, []byte{0, 10, 20, 30, 40, 50, 60, 70}, "00000000"},
	} {
		got, err := generate(bytes.NewReader(tc.input), tc.length)
		if err != nil || got != tc.want {
			t.Fatalf("length %d: generated %q, err=%v", tc.length, got, err)
		}
	}
	for _, length := range []int{0, 5, 9} {
		if _, err := generate(bytes.NewReader(nil), length); err == nil || errors.Is(err, io.EOF) {
			t.Fatalf("length %d should be rejected before reading", length)
		}
	}
	if _, err := generate(bytes.NewReader([]byte{0}), 6); !errors.Is(err, io.EOF) {
		t.Fatalf("expected wrapped entropy source error, got %v", err)
	}
}
