package payouts

import (
	"slices"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"dispatcher/models"
)

const recentPayoutRows = 8

type point struct {
	Date         string `json:"date"`
	CashCents    int64  `json:"cashCents"`
	CreditsCents int64  `json:"creditsCents"`
	Count        int    `json:"count"`
}

type window struct {
	Days          int      `json:"days"`
	TotalCents    int64    `json:"totalCents"`
	PreviousCents int64    `json:"previousCents"`
	ChangePct     *float64 `json:"changePct"`
	Count         int      `json:"count"`
}

type totals struct {
	LifetimeCents int64      `json:"lifetimeCents"`
	CashCents     int64      `json:"cashCents"`
	CreditsCents  int64      `json:"creditsCents"`
	PendingCents  int64      `json:"pendingCents"`
	PendingCount  int        `json:"pendingCount"`
	Count         int        `json:"count"`
	FirstPayoutAt *time.Time `json:"firstPayoutAt"`
	LastPayoutAt  *time.Time `json:"lastPayoutAt"`
}

type historyResponse struct {
	Points    []point         `json:"points"`
	Window    window          `json:"window"`
	Totals    totals          `json:"totals"`
	Payouts   []models.Payout `json:"payouts"`
	TotalRows int             `json:"totalRows"`
}

func Index(r *web.Request) *web.Response {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || days < 1 || days > 365 {
		days = 30
	}
	payouts, err := model.Query[models.Payout]().OrderByDesc("created_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(buildHistory(payouts, days, date.Now(r).UTC()))
}

func buildHistory(payouts []models.Payout, days int, now time.Time) historyResponse {
	resp := historyResponse{
		Points:    []point{},
		Payouts:   []models.Payout{},
		Window:    window{Days: days},
		TotalRows: len(payouts),
	}

	sorted := slices.Clone(payouts)
	slices.SortStableFunc(sorted, func(a, b models.Payout) int { return b.CreatedAt.Compare(a.CreatedAt) })
	for _, payout := range sorted[:min(len(sorted), recentPayoutRows)] {
		payout.CreatedAt = payout.CreatedAt.UTC()
		resp.Payouts = append(resp.Payouts, payout)
	}

	today := now.UTC().Truncate(24 * time.Hour)
	windowStart := today.AddDate(0, 0, -(days - 1))
	previousStart := windowStart.AddDate(0, 0, -days)
	perDayCash := map[string]int64{}
	perDayCredits := map[string]int64{}
	perDayCount := map[string]int{}

	for _, payout := range sorted {
		if payout.IsVoid() {
			continue
		}
		at := payout.CreatedAt.UTC()
		isCredit := payout.Kind == "credits"

		resp.Totals.Count++
		resp.Totals.LifetimeCents += payout.AmountCents
		if isCredit {
			resp.Totals.CreditsCents += payout.AmountCents
		} else {
			resp.Totals.CashCents += payout.AmountCents
		}
		if payout.Status == "PENDING" {
			resp.Totals.PendingCount++
			resp.Totals.PendingCents += payout.AmountCents
		}
		if resp.Totals.LastPayoutAt == nil || at.After(*resp.Totals.LastPayoutAt) {
			resp.Totals.LastPayoutAt = &at
		}
		if resp.Totals.FirstPayoutAt == nil || at.Before(*resp.Totals.FirstPayoutAt) {
			resp.Totals.FirstPayoutAt = &at
		}

		switch {
		case !at.Before(windowStart):
			key := at.Format(time.DateOnly)
			perDayCount[key]++
			if isCredit {
				perDayCredits[key] += payout.AmountCents
			} else {
				perDayCash[key] += payout.AmountCents
			}
			resp.Window.TotalCents += payout.AmountCents
			resp.Window.Count++
		case !at.Before(previousStart):
			resp.Window.PreviousCents += payout.AmountCents
		}
	}

	if resp.Window.PreviousCents > 0 {
		pct := float64(resp.Window.TotalCents-resp.Window.PreviousCents) / float64(resp.Window.PreviousCents) * 100
		resp.Window.ChangePct = &pct
	}

	var cash, credits int64
	var count int
	for day := windowStart; !day.After(today); day = day.AddDate(0, 0, 1) {
		key := day.Format(time.DateOnly)
		cash += perDayCash[key]
		credits += perDayCredits[key]
		count += perDayCount[key]
		resp.Points = append(resp.Points, point{Date: key, CashCents: cash, CreditsCents: credits, Count: count})
	}

	return resp
}
