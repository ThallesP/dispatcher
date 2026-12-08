package tests

import (
	"testing"
	"time"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"dispatcher/bootstrap"
	"dispatcher/login"
	"dispatcher/models"
)

const (
	ClientSecret = "client-secret"
	GraphQLURL   = "https://backboard.railway.com/graphql/v2"
	TokenURL     = "https://backboard.railway.com/oauth/token"
)

var RailwayUser = httpclienttest.JSON(map[string]any{
	"data": map[string]any{
		"project": map[string]any{"workspaceId": "workspace-1"},
		"me":      map[string]any{"id": "user-1", "workspaces": []any{map[string]any{"id": "workspace-1"}}},
	},
})

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_ENV":            "testing",
			"APP_DEBUG":          "true",
			"CACHE_STORE":        "memory",
			"DATABASE_URL":       "sqlite::memory:",
			"OTEL_SDK_DISABLED":  "true",
			"QUEUE_CONNECTION":   "sync",
			"CALLBACK_URL":       "https://dispatcher.example/api/auth/callback",
			"RAILWAY_PROJECT_ID": "project-1",
		}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...)
}

func Credentials(t testing.TB, client *laraveltest.Client) models.RailwayCredentials {
	t.Helper()
	creds := models.RailwayCredentials{
		ClientID:       "client-id",
		ClientSecret:   ClientSecret,
		AccessToken:    "workspace-access",
		RefreshToken:   "workspace-refresh",
		TokenExpiresAt: client.Now().Add(time.Hour),
		CreatedAt:      client.Now(),
	}
	if err := model.Create(client.Context(), &creds); err != nil {
		t.Fatal(err)
	}

	return creds
}

func SignIn(t testing.TB, client *laraveltest.Client) *laraveltest.Client {
	t.Helper()
	Credentials(t, client)
	value, err := login.Encode(ClientSecret, login.Session{
		AccessToken:  "user-access",
		RefreshToken: "user-refresh",
		ExpiresAt:    client.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	return client.WithCookie(login.CookieName, value)
}
