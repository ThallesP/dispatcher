package login

import (
	"context"
	"net/http"

	"go.laravel.com/date"
	"go.laravel.com/web"

	"dispatcher/actions"
	"dispatcher/railway"
	"dispatcher/services"
)

type userKey struct{}

type Required struct{}

func (Required) Handle(r *web.Request, next web.Next) *web.Response {
	cookie, err := r.Cookie(CookieName)
	if err != nil || cookie.Value == "" {
		return web.Abortf(http.StatusUnauthorized, "not authenticated")
	}
	creds, err := actions.Credentials(r)
	if err != nil {
		return web.Abortf(http.StatusInternalServerError, "no client credentials, start at /api/auth/redirect")
	}

	current, err := Decode(creds.ClientSecret, cookie.Value)
	if err != nil {
		return reject(r)
	}
	now := date.Now(r)
	resolved, refreshed, err := Resolve(r, creds, current, now)
	if err != nil {
		return reject(r)
	}
	user, err := services.From(r).Railway.User(r, resolved.AccessToken)
	if err != nil {
		return reject(r)
	}

	r = r.WithContext(context.WithValue(r.Context(), userKey{}, user))
	if !refreshed {
		return next(r)
	}

	value, err := Encode(creds.ClientSecret, resolved)
	if err != nil {
		return web.Abortf(http.StatusInternalServerError, "could not renew the session")
	}

	return next(r).WithCookie(SessionCookie(r, value, now))
}

func reject(r *web.Request) *web.Response {
	return web.Abortf(http.StatusUnauthorized, "invalid or expired session").WithCookie(ClearSessionCookie(r))
}

func UserFrom(ctx context.Context) railway.User {
	user, _ := ctx.Value(userKey{}).(railway.User)
	return user
}
