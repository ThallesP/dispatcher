package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"dispatcher/spa"
)

func SPA(route *routing.Router, cfg *config.Config) {
	handler, err := spa.Handler()
	if err != nil {
		panic(err)
	}

	route.Fallback(web.WrapHandler(handler))
}
