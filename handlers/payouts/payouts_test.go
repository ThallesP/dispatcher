package payouts

import (
	"testing"
	"time"

	"dispatcher/models"
)

func cashPayout(at time.Time, cents int64, status string) models.Payout {
	return models.Payout{ID: "w-" + at.Format(time.RFC3339Nano), CreatedAt: at, AmountCents: cents, Status: status, Kind: "cash", Destination: "Bank ••8149"}
}

func TestBuildPayoutHistoryAccumulatesAcrossTheWindow(t *testing.T) {
	now := time.Date(2026, 8, 30, 15, 0, 0, 0, time.UTC)
	day := func(d int) time.Time { return time.Date(2026, 8, d, 9, 0, 0, 0, time.UTC) }

	got := buildHistory([]models.Payout{
		cashPayout(day(20), 40000, "COMPLETED"), // previous window
		cashPayout(day(24), 10000, "COMPLETED"),
		cashPayout(day(28), 15000, "COMPLETED"),
		cashPayout(day(30), 12000, "PENDING"),
	}, 7, now)

	if len(got.Points) != 7 {
		t.Fatalf("points = %d, want 7", len(got.Points))
	}
	if first := got.Points[0]; first.Date != "2026-08-24" || first.CashCents != 10000 || first.Count != 1 {
		t.Errorf("points[0] = %+v, want Aug 24 / 10000 / 1", first)
	}
	for i, date := range []string{"2026-08-25", "2026-08-26", "2026-08-27"} {
		p := got.Points[i+1]
		if p.Date != date || p.CashCents != 10000 || p.Count != 1 {
			t.Errorf("points[%d] = %+v, want %s holding 10000 / 1", i+1, p, date)
		}
	}
	if last := got.Points[6]; last.Date != "2026-08-30" || last.CashCents != 37000 || last.Count != 3 {
		t.Errorf("points[last] = %+v, want Aug 30 / 37000 / 3", last)
	}

	want := window{Days: 7, TotalCents: 37000, PreviousCents: 40000, Count: 3}
	gotWindow := got.Window
	if gotWindow.ChangePct == nil {
		t.Fatalf("window.ChangePct = nil, want a comparison against the previous 7d")
	}
	if pct := *gotWindow.ChangePct; pct > -7.4 || pct < -7.6 {
		t.Errorf("window.ChangePct = %v, want ≈-7.5%%", pct)
	}
	gotWindow.ChangePct = nil
	if gotWindow != want {
		t.Errorf("window = %+v, want %+v", gotWindow, want)
	}

	if got.Totals.LifetimeCents != 77000 || got.Totals.Count != 4 {
		t.Errorf("totals = %+v, want lifetime 77000 across 4 payouts", got.Totals)
	}
	if got.Totals.PendingCents != 12000 || got.Totals.PendingCount != 1 {
		t.Errorf("pending = %d/%d, want 12000/1", got.Totals.PendingCents, got.Totals.PendingCount)
	}
}

func TestBuildPayoutHistoryExcludesVoidPayoutsButStillListsThem(t *testing.T) {
	now := time.Date(2026, 8, 30, 15, 0, 0, 0, time.UTC)
	at := time.Date(2026, 8, 29, 9, 0, 0, 0, time.UTC)

	got := buildHistory([]models.Payout{
		cashPayout(at, 99900, "FAILED"),
		cashPayout(at.Add(-time.Hour), 10000, "COMPLETED"),
	}, 7, now)

	if len(got.Payouts) != 2 {
		t.Fatalf("payouts = %d, want both rows listed", len(got.Payouts))
	}
	if got.Payouts[0].Status != "FAILED" {
		t.Errorf("payouts[0].Status = %q, want the newest (failed) row first", got.Payouts[0].Status)
	}
	if got.Window.TotalCents != 10000 || got.Totals.LifetimeCents != 10000 || got.Window.Count != 1 {
		t.Errorf("window %+v / totals %+v, want only the completed 10000 counted", got.Window, got.Totals)
	}
}

func TestBuildPayoutHistoryCapsTableRows(t *testing.T) {
	now := time.Date(2026, 8, 30, 15, 0, 0, 0, time.UTC)
	payouts := []models.Payout{}
	for i := range 20 {
		payouts = append(payouts, cashPayout(now.Add(-time.Duration(i)*time.Hour), 10000, "COMPLETED"))
	}

	got := buildHistory(payouts, 30, now)

	if len(got.Payouts) != recentPayoutRows {
		t.Errorf("payouts = %d, want capped at %d", len(got.Payouts), recentPayoutRows)
	}
	if got.TotalRows != 20 {
		t.Errorf("totalRows = %d, want 20 so the table can say what it hides", got.TotalRows)
	}
	if got.Totals.Count != 20 || got.Window.Count != 20 {
		t.Errorf("counts = %d/%d, want all 20 counted despite the row cap", got.Totals.Count, got.Window.Count)
	}
}
