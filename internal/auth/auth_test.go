package auth

import (
	"strings"
	"testing"
)

func TestHashAndCheckPassword(t *testing.T) {
	hash, err := HashPassword("hunter2")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if hash == "hunter2" || hash == "" {
		t.Fatalf("hash must not be the plaintext: %q", hash)
	}
	if !CheckPassword(hash, "hunter2") {
		t.Fatal("correct password must verify")
	}
	if CheckPassword(hash, "wrong") {
		t.Fatal("wrong password must not verify")
	}
}

func TestNewTokenShapeAndHash(t *testing.T) {
	token, tokenHash, err := NewToken()
	if err != nil {
		t.Fatalf("new token: %v", err)
	}
	if len(token) != 64 || strings.ToLower(token) != token {
		t.Fatalf("token must be 64 lowercase hex chars, got %q", token)
	}
	if HashToken(token) != tokenHash {
		t.Fatal("returned hash must match HashToken(token)")
	}

	token2, _, err := NewToken()
	if err != nil {
		t.Fatalf("second token: %v", err)
	}
	if token2 == token {
		t.Fatal("tokens must be unique")
	}
}
