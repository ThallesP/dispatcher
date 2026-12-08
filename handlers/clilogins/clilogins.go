package clilogins

import (
	"net/http"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"dispatcher/actions"
	"dispatcher/cliauth"
	"dispatcher/handlers/oauth"
	"dispatcher/login"
	"dispatcher/services"
)

func Start(r *web.Request) *web.Response {
	input, err := r.JSON[struct {
		Challenge string `json:"challenge"`
	}]()
	if err != nil || !cliauth.ValidSecret(input.Challenge) {
		return web.Abortf(http.StatusBadRequest, "invalid request body")
	}
	creds, err := actions.LoadOrCreateCredentials(r)
	if err != nil {
		return web.Abortf(http.StatusBadGateway, "%v", err)
	}

	loginCode, expiresAt, err := services.From(r).CLIHandoffs.Start(input.Challenge, date.Now(r))
	if err != nil {
		return web.Abortf(http.StatusInternalServerError, "%v", err)
	}
	state, err := cliauth.EncodeState(creds.ClientSecret, cliauth.State{
		LoginCode: loginCode,
		Challenge: input.Challenge,
		ExpiresAt: expiresAt.Unix(),
	})
	if err != nil {
		return web.Abortf(http.StatusInternalServerError, "%v", err)
	}

	return web.JSON(map[string]any{
		"authorizationUrl": services.From(r).Railway.AuthorizationURL(creds.ClientID, state),
		"code":             loginCode,
		"expiresAt":        expiresAt,
	})
}

func Exchange(r *web.Request) *web.Response {
	input, err := r.JSON[struct {
		Code     string `json:"code"`
		Verifier string `json:"verifier"`
	}]()
	if err != nil || !cliauth.ValidSecret(input.Code) || !cliauth.ValidSecret(input.Verifier) {
		return web.Abortf(http.StatusBadRequest, "invalid request body")
	}

	handoff, status := services.From(r).CLIHandoffs.Exchange(input.Code, input.Verifier, date.Now(r))
	switch status {
	case cliauth.Pending:
		return web.JSON(map[string]string{"status": "pending"}).WithStatus(http.StatusAccepted)
	case cliauth.Ready:
		return sessionResponse(handoff)
	case cliauth.Failed:
		return web.Abortf(http.StatusUnauthorized, "%s", handoff.Error)
	default:
		return web.Abortf(http.StatusUnauthorized, "invalid or expired CLI login")
	}
}

func Pickup(r *web.Request) *web.Response {
	cookie, err := r.Cookie(oauth.CLILoginTokenCookie)
	cleared := login.Cookie(r, oauth.CLILoginTokenCookie, "", oauth.CLILoginPickupPath, time.Time{}, time.Time{})
	if err != nil || !cliauth.ValidSecret(cookie.Value) {
		return web.Abortf(http.StatusNotFound, "no CLI login to pick up").WithCookie(cleared)
	}
	expiresAt, ok := services.From(r).CLIHandoffs.IssuedExpiry(cookie.Value, date.Now(r))
	if !ok {
		return web.Abortf(http.StatusNotFound, "no CLI login to pick up").WithCookie(cleared)
	}

	return web.JSON(map[string]any{"token": cookie.Value, "expiresAt": expiresAt}).WithCookie(cleared)
}

func Redeem(r *web.Request) *web.Response {
	input, err := r.JSON[struct {
		Token string `json:"token"`
	}]()
	if err != nil || !cliauth.ValidSecret(input.Token) {
		return web.Abortf(http.StatusBadRequest, "invalid request body")
	}

	handoff, ok := services.From(r).CLIHandoffs.Redeem(input.Token, date.Now(r))
	if !ok {
		return web.Abortf(http.StatusUnauthorized, "invalid or expired login token; generate a new command from the dashboard")
	}

	return sessionResponse(handoff)
}

func sessionResponse(handoff cliauth.Handoff) *web.Response {
	return web.JSON(map[string]any{
		"session":   handoff.Session,
		"expiresAt": handoff.SessionExpiresAt,
	})
}
