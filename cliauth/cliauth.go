package cliauth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	StatePrefix      = "cli."
	IssueStatePrefix = "issue."
	TTL              = 10 * time.Minute
	maxPending       = 128
)

type State struct {
	LoginCode string `json:"loginCode"`
	Challenge string `json:"challenge"`
	ExpiresAt int64  `json:"expiresAt"`
}

func EncodeState(secret string, state State) (string, error) {
	payload, err := json.Marshal(state)
	if err != nil {
		return "", err
	}

	encodedPayload := base64.RawURLEncoding.EncodeToString(payload)
	signature := base64.RawURLEncoding.EncodeToString(sign(secret, encodedPayload))

	return StatePrefix + encodedPayload + "." + signature, nil
}

func DecodeState(secret, encoded string, now time.Time) (State, error) {
	parts := strings.Split(encoded, ".")
	if len(parts) != 3 || parts[0] != strings.TrimSuffix(StatePrefix, ".") {
		return State{}, errors.New("invalid CLI auth state")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(signature, sign(secret, parts[1])) {
		return State{}, errors.New("invalid CLI auth state signature")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return State{}, errors.New("invalid CLI auth state payload")
	}

	var state State
	if err := json.Unmarshal(payload, &state); err != nil {
		return State{}, errors.New("invalid CLI auth state payload")
	}
	if state.ExpiresAt <= now.Unix() {
		return State{}, errors.New("expired CLI auth state")
	}
	if !ValidSecret(state.LoginCode) || !ValidSecret(state.Challenge) {
		return State{}, errors.New("invalid CLI auth state payload")
	}

	return state, nil
}

func sign(secret, payload string) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))

	return mac.Sum(nil)
}

func ValidSecret(value string) bool {
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func RandomToken() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(value), nil
}

func Challenge(verifier string) string {
	digest := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

type Status uint8

const (
	Invalid Status = iota
	Pending
	Ready
	Failed
)

type Handoff struct {
	Challenge        string
	ConsumeBefore    time.Time
	Complete         bool
	Session          string
	SessionExpiresAt time.Time
	Error            string
	Issued           bool
}

type Store struct {
	mu      sync.Mutex
	entries map[string]Handoff
}

func NewStore() *Store {
	return &Store{entries: map[string]Handoff{}}
}

func (s *Store) Start(challenge string, now time.Time) (string, time.Time, error) {
	if !ValidSecret(challenge) {
		return "", time.Time{}, errors.New("invalid CLI login challenge")
	}
	code, err := RandomToken()
	if err != nil {
		return "", time.Time{}, fmt.Errorf("generate CLI login code: %w", err)
	}

	expiresAt := now.Add(TTL)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(now)
	if len(s.entries) >= maxPending {
		return "", time.Time{}, errors.New("too many pending CLI logins")
	}
	s.entries[code] = Handoff{Challenge: challenge, ConsumeBefore: expiresAt}

	return code, expiresAt, nil
}

func (s *Store) Complete(code, session string, sessionExpiresAt time.Time, message string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(now)
	handoff, ok := s.entries[code]
	if !ok || handoff.Complete {
		return false
	}

	handoff.Complete = true
	switch {
	case message != "":
		handoff.Error = message
	case session == "" || !sessionExpiresAt.After(now):
		handoff.Error = "Dispatcher returned an invalid Railway session"
	default:
		handoff.Session = session
		handoff.SessionExpiresAt = sessionExpiresAt
	}
	s.entries[code] = handoff

	return true
}

func (s *Store) Exchange(code, verifier string, now time.Time) (Handoff, Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(now)
	handoff, ok := s.entries[code]
	if !ok || !hmac.Equal([]byte(handoff.Challenge), []byte(Challenge(verifier))) {
		return Handoff{}, Invalid
	}
	if !handoff.Complete {
		return Handoff{}, Pending
	}

	delete(s.entries, code)
	if handoff.Error != "" {
		return handoff, Failed
	}

	return handoff, Ready
}

func (s *Store) Issue(session string, sessionExpiresAt, now time.Time) (string, time.Time, error) {
	if session == "" || !sessionExpiresAt.After(now) {
		return "", time.Time{}, errors.New("invalid CLI session")
	}
	token, err := RandomToken()
	if err != nil {
		return "", time.Time{}, fmt.Errorf("generate CLI login token: %w", err)
	}

	expiresAt := now.Add(TTL)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(now)
	if len(s.entries) >= maxPending {
		return "", time.Time{}, errors.New("too many pending CLI logins")
	}
	s.entries[token] = Handoff{
		ConsumeBefore:    expiresAt,
		Complete:         true,
		Session:          session,
		SessionExpiresAt: sessionExpiresAt,
		Issued:           true,
	}

	return token, expiresAt, nil
}

func (s *Store) IssuedExpiry(token string, now time.Time) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(now)
	handoff, ok := s.entries[token]
	if !ok || !handoff.Issued {
		return time.Time{}, false
	}

	return handoff.ConsumeBefore, true
}

func (s *Store) Redeem(token string, now time.Time) (Handoff, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune(now)
	handoff, ok := s.entries[token]
	if !ok || !handoff.Issued {
		return Handoff{}, false
	}
	delete(s.entries, token)

	return handoff, true
}

func (s *Store) prune(now time.Time) {
	for code, handoff := range s.entries {
		if !handoff.ConsumeBefore.After(now) {
			delete(s.entries, code)
		}
	}
}
