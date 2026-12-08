package sessions

import (
	"go.laravel.com/web"

	"dispatcher/login"
)

func Show(r *web.Request) *web.Response {
	return web.JSON(login.UserFrom(r))
}

func Destroy(r *web.Request) *web.Response {
	return web.JSON(map[string]string{"status": "signed out"}).WithCookie(login.ClearSessionCookie(r))
}
