package actions

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"dispatcher/models"
	"dispatcher/railway"
	"dispatcher/services"
)

func SyncPayouts(ctx context.Context) (inserted, updated int, err error) {
	token, customerID, err := WorkspaceCustomer(ctx)
	if err != nil {
		return 0, 0, err
	}
	records, truncated, err := services.From(ctx).Railway.PayoutHistory(ctx, token, customerID)
	if err != nil {
		return 0, 0, err
	}
	if truncated {
		slog.WarnContext(ctx, "The payout history is longer than the page walk, so the oldest payouts were not read.")
	}

	syncedAt := date.Now(ctx).UTC()
	fetched := make([]models.Payout, 0, len(records))
	for _, record := range records {
		fetched = append(fetched, PayoutFromRecord(record, syncedAt))
	}

	stored, err := model.Query[models.Payout]().Get(ctx)
	if err != nil {
		return 0, 0, err
	}
	existing := make(map[string]models.Payout, len(stored))
	for _, payout := range stored {
		existing[payout.ID] = payout
	}

	inserts, updates := DiffPayouts(fetched, existing)
	if len(inserts) > 0 {
		if err := model.CreateMany(ctx, inserts); err != nil {
			return 0, 0, err
		}
	}
	for _, payout := range updates {
		_, err := model.Query[models.Payout]().WhereEq("id", payout.ID).Update(ctx, db.Values{
			"status":       payout.Status,
			"amount_cents": payout.AmountCents,
			"destination":  payout.Destination,
			"synced_at":    syncedAt,
		})
		if err != nil {
			return len(inserts), 0, err
		}
	}

	return len(inserts), len(updates), nil
}

func PayoutFromRecord(record railway.PayoutRecord, syncedAt time.Time) models.Payout {
	payout := models.Payout{
		ID:          record.ID,
		CreatedAt:   record.CreatedAt.UTC(),
		AmountCents: record.Amount,
		Status:      record.Status,
		Kind:        "cash",
		Destination: payoutDestination(record),
		AccountID:   record.Account.ID,
		SyncedAt:    syncedAt,
	}
	if payout.ID == "" {
		payout.ID = fmt.Sprintf("credit:%s:%d", payout.CreatedAt.Format(time.RFC3339Nano), record.Amount)
	}
	if payout.Status == "" {
		payout.Status = "COMPLETED"
	}
	if record.IsCredit() {
		payout.Kind = "credits"
	}

	return payout
}

func payoutDestination(record railway.PayoutRecord) string {
	if record.IsCredit() {
		return "Railway credits"
	}

	stripe := record.Account.StripeConnect
	switch {
	case stripe.BankLast4 != "":
		return "Bank ••" + stripe.BankLast4
	case stripe.CardLast4 != "":
		return "Card ••" + stripe.CardLast4
	case record.Account.Platform != "":
		label := strings.ToLower(strings.ReplaceAll(record.Account.Platform, "_", " "))
		return strings.ToUpper(label[:1]) + label[1:]
	default:
		return "Unknown account"
	}
}

func DiffPayouts(fetched []models.Payout, existing map[string]models.Payout) (inserts, updates []models.Payout) {
	for _, payout := range fetched {
		prev, ok := existing[payout.ID]
		if !ok {
			inserts = append(inserts, payout)
			continue
		}
		if prev.Status != payout.Status || prev.AmountCents != payout.AmountCents || prev.Destination != payout.Destination {
			updates = append(updates, payout)
		}
	}

	return inserts, updates
}
