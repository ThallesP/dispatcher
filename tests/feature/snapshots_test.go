package feature_test

import (
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/model"

	"dispatcher/actions"
	"dispatcher/models"
	"dispatcher/notify"
	"dispatcher/railway"
	"dispatcher/tests"
)

var completeMetrics = railway.TemplateMetrics{
	TotalDeployments:        242,
	ActiveDeployments:       46,
	DeploymentsLast90Days:   11,
	TotalEarnings:           2411.65,
	EarningsLast90Days:      479.96,
	EarningsLast30Days:      172.78,
	TemplateHealth:          86,
	SupportHealth:           100,
	EligibleForSupportBonus: true,
}

func TestTemplateSnapshotPersistsCompleteMetrics(t *testing.T) {
	client := tests.New(t)
	snapshot := actions.TemplateSnapshotAt(
		time.Date(2026, time.August, 30, 12, 0, 0, 0, time.UTC),
		railway.Template{ID: "template-1", Name: "Template", Code: "template", Status: "PUBLISHED"},
		completeMetrics, true,
	)
	if err := model.Create(client.Context(), &snapshot); err != nil {
		t.Fatal(err)
	}

	got, err := model.Query[models.TemplateSnapshot]().WhereEq("template_id", "template-1").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if *got.TotalDeployments != 242 || *got.ActiveDeployments != 46 || *got.DeploymentsLast90Days != 11 {
		t.Errorf("deployment metrics were not persisted: %+v", got)
	}
	if *got.TotalEarnings != 2411.65 || *got.EarningsLast90Days != 479.96 || *got.EarningsLast30Days != 172.78 {
		t.Errorf("earnings metrics were not persisted: %+v", got)
	}
	if *got.TemplateHealth != 86 || *got.SupportHealth != 100 || !*got.EligibleForSupportBonus {
		t.Errorf("health metrics were not persisted: %+v", got)
	}
	if got.Projects != 242 || got.ActiveProjects != 46 || got.RecentProjects != 11 || got.TotalPayout != 2411.65 {
		t.Errorf("legacy compatibility fields were not mirrored: %+v", got)
	}
}

func TestTemplateSnapshotLeavesUnpublishedMetricsUnknown(t *testing.T) {
	got := actions.TemplateSnapshotAt(time.Now(), railway.Template{ID: "draft", Status: "UNPUBLISHED"}, railway.TemplateMetrics{}, false)
	if got.TotalDeployments != nil || got.TotalEarnings != nil || got.TemplateHealth != nil || got.EligibleForSupportBonus != nil {
		t.Fatalf("unpublished template received metrics: %+v", got)
	}
}

func TestCollectingSnapshotsStoresEveryTemplate(t *testing.T) {
	client := tests.New(t)
	httpclienttest.New(client).
		Respond("graphql/internal?q=templateMetrics", httpclienttest.JSON(map[string]any{
			"data": map[string]any{"templateMetrics": completeMetrics},
		})).
		Respond(tests.GraphQLURL, httpclienttest.AnswerFunc(func(req *httpclienttest.Request) httpclienttest.Answer {
			if strings.Contains(string(req.Body), "workspaceTemplates") {
				return httpclienttest.JSON(map[string]any{"data": map[string]any{"workspaceTemplates": map[string]any{"edges": []any{
					map[string]any{"node": map[string]any{"id": "live", "name": "Live", "code": "live", "status": "PUBLISHED"}},
					map[string]any{"node": map[string]any{"id": "draft", "name": "Draft", "code": "", "status": "UNPUBLISHED"}},
				}}}})
			}
			return httpclienttest.JSON(map[string]any{"data": map[string]any{"project": map[string]any{"workspaceId": "workspace-1"}}})
		})).
		PreventStrayRequests()
	tests.Credentials(t, client)

	if err := actions.CollectTemplateSnapshots(client.Context()); err != nil {
		t.Fatal(err)
	}

	client.AssertDatabaseCount("template_snapshots", 2)
	client.AssertDatabaseHas("template_snapshots", db.Values{"template_id": "live", "total_deployments": 242})
	client.AssertDatabaseHas("template_snapshots", db.Values{"template_id": "draft", "total_deployments": nil})
}

func TestHealthDropsReachOnlySubscribedTargets(t *testing.T) {
	client := tests.New(t)
	hooks := httpclienttest.New(client).Respond("hooks.example/*", httpclienttest.Status(204)).PreventStrayRequests()
	target := func(name string, onHealthDrop bool) models.NotificationTarget {
		return models.NotificationTarget{
			Name: name, Kind: "custom", URL: "https://hooks.example/" + name, Headers: db.NewJSON(map[string]string{}),
			BodyTemplate: `{"text": {{json .Message}}}`, Enabled: true, OnHealthDrop: onHealthDrop,
		}
	}
	create(t, client, target("subscribed", true), target("payouts-only", false))
	current := models.TemplateSnapshot{SampledAt: client.Now(), TemplateID: "live", Name: "Live", TemplateHealth: new(86.0)}

	notify.All(client.Context(), notify.HealthDropEvent(current, 95))

	hooks.AssertSentCount(1)
	hooks.AssertSent(func(req *httpclienttest.Request) bool {
		return strings.HasSuffix(req.URL, "/subscribed") && strings.Contains(string(req.Body), "Live health dropped from 95% to 86%")
	})
}
