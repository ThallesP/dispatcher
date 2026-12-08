package cliauth

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func secret(b byte) string {
	return base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32))
}

func TestStateIsSignedAndExpires(t *testing.T) {
	now := time.Date(2026, time.August, 30, 12, 0, 0, 0, time.UTC)
	want := State{LoginCode: secret(6), Challenge: secret(7), ExpiresAt: now.Add(time.Minute).Unix()}
	encoded, err := EncodeState("client-secret", want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeState("client-secret", encoded, now)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("decoded state = %+v, want %+v", got, want)
	}

	parts := strings.Split(encoded, ".")
	parts[1] = "A" + parts[1][1:]
	if _, err := DecodeState("client-secret", strings.Join(parts, "."), now); err == nil {
		t.Fatal("tampered state was accepted")
	}
	if _, err := DecodeState("client-secret", encoded, now.Add(time.Minute)); err == nil {
		t.Fatal("expired state was accepted")
	}
}

func TestExchangeRejectsWrongVerifier(t *testing.T) {
	store := NewStore()
	verifier := secret(3)
	code, _, err := store.Start(Challenge(verifier), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, status := store.Exchange(code, secret(8), time.Now()); status != Invalid {
		t.Fatal("wrong verifier was accepted")
	}
	if _, status := store.Exchange(code, verifier, time.Now()); status != Pending {
		t.Fatal("correct verifier could not continue polling after a rejected attempt")
	}
}

func TestRedeemOnlyAcceptsDashboardMintedTokens(t *testing.T) {
	store := NewStore()
	now := time.Now()

	verifier := secret(7)
	code, _, err := store.Start(Challenge(verifier), now)
	if err != nil {
		t.Fatal(err)
	}
	store.Complete(code, "session", now.Add(time.Hour), "", now)
	if _, ok := store.Redeem(code, now); ok {
		t.Fatal("redeem released a polling-flow login without its verifier")
	}

	token, _, err := store.Issue("session", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, status := store.Exchange(token, verifier, now); status != Invalid {
		t.Fatalf("exchange status = %d for a minted token", status)
	}
	if _, ok := store.Redeem(token, now.Add(TTL+time.Second)); ok {
		t.Fatal("redeem accepted an expired token")
	}
}
