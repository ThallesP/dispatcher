package actions

import (
	"context"
	"log/slog"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"github.com/robfig/cron/v3"

	"dispatcher/models"
	"dispatcher/notify"
	"dispatcher/railway"
	"dispatcher/services"
)

const DefaultAutoWithdrawSchedule = "0 8 * * *"

func AutoWithdrawSettings(ctx context.Context) (models.AutoWithdrawSettings, error) {
	settings, err := model.Find[models.AutoWithdrawSettings](ctx, models.AutoWithdrawSettingsID)
	if db.IsNotFound(err) {
		return models.AutoWithdrawSettings{ID: models.AutoWithdrawSettingsID, Schedule: DefaultAutoWithdrawSchedule}, nil
	}
	if err != nil {
		return models.AutoWithdrawSettings{}, err
	}
	if settings.Schedule == "" {
		settings.Schedule = DefaultAutoWithdrawSchedule
	}

	return settings, nil
}

func SaveAutoWithdrawSettings(ctx context.Context, settings models.AutoWithdrawSettings) error {
	settings.ID = models.AutoWithdrawSettingsID
	settings.UpdatedAt = date.Now(ctx).UTC()
	_, err := model.Upsert(ctx, []models.AutoWithdrawSettings{settings}, []string{"id"},
		"enabled", "withdrawal_account_id", "schedule", "updated_at")

	return err
}

func IsAutoWithdrawDue(ctx context.Context) (bool, error) {
	settings, err := AutoWithdrawSettings(ctx)
	if err != nil {
		return false, err
	}
	if !settings.Enabled {
		return false, nil
	}

	schedule, err := cron.ParseStandard(settings.Schedule)
	if err != nil {
		slog.WarnContext(ctx, "The stored auto-withdraw schedule is invalid, so the default applies.", "schedule", settings.Schedule, "error", err)
		schedule, _ = cron.ParseStandard(DefaultAutoWithdrawSchedule)
	}
	minute := date.Now(ctx).UTC().Truncate(time.Minute)

	return schedule.Next(minute.Add(-time.Second)).Equal(minute), nil
}

func RunAutoWithdraw(ctx context.Context) error {
	acquired, err := cache.Lock("auto-withdraw", 5*time.Minute).Run(ctx, autoWithdraw)
	if err != nil {
		return err
	}
	if !acquired {
		slog.InfoContext(ctx, "An auto-withdraw run is already in progress, so this one was skipped.")
	}

	return nil
}

func autoWithdraw(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	settings, err := AutoWithdrawSettings(ctx)
	if err != nil {
		return err
	}
	if !settings.Enabled || settings.WithdrawalAccountID == "" {
		return nil
	}

	token, customerID, err := WorkspaceCustomer(ctx)
	if err != nil {
		return err
	}
	railwayClient := services.From(ctx).Railway
	balanceCents, err := railwayClient.AvailableBalanceCents(ctx, token, customerID)
	if err != nil {
		return err
	}
	if balanceCents <= railway.WithdrawMinimumCents {
		slog.InfoContext(ctx, "The balance is not above the withdrawal minimum, so auto-withdraw skipped.",
			"balanceCents", balanceCents, "minimumCents", railway.WithdrawMinimumCents)
		return nil
	}

	pending, err := railwayClient.PendingWithdrawalCount(ctx, token, customerID)
	if err != nil {
		return err
	}
	if pending > 0 {
		slog.InfoContext(ctx, "A withdrawal is still pending, so auto-withdraw skipped.", "pending", pending)
		return nil
	}

	amountCents := balanceCents / 500 * 500
	if err := railwayClient.CreateCashWithdrawal(ctx, token, customerID, settings.WithdrawalAccountID, amountCents); err != nil {
		return err
	}
	slog.InfoContext(ctx, "Requested a withdrawal.", "amountCents", amountCents)

	if _, _, err := SyncPayouts(ctx); err != nil {
		slog.ErrorContext(ctx, "Could not sync payouts after the withdrawal.", "error", err)
	}
	event := notify.PayoutEvent(amountCents, settings.WithdrawalAccountID, date.Now(ctx).UTC())
	laravel.Background(ctx, func(ctx context.Context) error {
		notify.All(ctx, event)
		return nil
	})

	return nil
}
