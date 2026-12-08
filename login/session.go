package login

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"golang.org/x/sync/singleflight"

	"dispatcher/actions"
	"dispatcher/models"
	"dispatcher/railway"
	"dispatcher/services"
)

const (
	CookieName   = "railway_token"
	CookieMaxAge = 400 * 24 * time.Hour
)

var refreshes singleflight.Group

type Session struct {
	AccessToken  string    `json:"a"`
	RefreshToken string    `json:"r"`
	ExpiresAt    time.Time `json:"e"`
}

func NewSession(token railway.Token, now time.Time) Session {
	return Session{
		AccessToken:  token.AccessToken,
		RefreshToken: token.RefreshToken,
		ExpiresAt:    token.ExpiresAt(now),
	}
}

func (s Session) NeedsRefresh(now time.Time) bool {
	return !now.Add(time.Minute).Before(s.ExpiresAt)
}

func Resolve(ctx context.Context, creds models.RailwayCredentials, current Session, now time.Time) (Session, bool, error) {
	if !current.NeedsRefresh(now) {
		return current, false, nil
	}
	if current.RefreshToken == "" {
		return Session{}, false, errors.New("session has no refresh token")
	}

	renewed, err, _ := refreshes.Do(current.RefreshToken, func() (any, error) {
		token, err := services.From(ctx).Railway.Refresh(ctx, creds.OAuthClient(), current.RefreshToken)
		if err != nil {
			return nil, err
		}

		refreshed := NewSession(token, now)
		if refreshed.RefreshToken == "" {
			refreshed.RefreshToken = current.RefreshToken
		}
		if err := actions.SaveToken(ctx, &creds, token); err != nil {
			slog.ErrorContext(ctx, "Could not save the refreshed workspace token.", "error", err)
		}

		return refreshed, nil
	})
	if err != nil {
		return Session{}, false, fmt.Errorf("refresh session: %w", err)
	}

	return renewed.(Session), true, nil
}

func Encode(secret string, s Session) (string, error) {
	plaintext, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	aead, err := sessionCipher(secret)
	if err != nil {
		return "", err
	}

	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("generate session nonce: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(aead.Seal(nonce, nonce, plaintext, nil)), nil
}

func Decode(secret, value string) (Session, error) {
	sealed, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return Session{}, errors.New("malformed session")
	}
	aead, err := sessionCipher(secret)
	if err != nil {
		return Session{}, err
	}
	if len(sealed) < aead.NonceSize() {
		return Session{}, errors.New("malformed session")
	}

	plaintext, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], nil)
	if err != nil {
		return Session{}, errors.New("session could not be decrypted")
	}
	var s Session
	if err := json.Unmarshal(plaintext, &s); err != nil {
		return Session{}, errors.New("malformed session")
	}
	if s.AccessToken == "" {
		return Session{}, errors.New("session has no access token")
	}

	return s, nil
}

func sessionCipher(secret string) (cipher.AEAD, error) {
	if secret == "" {
		return nil, errors.New("no OAuth client secret to protect sessions with")
	}
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}

	return cipher.NewGCM(block)
}

func SessionCookie(ctx context.Context, value string, now time.Time) *http.Cookie {
	return Cookie(ctx, CookieName, value, "/", now.Add(CookieMaxAge), now)
}

func ClearSessionCookie(ctx context.Context) *http.Cookie {
	return Cookie(ctx, CookieName, "", "/", time.Time{}, time.Time{})
}

func Cookie(ctx context.Context, name, value, path string, expiresAt, now time.Time) *http.Cookie {
	cookie := &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		HttpOnly: true,
		Secure:   services.From(ctx).SecureCookies,
		SameSite: http.SameSiteLaxMode,
	}
	if value == "" {
		cookie.MaxAge = -1
		cookie.Expires = time.Unix(1, 0)
		return cookie
	}
	cookie.Expires = expiresAt
	cookie.MaxAge = int(expiresAt.Sub(now) / time.Second)

	return cookie
}
