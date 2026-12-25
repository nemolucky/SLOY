package otp_test

import (
	"encoding/base64"
	"github.com/google/uuid"
	otp "github.com/nemolucky/SLOY/backend/internal/modules/auth/otp"
	"testing"
)

func TestHasher(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	makeHasher := func() *otp.Hasher {
		t.Helper()
		h, err := otp.NewHasher(base64.StdEncoding.EncodeToString(key))
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	h := makeHasher()
	id := uuid.MustParse("00112233-4455-6677-8899-aabbccddeeff")
	const code = "012345"
	const want = "0fa526734e092ead85bd4d816de3c12e0190d831ada5115e4817b8dd240e66a2"
	if h.Hash(id, code) != want || makeHasher().Hash(id, code) != want {
		t.Fatal("HMAC differs from test vector or is nondeterministic")
	}
	key[0] = 255
	if h.Hash(id, "012346") == want ||
		h.Hash(uuid.MustParse("10112233-4455-6677-8899-aabbccddeeff"), code) == want ||
		makeHasher().Hash(id, code) == want {
		t.Fatal("HMAC must bind code, challenge and key")
	}
	if _, err := otp.NewHasher("invalid"); err == nil {
		t.Fatal("invalid secret accepted")
	}
}
