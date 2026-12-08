package feature_test

import (
	"testing"
	"time"

	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"dispatcher/actions"
	"dispatcher/models"
	"dispatcher/notify"
	"dispatcher/tests"
)

func signedIn(t *testing.T) (*laraveltest.Client, *laraveltest.Client) {
	t.Helper()
	client := tests.New(t)
	httpclienttest.New(client).Respond(tests.GraphQLURL, tests.RailwayUser).PreventStrayRequests()

	return client, tests.SignIn(t, client)
}

func create[T any](t *testing.T, client *laraveltest.Client, rows ...T) {
	t.Helper()
	if err := model.CreateMany(client.Context(), rows); err != nil {
		t.Fatal(err)
	}
}

func TestAnalyticsTotalsUseAuthoritativeTemplateMetrics(t *testing.T) {
	client, user := signedIn(t)
	at := time.Date(2026, time.August, 30, 12, 0, 0, 0, time.UTC)
	create(t, client,
		models.TemplateSnapshot{
			SampledAt: at, TemplateID: "current", TotalDeployments: new(int64(20)),
			ActiveDeployments: new(int64(8)), DeploymentsLast90Days: new(int64(5)), TotalEarnings: new(125.50),
		},
		models.TemplateSnapshot{SampledAt: at, TemplateID: "legacy", Projects: 999, ActiveProjects: 999, RecentProjects: 999, TotalPayout: 999},
	)

	user.Get("/api/analytics/summary").AssertOK().
		AssertJSONPath("totalPayout.current", 125.5).
		AssertJSONPath("projects.current", 20.0).
		AssertJSONPath("activeProjects.current", 8.0).
		AssertJSONPath("recentProjects.current", 5.0)
	user.Get("/api/analytics/templates").AssertOK().
		AssertJSONCount("templates", 2).
		AssertJSONPath("templates.0.templateId", "current").
		AssertJSONPath("templates.1.projects", 0.0)
}

func TestTemplateProjectsChartsOneTemplateFromAuthoritativeMetrics(t *testing.T) {
	client, user := signedIn(t)
	now := client.Now().UTC().Truncate(time.Hour)
	day := 24 * time.Hour
	sample := func(id, code string, at time.Time, total, recent, active int64) models.TemplateSnapshot {
		return models.TemplateSnapshot{
			SampledAt: at, TemplateID: id, Name: "Template " + id, Code: code, Status: "PUBLISHED",
			TotalDeployments: new(total), DeploymentsLast90Days: new(recent), ActiveDeployments: new(active), TotalEarnings: new(1.0),
		}
	}
	create(t, client,
		sample("tpl-a", "old-code", now.Add(-40*day), 1, 1, 1),
		sample("tpl-a", "old-code", now.Add(-20*day), 100, 40, 20),
		models.TemplateSnapshot{SampledAt: now.Add(-10 * day), TemplateID: "tpl-a", Code: "old-code", Projects: 999, ActiveProjects: 999},
		sample("tpl-a", "new-code", now.Add(-1*day), 150, 30, 25),
		sample("tpl-b", "other", now.Add(-1*day), 7, 7, 7),
	)

	user.Get("/api/analytics/templates/old-code/projects").AssertOK().
		AssertJSONPath("templateId", "tpl-a").
		AssertJSONPath("code", "new-code").
		AssertJSONPath("days", 30.0).
		AssertJSONCount("points", 2).
		AssertJSONPath("points.0.projects", 100.0).
		AssertJSONPath("points.1.projects", 150.0).
		AssertJSONPath("change.projects.current", 150.0).
		AssertJSONPath("change.projects.previous", 100.0).
		AssertJSONPath("change.projects.changePct", 50.0).
		AssertJSONPath("change.recentProjects.current", 30.0).
		AssertJSONPath("change.recentProjects.changePct", -25.0)
	user.Get("/api/analytics/templates/tpl-a/projects?days=90").AssertOK().AssertJSONPath("points.0.projects", 1.0)
	user.Get("/api/analytics/templates/missing/projects").AssertNotFound().AssertJSONPath("error", "template not found")
}

