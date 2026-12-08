package services

import (
	"context"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"dispatcher/cliauth"
	"dispatcher/railway"
)

type Services struct {
	Railway       *railway.Client
	CLIHandoffs   *cliauth.Store
	SecureCookies bool
}

func New(env *config.Env, app *laravel.App) Services {
	callbackURL := env.String("CALLBACK_URL", "")

	return Services{
		Railway: &railway.Client{
			CallbackURL: callbackURL,
			ProjectID:   env.String("RAILWAY_PROJECT_ID", ""),
		},
		CLIHandoffs:   cliauth.NewStore(),
		SecureCookies: strings.HasPrefix(callbackURL, "https://"),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
