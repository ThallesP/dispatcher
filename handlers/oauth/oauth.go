package oauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"dispatcher/actions"
	"dispatcher/cliauth"
	"dispatcher/login"
	"dispatcher/models"
	"dispatcher/railway"
	"dispatcher/services"
)

const (
	stateCookie         = "railway_oauth_state"
	callbackPath        = "/api/auth/callback"
	CLILoginTokenCookie = "cli_login_token"
	CLILoginPickupPath  = "/api/auth/cli/pickup"
)

func Redirect(r *web.Request) *web.Response {
	return startBrowserLogin(r, "")
}

func IssueCLI(r *web.Request) *web.Response {
	return startBrowserLogin(r, cliauth.IssueStatePrefix)
}

func startBrowserLogin(r *web.Request, statePrefix string) *web.Response {
	creds, err := actions.LoadOrCreateCredentials(r)
	if err != nil {
		return web.Abortf(http.StatusBadGateway, "%v", err)
	}
	token, err := cliauth.RandomToken()
	if err != nil {
		return web.Abortf(http.StatusInternalServerError, "could not start Railway login")
	}

	state := statePrefix + token
	now := date.Now(r)
	authorizationURL := services.From(r).Railway.AuthorizationURL(creds.ClientID, state)

	return web.Redirect(authorizationURL).WithCookie(login.Cookie(r, stateCookie, state, callbackPath, now.Add(cliauth.TTL), now))
}

type authFailure struct {
	Status     int
	Err        error
	CLIMessage string
}

func Callback(r *web.Request) *web.Response {
	query := r.URL.Query()
	code := query.Get("code")
	if code == "" && query.Get("error") == "" {
		return web.Abortf(http.StatusBadRequest, "missing code parameter")
	}
	creds, err := actions.Credentials(r)
	if err != nil {
		return web.Abortf(http.StatusConflict, "no client credentials, start at /api/auth/redirect")
	}

	now := date.Now(r)
	stateValue := query.Get("state")
	var cliState *cliauth.State
	if strings.HasPrefix(stateValue, cliauth.StatePrefix) {
		state, err := cliauth.DecodeState(creds.ClientSecret, stateValue, now)
		if err != nil {
			return web.Abortf(http.StatusBadRequest, "invalid or expired CLI auth state")
		}
		cliState = &state
	}
	if cliState == nil && !hasBrowserState(r, stateValue) {
		return web.Abortf(http.StatusBadRequest, "invalid or expired OAuth state").WithCookie(clearStateCookie(r))
	}
	res := callback(r, creds, cliState, code, now)
	if cliState == nil {
		return res.WithCookie(clearStateCookie(r))
	}

	return res
}

func callback(r *web.Request, creds models.RailwayCredentials, cliState *cliauth.State, code string, now time.Time) *web.Response {
	query := r.URL.Query()
	if oauthErr := query.Get("error"); oauthErr != "" {
		message := query.Get("error_description")
		if message == "" {
			message = "Railway login was cancelled"
		}
		return failure(r, cliState, authFailure{Status: http.StatusBadRequest, Err: errors.New(oauthErr), CLIMessage: message})
	}

	token, failed := complete(r, creds, code)
	if failed != nil {
		if actions.ForgetRejectedClient(r, creds, failed.Err) && cliState == nil {
			return web.Redirect("/api/auth/redirect")
		}
		return failure(r, cliState, *failed)
	}
	value, err := login.Encode(creds.ClientSecret, login.NewSession(token, now))
	if err != nil {
		return failure(r, cliState, authFailure{Status: http.StatusInternalServerError, Err: err, CLIMessage: "Dispatcher could not issue a session"})
	}

	sessionExpiresAt := now.Add(login.CookieMaxAge)
	handoffs := services.From(r).CLIHandoffs
	if cliState != nil {
		if !handoffs.Complete(cliState.LoginCode, value, sessionExpiresAt, "", now) {
			return page("CLI login expired", "Return to the terminal and start login again.")
		}
		return page("CLI login complete", "You can close this window and return to the terminal.")
	}
	if strings.HasPrefix(r.URL.Query().Get("state"), cliauth.IssueStatePrefix) {
		loginToken, expiresAt, err := handoffs.Issue(value, sessionExpiresAt, now)
		if err != nil {
			return web.Abortf(http.StatusInternalServerError, "%v", err)
		}
		return web.Redirect("/?cli=ready").WithCookie(login.Cookie(r, CLILoginTokenCookie, loginToken, CLILoginPickupPath, expiresAt, now))
	}

	return web.Redirect("/").WithCookie(login.SessionCookie(r, value, now))
}

func complete(ctx context.Context, creds models.RailwayCredentials, code string) (railway.Token, *authFailure) {
	railwayClient := services.From(ctx).Railway
	token, err := railwayClient.ExchangeCode(ctx, creds.OAuthClient(), code)
	if err != nil {
		return railway.Token{}, &authFailure{Status: http.StatusBadGateway, Err: err, CLIMessage: "Railway login failed"}
	}
	if _, err := railwayClient.User(ctx, token.AccessToken); err != nil {
		return railway.Token{}, &authFailure{Status: http.StatusForbidden, Err: err, CLIMessage: "the Railway user cannot access this workspace"}
	}
	if err := actions.SaveToken(ctx, &creds, token); err != nil {
		return railway.Token{}, &authFailure{Status: http.StatusInternalServerError, Err: err, CLIMessage: "Dispatcher could not save the Railway session"}
	}

	return token, nil
}

func failure(r *web.Request, cliState *cliauth.State, failed authFailure) *web.Response {
	if cliState == nil {
		return web.Abortf(failed.Status, "%v", failed.Err)
	}

	services.From(r).CLIHandoffs.Complete(cliState.LoginCode, "", time.Time{}, failed.CLIMessage, date.Now(r))

	return page("CLI login failed", failed.CLIMessage+". Return to the terminal and try again.")
}

func hasBrowserState(r *web.Request, state string) bool {
	cookie, err := r.Cookie(stateCookie)
	if err != nil || cookie.Value == "" || state == "" {
		return false
	}

	want := sha256.Sum256([]byte(cookie.Value))
	got := sha256.Sum256([]byte(state))

	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

func clearStateCookie(ctx context.Context) *http.Cookie {
	return login.Cookie(ctx, stateCookie, "", callbackPath, time.Time{}, time.Time{})
}

func page(title, message string) *web.Response {
	escaped := html.EscapeString(title)
	return web.HTML(fmt.Sprintf("<!doctype html><title>%s</title><h1>%s</h1><p>%s</p>", escaped, escaped, html.EscapeString(message)))
}