func TestRawSnapshotsFiltersNewestFirstAndFlagsTruncation(t *testing.T) {
	client, user := signedIn(t)
	base := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
	rows := []models.TemplateSnapshot{}
	for i := range 5 {
		at := base.Add(time.Duration(i) * time.Hour)
		rows = append(rows,
			models.TemplateSnapshot{SampledAt: at, TemplateID: "tpl-a", Code: "alpha", TemplateHealth: new(float64(90 + i))},
			models.TemplateSnapshot{SampledAt: at, TemplateID: "tpl-b", Code: "beta"},
		)
	}
	create(t, client, rows...)

	user.Get("/api/raw/snapshots?template=alpha&limit=3").AssertOK().
		AssertJSONPath("count", 3.0).
		AssertJSONPath("truncated", true).
		AssertJSONPath("rows.0.templateHealth", 94.0).
		AssertJSONPath("rows.2.templateHealth", 92.0)
	user.Get("/api/raw/snapshots?since=2026-09-01T03:00:00Z").AssertOK().
		AssertJSONPath("count", 4.0).
		AssertJSONPath("truncated", false)
	user.Get("/api/raw/snapshots?template=nope").AssertNotFound()
	user.Get("/api/raw/snapshots?limit=abc").AssertBadRequest().AssertJSONPath("error", "limit must be between 1 and 10000")
}

func TestRawPayoutsReturnsEveryStoredPayout(t *testing.T) {
	client, user := signedIn(t)
	base := time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	payouts := []models.Payout{}
	for i := range 12 {
		payouts = append(payouts, models.Payout{
			ID: "wd-" + string(rune('a'+i)), CreatedAt: base.AddDate(0, 0, i*7),
			AmountCents: int64(10000 + i), Status: "COMPLETED", Kind: "cash",
		})
	}
	create(t, client, payouts...)

	user.Get("/api/raw/payouts").AssertOK().
		AssertJSONPath("count", 12.0).
		AssertJSONPath("truncated", false).
		AssertJSONPath("rows.0.id", "wd-l")
}

func TestLoadWeeklySummary(t *testing.T) {
	client := tests.New(t)
	now := time.Date(2026, time.July, 18, 9, 0, 0, 0, time.UTC)
	create(t, client,
		models.TemplateSnapshot{SampledAt: now.AddDate(0, 0, -8), TemplateID: "a", Name: "Alpha", TotalDeployments: new(int64(2)), TotalEarnings: new(4.0)},
		models.TemplateSnapshot{SampledAt: now.AddDate(0, 0, -7).Add(-time.Hour), TemplateID: "a", Name: "Alpha", TotalDeployments: new(int64(3)), TotalEarnings: new(5.0)},
		models.TemplateSnapshot{SampledAt: now.Add(-time.Hour), TemplateID: "a", Name: "Alpha", TotalDeployments: new(int64(8)), TotalEarnings: new(12.0)},
	)

	event, ok, err := notify.WeeklySummary(client.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected a weekly event")
	}
	data, ok := event.Data.(notify.WeeklySummaryData)
	if !ok {
		t.Fatalf("event data has type %T", event.Data)
	}
	if len(data.Templates) != 1 || data.TotalNetNewProjects != 5 || data.TotalPayoutDelta != 7 {
		t.Fatalf("weekly data = %+v, want +5 projects and +7 payout", data)
	}
}

func TestAutoWithdrawRunsOnlyInTheMinutesItsScheduleNames(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	client.TravelTo(time.Date(2026, time.December, 8, 8, 0, 20, 0, time.UTC))

	due, err := actions.IsAutoWithdrawDue(ctx)
	if err != nil || due {
		t.Fatalf("due = %t, err = %v, want disabled auto-withdraw never due", due, err)
	}

	if err := actions.SaveAutoWithdrawSettings(ctx, models.AutoWithdrawSettings{Enabled: true, Schedule: "0 8 * * *", WithdrawalAccountID: "acct"}); err != nil {
		t.Fatal(err)
	}
	if due, err := actions.IsAutoWithdrawDue(ctx); err != nil || !due {
		t.Fatalf("due = %t, err = %v at 08:00", due, err)
	}
	client.TravelTo(time.Date(2026, time.December, 8, 8, 1, 0, 0, time.UTC))
	if due, err := actions.IsAutoWithdrawDue(ctx); err != nil || due {
		t.Fatalf("due = %t, err = %v at 08:01", due, err)
	}

	if err := actions.SaveAutoWithdrawSettings(ctx, models.AutoWithdrawSettings{Enabled: true, Schedule: "*/15 * * * *", WithdrawalAccountID: "acct"}); err != nil {
		t.Fatal(err)
	}
	client.TravelTo(time.Date(2026, time.December, 8, 13, 45, 59, 0, time.UTC))
	if due, err := actions.IsAutoWithdrawDue(ctx); err != nil || !due {
		t.Fatalf("due = %t, err = %v at 13:45 after a schedule change", due, err)
	}
}
