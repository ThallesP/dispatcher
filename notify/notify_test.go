package notify_test

import (
	"testing"
	"time"

	"go.laravel.com/db"

	"dispatcher/models"
	"dispatcher/notify"
)

func testNotificationTarget(t *testing.T, body string, headers map[string]string) models.NotificationTarget {
	t.Helper()
	return models.NotificationTarget{
		Name:            "Test target",
		Kind:            "custom",
		URL:             "https://example.com/webhook",
		Headers:         db.NewJSON(headers),
		BodyTemplate:    body,
		OnPayout:        true,
		OnHealthDrop:    true,
		OnWeeklySummary: true,
	}
}

func TestValidateNotificationPreset(t *testing.T) {
	for kind, preset := range notify.Presets {
		if kind == "custom" {
			continue
		}
		target := testNotificationTarget(t, preset.BodyTemplate, preset.Headers)
		target.Kind = kind
		if err := notify.Validate(target); err != nil {
			t.Errorf("%s preset did not validate: %v", kind, err)
		}
	}
}

func TestValidateNotificationRejectsMissingKey(t *testing.T) {
	target := testNotificationTarget(t, `{"content": {{json .Missing}}}`, map[string]string{"Content-Type": "application/json"})
	if err := notify.Validate(target); err == nil {
		t.Fatal("expected a missing template key to be rejected")
	}
}

func TestValidateNotificationRejectsInvalidJSON(t *testing.T) {
	target := testNotificationTarget(t, `{"content": {{.Message}}}`, map[string]string{"Content-Type": "application/json"})
	if err := notify.Validate(target); err == nil {
		t.Fatal("expected invalid rendered JSON to be rejected")
	}
}

func TestValidateNotificationRejectsHeaderNewline(t *testing.T) {
	target := testNotificationTarget(t, `{"ok": true}`, map[string]string{"X-Test": "hello\r\nInjected: yes"})
	if err := notify.Validate(target); err == nil {
		t.Fatal("expected CR/LF in a header value to be rejected")
	}
}

func TestCrossedHealthThreshold(t *testing.T) {
	value := func(v float64) *float64 { return &v }
	tests := []struct {
		name     string
		previous *float64
		current  *float64
		want     bool
	}{
		{name: "crosses", previous: value(95), current: value(89), want: true},
		{name: "starts at threshold", previous: value(90), current: value(80), want: true},
		{name: "stays healthy", previous: value(95), current: value(91)},
		{name: "already unhealthy", previous: value(89), current: value(70)},
		{name: "recovers", previous: value(80), current: value(95)},
		{name: "previous unknown", current: value(80)},
		{name: "current unknown", previous: value(95)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := notify.CrossedHealthThreshold(tt.previous, tt.current); got != tt.want {
				t.Fatalf("notify.CrossedHealthThreshold() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAggregateWeeklySnapshots(t *testing.T) {
	from := time.Date(2026, time.July, 11, 9, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 7)
	healthA := 96.0
	healthB := 88.0
	snapshots := []models.TemplateSnapshot{
		{ID: 1, SampledAt: from.Add(-48 * time.Hour), TemplateID: "a", Name: "Alpha", TotalDeployments: new(int64(5)), TotalEarnings: new(10.0)},
		{ID: 2, SampledAt: from.Add(-time.Hour), TemplateID: "a", Name: "Alpha", TotalDeployments: new(int64(7)), TotalEarnings: new(14.0)},
		{ID: 3, SampledAt: from.Add(72 * time.Hour), TemplateID: "a", Name: "Alpha", TotalDeployments: new(int64(10)), TotalEarnings: new(19.0)},
		{ID: 4, SampledAt: to, TemplateID: "a", Name: "Alpha", TemplateHealth: &healthA, TotalDeployments: new(int64(12)), TotalEarnings: new(22.5)},
		{ID: 5, SampledAt: from.Add(time.Hour), TemplateID: "b", Name: "Beta", TotalDeployments: new(int64(2)), TotalEarnings: new(3.0)},
		{ID: 6, SampledAt: to.Add(-time.Hour), TemplateID: "b", Name: "Beta", TemplateHealth: &healthB, TotalDeployments: new(int64(1)), TotalEarnings: new(5.5)},
		{ID: 7, SampledAt: to.Add(time.Hour), TemplateID: "a", Name: "Alpha", TotalDeployments: new(int64(999)), TotalEarnings: new(999.0)},
	}

	got, ok := notify.AggregateWeek(snapshots, from, to)
	if !ok {
		t.Fatal("expected a weekly summary")
	}
	if len(got.Templates) != 2 {
		t.Fatalf("templates = %d, want 2", len(got.Templates))
	}
	alpha, beta := got.Templates[0], got.Templates[1]
	if alpha.Name != "Alpha" || alpha.NetNewProjects != 5 || alpha.PayoutDelta != 8.5 {
		t.Errorf("alpha = %+v, want +5 projects and +8.5 payout", alpha)
	}
	if alpha.Health == nil || *alpha.Health != 96 {
		t.Errorf("alpha health = %v, want 96", alpha.Health)
	}
	if beta.Name != "Beta" || beta.NetNewProjects != -1 || beta.PayoutDelta != 2.5 {
		t.Errorf("beta = %+v, want -1 project and +2.5 payout", beta)
	}
	if got.TotalNetNewProjects != 4 || got.TotalPayoutDelta != 11 {
		t.Errorf("totals = %+v, want +4 projects and +11 payout", got)
	}
}

func TestAggregateWeeklySnapshotsEmpty(t *testing.T) {
	to := time.Now().UTC()
	if _, ok := notify.AggregateWeek(nil, to.AddDate(0, 0, -7), to); ok {
		t.Fatal("empty snapshots should not produce a summary")
	}
}
