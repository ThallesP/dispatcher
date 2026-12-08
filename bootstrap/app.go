package bootstrap

import (
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/middleware"
	"go.laravel.com/web"

	"dispatcher/commands"
	"dispatcher/database/migrations"
	"dispatcher/routes"
	"dispatcher/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Configure: configure,
		Routes: laravel.Routes{
			API:  routes.API,
			Bare: routes.SPA,
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Remove(middleware.TrustHosts{})
			m.Remove(middleware.TrimStrings{})
			m.Remove(middleware.ConvertEmptyStrings{})
		},
		Errors: web.Errors{Render: renderError},

		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Schedule:   commands.Schedule,

		Services: laravel.BuildServices(services.New),
	}
}

func configure(cfg *config.Config, env *config.Env) {
	cfg.Server.Host = env.String("SERVER_HOST", "::")
	cfg.Server.Port = env.Value("PORT", 8090, strconv.Atoi)
}

func renderError(r *web.Request, err error) *web.Response {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		return nil
	}

	return web.JSON(map[string]string{"error": web.PublicMessage(r, err)}).
		WithStatus(web.StatusOf(err)).
		WithHeader("Cache-Control", "no-store")
}
