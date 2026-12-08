package health

import (
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/web"
)

func Show(r *web.Request) *web.Response {
	if _, err := db.SelectOne[int64](r, "select 1"); err != nil {
		return web.JSON(map[string]string{"status": "db unreachable"}).WithStatus(http.StatusServiceUnavailable)
	}

	return web.JSON(map[string]string{"status": "ok"})
}
