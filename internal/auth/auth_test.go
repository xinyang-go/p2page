package auth

import (
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestPasswordHashAndVerify(t *testing.T) {
	h, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$") {
		t.Fatalf("unexpected hash format: %s", h)
	}
	if !VerifyPassword("correct horse battery staple", h) {
		t.Fatal("correct password should verify")
	}
	if VerifyPassword("wrong password", h) {
		t.Fatal("wrong password should fail")
	}
	for _, malformed := range []string{"", "plain", "$argon2id$v=19$m=0,t=1,p=1$AA$AA", "$argon2i$v=19$m=65536,t=2,p=2$AA$AA"} {
		if VerifyPassword("x", malformed) {
			t.Fatalf("malformed hash verified: %q", malformed)
		}
	}
	// A fresh hash must use a different salt.
	h2, _ := HashPassword("correct horse battery staple")
	if h == h2 {
		t.Fatal("hashes should be salted")
	}
}

func TestTokensAndInvites(t *testing.T) {
	tok, err := NewClientToken()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(tok, "p2p_") || len(tok) < 40 {
		t.Fatalf("unexpected token: %q", tok)
	}
	if HashToken(tok) != HashToken(tok) || len(HashToken(tok)) != 64 {
		t.Fatal("hash token should be stable sha256 hex")
	}
	if strings.Contains(TokenHint(tok), tok) || !strings.Contains(TokenHint(tok), "…") {
		t.Fatalf("unexpected hint: %s", TokenHint(tok))
	}
	code, err := NewInviteCode()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(code, "P2P-") || len(code) != 23 {
		t.Fatalf("unexpected invite code: %q", code)
	}
	if NormalizeInviteCode("  "+strings.ToLower(code)+" ") != code {
		t.Fatal("invite code normalization failed")
	}
}

func TestValidation(t *testing.T) {
	if u, err := NormalizeUsername(" Alice123 "); err != nil || u != "alice123" {
		t.Fatalf("username normalize: %q %v", u, err)
	}
	for _, bad := range []string{"", "a-b", "a_b", "中文", "a b", strings.Repeat("a", 33)} {
		if _, err := NormalizeUsername(bad); err == nil {
			t.Fatalf("username %q should fail", bad)
		}
	}
	if a, err := NormalizeAppname("MyApp9"); err != nil || a != "myapp9" {
		t.Fatalf("appname normalize: %q %v", a, err)
	}
	if _, err := NormalizeAppname("bad-name"); err == nil {
		t.Fatal("appname with hyphen should fail")
	}
	if ValidatePassword("short") == nil || ValidatePassword("12345678") != nil || ValidatePassword(strings.Repeat("x", 129)) == nil {
		t.Fatal("password validation mismatch")
	}
}

func TestLegacyBcryptVerification(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("legacy-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword("legacy-password", string(hash)) {
		t.Fatal("legacy bcrypt hash should verify")
	}
	if VerifyPassword("wrong", string(hash)) {
		t.Fatal("wrong password should not verify legacy hash")
	}
	if !NeedsPasswordRehash(string(hash)) {
		t.Fatal("bcrypt hash should be marked for rehash")
	}
	modern, _ := HashPassword("modern-password")
	if NeedsPasswordRehash(modern) {
		t.Fatal("argon2 hash should not need rehash")
	}
}
