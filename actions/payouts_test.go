package actions_test

import (
	"testing"
	"time"

	"dispatcher/actions"
	"dispatcher/models"
	"dispatcher/railway"
)

func cashRecord(at time.Time, cents int64, status, bankLast4 string) railway.PayoutRecord {
	rec := railway.PayoutRecord{Typename: "Withdrawal", ID: "w-" + at.Format(time.RFC3339), Amount: cents, Status: status, CreatedAt: at}
	rec.Account.ID = "acct-1"
	rec.Account.Platform = "STRIPE_CONNECT"
	rec.Account.StripeConnect.BankLast4 = bankLast4
	return rec
}

func creditRecord(at time.Time, cents int64) railway.PayoutRecord {
	return railway.PayoutRecord{Typename: "CreditWithdrawalInfo", Amount: cents, CreatedAt: at}
}

func cashPayout(at time.Time, cents int64, status string) models.Payout {
	return models.Payout{ID: "w-" + at.Format(time.RFC3339Nano), CreatedAt: at, AmountCents: cents, Status: status, Kind: "cash", Destination: "Bank ••8149"}
}

func TestPayoutFromRecordNormalizesCreditsAndDestinations(t *testing.T) {
	at := time.Date(2026, 8, 2, 9, 0, 0, 0, time.UTC)
	syncedAt := time.Date(2026, 8, 31, 0, 0, 0, 0, time.UTC)

	credit := actions.PayoutFromRecord(creditRecord(at, 2500), syncedAt)
	if credit.Kind != "credits" || credit.Status != "COMPLETED" || credit.Destination != "Railway credits" {
		t.Errorf("credit = %+v, want kind=credits status=COMPLETED destination=Railway credits", credit)
	}
	if again := actions.PayoutFromRecord(creditRecord(at, 2500), syncedAt.Add(time.Hour)); again.ID != credit.ID {
		t.Errorf("credit id = %q then %q, want a stable synthetic key", credit.ID, again.ID)
	}
	if other := actions.PayoutFromRecord(creditRecord(at, 9900), syncedAt); other.ID == credit.ID {
		t.Errorf("two different credits share id %q", other.ID)
	}

	card := cashRecord(at, 10000, "COMPLETED", "")
	card.Account.StripeConnect.CardLast4 = "4242"
	bare := cashRecord(at, 10000, "COMPLETED", "")
	bare.Account.StripeConnect.CardLast4 = ""

	for _, tc := range []struct {
		name string
		rec  railway.PayoutRecord
		want string
	}{
		{"bank", cashRecord(at, 10000, "COMPLETED", "8149"), "Bank ••8149"},
		{"card", card, "Card ••4242"},
		{"platform only", bare, "Stripe connect"},
	} {
		if got := actions.PayoutFromRecord(tc.rec, at).Destination; got != tc.want {
			t.Errorf("%s destination = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDiffPayoutsOnlyWritesWhatChanged(t *testing.T) {
	at := time.Date(2026, 8, 30, 9, 0, 0, 0, time.UTC)
	settled := cashPayout(at, 10000, "COMPLETED")
	pending := cashPayout(at.Add(time.Hour), 15000, "PENDING")
	fresh := cashPayout(at.Add(2*time.Hour), 12000, "COMPLETED")

	nowSettled := pending
	nowSettled.Status = "COMPLETED"

	inserts, updates := actions.DiffPayouts(
		[]models.Payout{settled, nowSettled, fresh},
		map[string]models.Payout{settled.ID: settled, pending.ID: pending},
	)

	if len(inserts) != 1 || inserts[0].ID != fresh.ID {
		t.Errorf("inserts = %+v, want only the unseen payout", inserts)
	}
	if len(updates) != 1 || updates[0].ID != pending.ID || updates[0].Status != "COMPLETED" {
		t.Errorf("updates = %+v, want only the pending row settling", updates)
	}
}
