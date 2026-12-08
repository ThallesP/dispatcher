package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"go.laravel.com/httpclient"
	"go.laravel.com/model"

	"dispatcher/models"
)

type StatusError struct {
	StatusCode int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("status %d", e.StatusCode)
}

func Send(ctx context.Context, target models.NotificationTarget, ev Event) error {
	body, headers, err := Render(target, ev)
	if err != nil {
		return err
	}

	request := httpclient.Timeout(10*time.Second).Body(body, headers.Get("Content-Type"))
	for name := range headers {
		request = request.Header(name, headers.Get(name))
	}
	res, err := request.Post(ctx, target.URL)
	if err != nil {
		return errors.New("request failed")
	}
	if !res.Successful() {
		return &StatusError{StatusCode: res.Status}
	}

	return nil
}

func All(ctx context.Context, ev Event) {
	subscription := map[string]string{
		"payout":         "on_payout",
		"health_drop":    "on_health_drop",
		"weekly_summary": "on_weekly_summary",
	}[ev.Event]
	if subscription == "" {
		return
	}

	targets, err := model.Query[models.NotificationTarget]().
		WhereEq("enabled", true).
		WhereEq(subscription, true).
		OrderBy("created_at").
		Get(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "Could not load notification targets.", "error", err)
		return
	}

	for _, target := range targets {
		if err := Send(ctx, target, ev); err != nil {
			slog.WarnContext(ctx, "Notification failed.", "target", target.Name, "error", err)
		}
	}
}
