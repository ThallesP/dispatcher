package feature_test

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"dispatcher/cliauth"
	"dispatcher/login"
	"dispatcher/models"
	"dispatcher/services"
	"dispatcher/tests"
)

func secret(b byte) string {
	return base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32))
}

func railwayGrant(access, refresh string) httpclienttest.Response {
	return httpclienttest.JSON(map[string]any{"access_token": access, "refresh_token": refresh, "expires_in": 3600})
}

func callback(client *laraveltest.Client, state string) *laraveltest.Client {
	return client.WithoutRedirects().WithCookie("railway_oauth_state", state)
}

func callbackURL(state string) string {
	return "/api/auth/callback?" + url.Values{"code": {"railway-code"}, "state": {state}}.Encode()
}

func TestCLIAuthStartReturnsRailwayURLWithSignedState(t *testing.T) {
	client := tests.New(t)
	tests.Credentials(t, client)
	verifier := secret(9)

	res := client.PostJSON("/api/auth/cli/start", map[string]string{"challenge": cliauth.Challenge(verifier)}).
		AssertOK().
		AssertHeader("Cache-Control", "no-store")

	response := res.JSON[struct {
		AuthorizationURL string    `json:"authorizationUrl"`
		Code             string    `json:"code"`
		ExpiresAt        time.Time `json:"expiresAt"`
	}]()
	if !cliauth.ValidSecret(response.Code) || !response.ExpiresAt.After(client.Now()) {
		t.Fatalf("invalid start response: %+v", response)
	}
	authorizationURL, err := url.Parse(response.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	if authorizationURL.Host != "backboard.railway.com" || authorizationURL.Path != "/oauth/auth" {
		t.Fatalf("authorization URL = %s", authorizationURL)
	}
	state, err := cliauth.DecodeState(tests.ClientSecret, authorizationURL.Query().Get("state"), client.Now())
	if err != nil {
		t.Fatal(err)
	}
	if state.LoginCode != response.Code || state.Challenge != cliauth.Challenge(verifier) {
		t.Fatalf("state = %+v", state)
	}
}

func TestBrowserAuthRedirectUsesStateCookie(t *testing.T) {
	client := tests.New(t)
	tests.Credentials(t, client)

	res := client.WithoutRedirects().Get("/api/auth/redirect").AssertFound()

	authorizationURL, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	state := authorizationURL.Query().Get("state")
	if !cliauth.ValidSecret(state) {
		t.Fatalf("invalid OAuth state %q", state)
	}
	cookie := res.Cookie("railway_oauth_state")
	if cookie == nil || cookie.Value != state || cookie.Path != "/api/auth/callback" ||
		!cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("state cookie = %+v", cookie)
	}
}

func TestBrowserAuthCallbackRejectsInvalidStateBeforeExchange(t *testing.T) {
	client := tests.New(t)
	railway := httpclienttest.New(client)
	tests.Credentials(t, client)

	callback(client, "expected").Get(callbackURL("wrong")).
		AssertBadRequest().
		AssertJSONPath("error", "invalid or expired OAuth state")

	railway.AssertNothingSent()
}

func TestBrowserAuthCallbackUsesSharedRailwayCompletion(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).
		Respond(tests.TokenURL, railwayGrant("railway-session", "refresh")).
		Respond(tests.GraphQLURL, tests.RailwayUser).
		PreventStrayRequests()
	tests.Credentials(t, client)
	state := secret(5)

	res := callback(client, state).Get(callbackURL(state)).AssertRedirect("/")

	cookie := res.Cookie(login.CookieName)
	if cookie == nil || !cookie.HttpOnly || !cookie.Secure {
		t.Fatalf("session cookie = %+v", cookie)
	}
	if strings.Contains(cookie.Value, "railway-session") || strings.Contains(cookie.Value, "refresh") {
		t.Fatal("session cookie exposed the Railway grant in the clear")
	}
	if cookie.MaxAge < int(24*time.Hour/time.Second) {
		t.Fatalf("session cookie MaxAge = %d", cookie.MaxAge)
	}
	decoded, err := login.Decode(tests.ClientSecret, cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.AccessToken != "railway-session" || decoded.RefreshToken != "refresh" {
		t.Fatalf("session = %+v", decoded)
	}
}

func TestBrowserLoginRegistersAgainOnceRailwayRejectsTheClient(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).
		Respond(tests.TokenURL, httpclienttest.JSON(map[string]any{
			"error": "invalid_client", "error_description": "client authentication failed",
		}).WithStatus(http.StatusUnauthorized)).
		Respond("https://backboard.railway.com/oauth/register", httpclienttest.JSON(map[string]any{
			"client_id": "fresh-id", "client_secret": "fresh-secret",
		}).WithStatus(http.StatusCreated)).
		PreventStrayRequests()
	tests.Credentials(t, client)
	state := secret(8)

	callback(client, state).Get(callbackURL(state)).AssertRedirect("/api/auth/redirect")

	res := client.WithoutRedirects().Get("/api/auth/redirect").AssertFound()
	authorizationURL, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if clientID := authorizationURL.Query().Get("client_id"); clientID != "fresh-id" {
		t.Fatalf("login restarted with client %q", clientID)
	}
	stored, err := model.Query[models.RailwayCredentials]().Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 1 || stored[0].ClientID != "fresh-id" || stored[0].ClientSecret != "fresh-secret" {
		t.Fatalf("stored clients = %+v", stored)
	}
}

