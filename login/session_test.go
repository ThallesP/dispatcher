package login

import (
	"strings"
	"testing"
	"time"
)

func TestSessionCookieIsEncryptedAndTamperProof(t *testing.T) {
	s := Session{AccessToken: "access", RefreshToken: "refresh", ExpiresAt: time.Now().Add(time.Hour).UTC()}

	value, err := Encode("client-secret", s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(value, "access") || strings.Contains(value, "refresh") {
		t.Fatalf("session value leaks the grant: %s", value)
	}
	decoded, err := Decode("client-secret", value)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.AccessToken != s.AccessToken || decoded.RefreshToken != s.RefreshToken || !decoded.ExpiresAt.Equal(s.ExpiresAt) {
		t.Fatalf("decoded = %+v, want %+v", decoded, s)
	}
	if _, err := Decode("another-secret", value); err == nil {
		t.Fatal("a session sealed with another secret was accepted")
	}
	tampered := value[:len(value)-2] + "AA"
	if _, err := Decode("client-secret", tampered); err == nil {
		t.Fatal("a tampered session was accepted")
	}
	if _, err := Decode("client-secret", "not-base64!"); err == nil {
		t.Fatal("a malformed session was accepted")
	}
	if _, err := Encode("", s); err == nil {
		t.Fatal("a session was sealed without a secret")
	}
}

func TestSealedSessionFitsInACookie(t *testing.T) {
	token := strings.Repeat("t", 1024)
	value, err := Encode("client-secret", Session{
		AccessToken: token, RefreshToken: token, ExpiresAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(value)+len(CookieName) > 4096 {
		t.Fatalf("sealed session is %d bytes", len(value))
	}
}
