package totp

import "testing"

func TestEncryptRoundTripAndRecovery(t *testing.T) {
	cfg := Config{Issuer: "xhj app", Skew: 1, EncryptKey: "test-key", RecoveryCount: 2}
	secret, url, err := Generate(cfg, "user@example.com")
	if err != nil || secret == "" || url == "" {
		t.Fatalf("generate: %v secret=%q url=%q", err, secret, url)
	}
	stored, err := Encrypt(cfg, secret)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := Decrypt(cfg, stored)
	if err != nil || plain != secret {
		t.Fatalf("decrypt: %v plain=%q", err, plain)
	}
	codes, packed, err := NewRecoveryCodes(cfg)
	if err != nil || len(codes) != 2 {
		t.Fatalf("codes: %v %#v", err, codes)
	}
	next, matched, err := ConsumeRecovery(cfg, packed, codes[0])
	if err != nil || !matched || next == "" {
		t.Fatalf("consume: matched=%v err=%v", matched, err)
	}
	_, matched, err = ConsumeRecovery(cfg, next, codes[0])
	if err != nil || matched {
		t.Fatalf("reuse should fail: matched=%v err=%v", matched, err)
	}
}