func TestCLIAuthExchangePollsThenConsumesCompletedLogin(t *testing.T) {
	client := tests.New(t)
	handoffs := services.From(client.Context()).CLIHandoffs
	verifier := secret(3)
	code, _, err := handoffs.Start(cliauth.Challenge(verifier), client.Now())
	if err != nil {
		t.Fatal(err)
	}
	payload := map[string]string{"code": code, "verifier": verifier}

	client.PostJSON("/api/auth/cli/exchange", payload).AssertAccepted().AssertJSONPath("status", "pending")
	if !handoffs.Complete(code, "railway-session", client.Now().Add(time.Hour), "", client.Now()) {
		t.Fatal("could not complete pending login")
	}
	client.PostJSON("/api/auth/cli/exchange", payload).AssertOK().AssertJSONPath("session", "railway-session")
	client.PostJSON("/api/auth/cli/exchange", payload).AssertUnauthorized()
}

func TestAuthCallbackCompletesPendingCLIFlowWithoutExposingSession(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).
		Respond(tests.TokenURL, railwayGrant("railway-session", "refresh")).
		Respond(tests.GraphQLURL, tests.RailwayUser).
		PreventStrayRequests()
	tests.Credentials(t, client)
	handoffs := services.From(client.Context()).CLIHandoffs
	verifier := secret(4)
	loginCode, expiresAt, err := handoffs.Start(cliauth.Challenge(verifier), client.Now())
	if err != nil {
		t.Fatal(err)
	}
	state, err := cliauth.EncodeState(tests.ClientSecret, cliauth.State{
		LoginCode: loginCode, Challenge: cliauth.Challenge(verifier), ExpiresAt: expiresAt.Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}

	res := client.WithoutRedirects().Get(callbackURL(state)).AssertOK().AssertSee("CLI login complete")

	if strings.Contains(res.Body, "railway-session") || strings.Contains(res.Header.Get("Location"), "railway-session") {
		t.Fatal("Railway session was exposed to the browser")
	}
	handoff, status := handoffs.Exchange(loginCode, verifier, client.Now())
	if status != cliauth.Ready || handoff.Session == "" {
		t.Fatalf("handoff = %+v, status = %d", handoff, status)
	}
	decoded, err := login.Decode(tests.ClientSecret, handoff.Session)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.AccessToken != "railway-session" || decoded.RefreshToken != "refresh" {
		t.Fatalf("session = %+v", decoded)
	}
}

func TestCLIIssueRedirectMarksTheBrowserState(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).Respond(tests.GraphQLURL, tests.RailwayUser).PreventStrayRequests()
	signedIn := tests.SignIn(t, client)

	res := signedIn.WithoutRedirects().Get("/api/auth/cli/issue").AssertFound()

	authorizationURL, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	state := authorizationURL.Query().Get("state")
	if !strings.HasPrefix(state, cliauth.IssueStatePrefix) || !cliauth.ValidSecret(strings.TrimPrefix(state, cliauth.IssueStatePrefix)) {
		t.Fatalf("state = %q, want an issue-prefixed secret", state)
	}
	if authorizationURL.Query().Get("prompt") != "consent" {
		t.Fatal("a CLI grant needs prompt=consent to come with a refresh token")
	}
	if cookie := res.Cookie("railway_oauth_state"); cookie == nil || cookie.Value != state {
		t.Fatalf("state cookie = %+v, want it bound to %q", cookie, state)
	}
}

func TestCLIIssueCallbackParksAFreshGrantBehindASingleUseToken(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).
		Respond(tests.TokenURL, railwayGrant("cli-grant", "cli-refresh")).
		Respond(tests.GraphQLURL, tests.RailwayUser).
		PreventStrayRequests()
	signedIn := tests.SignIn(t, client)
	state := cliauth.IssueStatePrefix + secret(6)

	res := callback(signedIn, state).Get(callbackURL(state)).AssertRedirect("/?cli=ready")

	if res.Cookie(login.CookieName) != nil {
		t.Fatal("minting a CLI login replaced the browser's session")
	}
	tokenCookie := res.Cookie("cli_login_token")
	if tokenCookie == nil || !cliauth.ValidSecret(tokenCookie.Value) || tokenCookie.Path != "/api/auth/cli/pickup" ||
		!tokenCookie.HttpOnly || !tokenCookie.Secure || tokenCookie.MaxAge <= 0 {
		t.Fatalf("token cookie = %+v", tokenCookie)
	}

	pickup := signedIn.WithCookie("cli_login_token", tokenCookie.Value).Post("/api/auth/cli/pickup", nil).AssertOK()
	picked := pickup.JSON[struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expiresAt"`
	}]()
	if picked.Token != tokenCookie.Value || !picked.ExpiresAt.After(client.Now()) {
		t.Fatalf("picked = %+v", picked)
	}
	if cleared := pickup.Cookie("cli_login_token"); cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("pickup did not clear the token cookie: %+v", cleared)
	}

	redeemed := client.PostJSON("/api/auth/cli/redeem", map[string]string{"token": picked.Token}).AssertOK().JSON[struct {
		Session string `json:"session"`
	}]()
	decoded, err := login.Decode(tests.ClientSecret, redeemed.Session)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.AccessToken != "cli-grant" || decoded.RefreshToken != "cli-refresh" {
		t.Fatalf("session = %+v", decoded)
	}
	client.PostJSON("/api/auth/cli/redeem", map[string]string{"token": picked.Token}).AssertUnauthorized()
}
