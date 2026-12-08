package feature_test

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/model"

	"dispatcher/login"
	"dispatcher/models"
	"dispatcher/tests"
)

var freshToken = httpclienttest.JSON(map[string]any{
	"access_token": "fresh-access", "refresh_token": "rotated-refresh", "expires_in": 3600,
})

func TestSessionSurvivesTheAccessTokenItWasIssuedWith(t *testing.T) {
	client := tests.New(t)
	railway := httpclienttest.New(client).Respond(tests.TokenURL, freshToken).PreventStrayRequests()
	creds := tests.Credentials(t, client)
	now := client.Now()
	expired := login.Session{AccessToken: "old-access", RefreshToken: "refresh", ExpiresAt: now.Add(-time.Minute)}

	resolved, rotated, err := login.Resolve(client.Context(), creds, expired, now)
	if err != nil {
		t.Fatal(err)
	}
	if !rotated || resolved.AccessToken != "fresh-access" || resolved.RefreshToken != "rotated-refresh" {
		t.Fatalf("resolved = %+v, rotated = %t", resolved, rotated)
	}
	if !resolved.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("expires at %s", resolved.ExpiresAt)
	}
	stored, err := model.Find[models.RailwayCredentials](client.Context(), creds.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.AccessToken != "fresh-access" || stored.RefreshToken != "rotated-refresh" {
		t.Fatalf("stored credentials = %+v", stored)
	}

	fresh := login.Session{AccessToken: "fresh-access", RefreshToken: "refresh", ExpiresAt: now.Add(time.Hour)}
	resolved, rotated, err = login.Resolve(client.Context(), creds, fresh, now)
	if err != nil || rotated || resolved.AccessToken != "fresh-access" {
		t.Fatalf("resolved = %+v, rotated = %t, err = %v", resolved, rotated, err)
	}
	railway.AssertSentCount(1)
}

func TestResolveSessionKeepsRefreshTokenRailwayDidNotRotate(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).Respond(tests.TokenURL, httpclienttest.JSON(map[string]any{
		"access_token": "fresh-access", "expires_in": 3600,
	}))
	creds := tests.Credentials(t, client)
	now := client.Now()

	resolved, _, err := login.Resolve(client.Context(), creds,
		login.Session{AccessToken: "old", RefreshToken: "long-lived-refresh", ExpiresAt: now.Add(-time.Minute)}, now)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.RefreshToken != "long-lived-refresh" {
		t.Fatalf("resolved = %+v", resolved)
	}
}

func TestResolveSessionFailsWhenRailwayRejectsTheGrant(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).Respond(tests.TokenURL, httpclienttest.JSON(map[string]any{"error": "invalid_grant"}).WithStatus(http.StatusBadRequest))
	creds := tests.Credentials(t, client)
	now := client.Now()

	if _, _, err := login.Resolve(client.Context(), creds,
		login.Session{AccessToken: "old", RefreshToken: "revoked", ExpiresAt: now.Add(-time.Minute)}, now); err == nil {
		t.Fatal("a revoked grant was accepted")
	}
	if _, _, err := login.Resolve(client.Context(), creds,
		login.Session{AccessToken: "old", ExpiresAt: now.Add(-time.Minute)}, now); err == nil {
		t.Fatal("a session without a refresh token was accepted")
	}
}

func TestRequireAuthRefreshesAndReissuesTheSession(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).
		Respond(tests.TokenURL, freshToken).
		Respond(tests.GraphQLURL, tests.RailwayUser).
		PreventStrayRequests()
	tests.Credentials(t, client)
	expired, err := login.Encode(tests.ClientSecret, login.Session{
		AccessToken: "old-access", RefreshToken: "refresh", ExpiresAt: client.Now().Add(-time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	res := client.WithCookie(login.CookieName, expired).Get("/api/auth/me").AssertOK().AssertJSONPath("id", "user-1")

	cookie := res.Cookie(login.CookieName)
	if cookie == nil || cookie.Value == expired {
		t.Fatalf("cookie = %+v", cookie)
	}
	renewed, err := login.Decode(tests.ClientSecret, cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.AccessToken != "fresh-access" || renewed.RefreshToken != "rotated-refresh" {
		t.Fatalf("renewed session = %+v", renewed)
	}
}

func TestRequireAuthRejectsSessionsRailwayNoLongerHonours(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).Respond(tests.TokenURL, httpclienttest.JSON(map[string]any{"error": "invalid_grant"}).WithStatus(http.StatusBadRequest))
	tests.Credentials(t, client)
	revoked, err := login.Encode(tests.ClientSecret, login.Session{
		AccessToken: "old-access", RefreshToken: "revoked", ExpiresAt: client.Now().Add(-time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, value := range []string{revoked, "garbage"} {
		res := client.WithCookie(login.CookieName, value).Get("/api/auth/me").AssertUnauthorized()
		if cookie := res.Cookie(login.CookieName); cookie == nil || cookie.MaxAge >= 0 {
			t.Fatalf("rejected session cookie = %+v", cookie)
		}
	}
	client.Get("/api/auth/me").AssertUnauthorized().AssertJSONPath("error", "not authenticated")
}

func TestConcurrentRequestsRefreshTheGrantOnce(t *testing.T) {
	client := tests.New(t)
	var mu sync.Mutex
	refreshes := 0
	httpclienttest.New(client).Respond(tests.TokenURL, httpclienttest.AnswerFunc(func(*httpclienttest.Request) httpclienttest.Answer {
		mu.Lock()
		refreshes++
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		return freshToken
	}))
	creds := tests.Credentials(t, client)
	now := client.Now()
	expired := login.Session{AccessToken: "old", RefreshToken: "shared-refresh", ExpiresAt: now.Add(-time.Hour)}

	var wg sync.WaitGroup
	results := make([]login.Session, 5)
	errs := make([]error, 5)
	for i := range results {
		wg.Go(func() {
			results[i], _, errs[i] = login.Resolve(client.Context(), creds, expired, now)
		})
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("caller %d: %v", i, err)
		}
		if results[i].AccessToken != "fresh-access" {
			t.Fatalf("caller %d resolved %+v", i, results[i])
		}
	}
	if refreshes != 1 {
		t.Fatalf("refreshes = %d, want 1", refreshes)
	}
}
