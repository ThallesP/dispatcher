package commands

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/schedule"

	"dispatcher/actions"
	"dispatcher/notify"
)

func Schedule(ctx context.Context, s *schedule.Schedule) {
	s.Call("template-snapshots", collectSnapshotsAndPayouts).Hourly().WithoutOverlapping()
	s.Call("weekly-summary", sendWeeklySummary).WeeklyOn(time.Monday, "09:00")
	s.Call("auto-withdraw", actions.RunAutoWithdraw).EveryMinute().When(actions.IsAutoWithdrawDue)
}

func collectSnapshotsAndPayouts(ctx context.Context) error {
	snapshotErr := actions.CollectTemplateSnapshots(ctx)
	inserted, updated, syncErr := actions.SyncPayouts(ctx)
	if inserted > 0 || updated > 0 {
		slog.InfoContext(ctx, "Synced payouts.", "new", inserted, "updated", updated)
	}

	return errors.Join(snapshotErr, syncErr)
}

func sendWeeklySummary(ctx context.Context) error {
	event, ok, err := notify.WeeklySummary(ctx, date.Now(ctx).UTC())
	if err != nil || !ok {
		return err
	}
	notify.All(ctx, event)

	return nil
}
