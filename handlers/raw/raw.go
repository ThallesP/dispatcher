package raw

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"dispatcher/handlers/analytics"
	"dispatcher/models"
)

const (
	defaultLimit = 1000
	maxLimit     = 10000
	maxDays      = 3650
)

type query struct {
	Since *time.Time
	Until *time.Time
	Limit int
}

type response[T any] struct {
	Rows      []T  `json:"rows"`
	Count     int  `json:"count"`
	Truncated bool `json:"truncated"`
}

func Snapshots(r *web.Request) *web.Response {
	q, err := parseQuery(r.URL.Query(), date.Now(r).UTC())
	if err != nil {
		return web.Abortf(http.StatusBadRequest, "%v", err)
	}

	snapshots := model.Query[models.TemplateSnapshot]()
	if ref := r.URL.Query().Get("template"); ref != "" {
		template, ok, err := analytics.ResolveTemplate(r, ref)
		if err != nil {
			return web.Fail(err)
		}
		if !ok {
			return web.Abortf(http.StatusNotFound, "template not found")
		}
		snapshots = snapshots.WhereEq("template_id", template.TemplateID)
	}
	rows, err := scope(snapshots, q, "sampled_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(newResponse(rows, q.Limit))
}

func Payouts(r *web.Request) *web.Response {
	q, err := parseQuery(r.URL.Query(), date.Now(r).UTC())
	if err != nil {
		return web.Abortf(http.StatusBadRequest, "%v", err)
	}
	rows, err := scope(model.Query[models.Payout](), q, "created_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(newResponse(rows, q.Limit))
}

func parseQuery(values url.Values, now time.Time) (query, error) {
	q := query{Limit: defaultLimit}
	if v := values.Get("limit"); v != "" {
		limit, err := strconv.Atoi(v)
		if err != nil || limit < 1 || limit > maxLimit {
			return q, fmt.Errorf("limit must be between 1 and %d", maxLimit)
		}
		q.Limit = limit
	}
	if v := values.Get("days"); v != "" {
		if values.Get("since") != "" {
			return q, errors.New("pass days or since, not both")
		}
		days, err := strconv.Atoi(v)
		if err != nil || days < 1 || days > maxDays {
			return q, fmt.Errorf("days must be between 1 and %d", maxDays)
		}
		since := now.AddDate(0, 0, -days)
		q.Since = &since
	}
	for name, dst := range map[string]**time.Time{"since": &q.Since, "until": &q.Until} {
		v := values.Get(name)
		if v == "" {
			continue
		}
		t, err := parseTime(v)
		if err != nil {
			return q, fmt.Errorf("%s must be an RFC 3339 time or a YYYY-MM-DD date", name)
		}
		*dst = &t
	}
	if q.Since != nil && q.Until != nil && !q.Since.Before(*q.Until) {
		return q, errors.New("since must be before until")
	}

	return q, nil
}

func parseTime(v string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.UTC(), nil
	}

	return time.Parse(time.DateOnly, v)
}

func scope[T any](builder *model.Builder[T], q query, column string) *model.Builder[T] {
	if q.Since != nil {
		builder = builder.WhereGe(column, *q.Since)
	}
	if q.Until != nil {
		builder = builder.WhereLt(column, *q.Until)
	}

	return builder.OrderByDesc(column).OrderByDesc("id").Limit(q.Limit + 1)
}

func newResponse[T any](rows []T, limit int) response[T] {
	truncated := len(rows) > limit
	if truncated {
		rows = rows[:limit]
	}

	return response[T]{Rows: rows, Count: len(rows), Truncated: truncated}
}
