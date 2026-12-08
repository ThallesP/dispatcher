package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"dispatcher/handlers/analytics"
	"dispatcher/handlers/clilogins"
	"dispatcher/handlers/health"
	"dispatcher/handlers/notifications"
	"dispatcher/handlers/oauth"
	"dispatcher/handlers/payouts"
	"dispatcher/handlers/raw"
	"dispatcher/handlers/sessions"
	"dispatcher/handlers/withdraw"
	"dispatcher/login"
)

func API(route *routing.Router, cfg *config.Config) {
	route = route.Middleware(web.MiddlewareFunc(noStore))

	route.Get("/health", health.Show)
	route.Get("/auth/redirect", oauth.Redirect)
	route.Get("/auth/callback", oauth.Callback)
	route.Post("/auth/cli/start", clilogins.Start)
	route.Post("/auth/cli/exchange", clilogins.Exchange)
	route.Post("/auth/cli/redeem", clilogins.Redeem)
	route.Post("/auth/logout", sessions.Destroy)

	authed := route.Middleware(login.Required{})
	authed.Get("/auth/cli/issue", oauth.IssueCLI)
	authed.Post("/auth/cli/pickup", clilogins.Pickup)
	authed.Get("/auth/me", sessions.Show)
	authed.Get("/analytics/payout", analytics.PayoutSeries)
	authed.Get("/analytics/summary", analytics.Summary)
	authed.Get("/analytics/templates", analytics.Templates)
	authed.Get("/analytics/templates/{template}/projects", analytics.TemplateProjects)
	authed.Post("/analytics/refresh", analytics.Refresh)
	authed.Get("/payouts", payouts.Index)
	authed.Get("/raw/snapshots", raw.Snapshots)
	authed.Get("/raw/payouts", raw.Payouts)
	authed.Get("/withdraw/settings", withdraw.Settings)
	authed.Post("/withdraw/settings", withdraw.UpdateSettings)
	authed.Get("/withdraw/accounts", withdraw.Accounts)
	authed.Get("/notify/targets", notifications.Index)
	authed.Post("/notify/targets", notifications.Store)
	authed.Put("/notify/targets/{id}", notifications.Update)
	authed.Delete("/notify/targets/{id}", notifications.Destroy)
	authed.Post("/notify/targets/{id}/test", notifications.Test)
	authed.Post("/notify/test", notifications.TestDraft)
	authed.Get("/notify/presets", notifications.Presets)
}

func noStore(r *web.Request, next web.Next) *web.Response {
	return next(r).WithHeader("Cache-Control", "no-store")
}
