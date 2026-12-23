package otp

import (
	"crypto/rand"
	"fmt"
	"io"
)

func Generate(length int) (string, error) {
	return generate(rand.Reader, length)
}

func generate(source io.Reader, length int) (string, error) {
	if length < 6 || length > 8 {
		return "", fmt.Errorf("otp: length must be between 6 and 8")
	}
	code := make([]byte, length)
	var sample [1]byte
	for i := 0; i < len(code); {
		if _, err := io.ReadFull(source, sample[:]); err != nil {
			return "", fmt.Errorf("otp: read random byte: %w", err)
		}
		if sample[0] >= 250 {
			continue
		}
		code[i] = '0' + sample[0]%10
		i++
	}
	return string(code), nil
}
