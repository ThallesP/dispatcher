package actions

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"dispatcher/models"
	"dispatcher/notify"
	"dispatcher/railway"
	"dispatcher/services"
)

func CollectTemplateSnapshots(ctx context.Context) error {
	return cache.Lock("template-snapshots", 2*time.Minute).BlockRun(ctx, 2*time.Minute, collectTemplateSnapshots)
}

func collectTemplateSnapshots(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	token, err := WorkspaceToken(ctx)
	if err != nil {
		return err
	}
	railwayClient := services.From(ctx).Railway
	workspaceID, err := railwayClient.WorkspaceID(ctx, token)
	if err != nil {
		return err
	}
	templates, err := railwayClient.Templates(ctx, token, workspaceID)
	if err != nil {
		return err
	}
	if len(templates) == 0 {
		slog.InfoContext(ctx, "The workspace has no templates to snapshot.", "workspace", workspaceID)
		return nil
	}

	publishedIDs := []string{}
	for _, template := range templates {
		if template.IsPublished() {
			publishedIDs = append(publishedIDs, template.ID)
		}
	}
	metricsByTemplate, err := railwayClient.TemplateMetrics(ctx, token, publishedIDs)
	if err != nil {
		return fmt.Errorf("load template metrics: %w", err)
	}

	previous := make(map[string]models.TemplateSnapshot, len(templates))
	for _, template := range templates {
		snapshot, err := model.Query[models.TemplateSnapshot]().
			WhereEq("template_id", template.ID).
			OrderByDesc("sampled_at").
			OrderByDesc("id").
			First(ctx)
		if db.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		previous[template.ID] = snapshot
	}

	sampledAt := date.Now(ctx).UTC()
	snapshots := make([]models.TemplateSnapshot, 0, len(templates))
	for _, template := range templates {
		metrics, ok := metricsByTemplate[template.ID]
		snapshots = append(snapshots, TemplateSnapshotAt(sampledAt, template, metrics, ok))
	}
	if err := model.CreateMany(ctx, snapshots); err != nil {
		return err
	}

	for _, snapshot := range snapshots {
		prev, ok := previous[snapshot.TemplateID]
		if !ok || !notify.CrossedHealthThreshold(prev.TemplateHealth, snapshot.TemplateHealth) {
			continue
		}
		event := notify.HealthDropEvent(snapshot, *prev.TemplateHealth)
		laravel.Background(ctx, func(ctx context.Context) error {
			notify.All(ctx, event)
			return nil
		})
	}
	slog.InfoContext(ctx, "Stored template snapshots.", "templates", len(snapshots))

	return nil
}

func TemplateSnapshotAt(sampledAt time.Time, template railway.Template, metrics railway.TemplateMetrics, hasMetrics bool) models.TemplateSnapshot {
	snapshot := models.TemplateSnapshot{
		SampledAt:  sampledAt,
		TemplateID: template.ID,
		Name:       template.Name,
		Code:       template.Code,
		Status:     template.Status,
	}
	if !hasMetrics {
		return snapshot
	}

	snapshot.TotalDeployments = &metrics.TotalDeployments
	snapshot.ActiveDeployments = &metrics.ActiveDeployments
	snapshot.DeploymentsLast90Days = &metrics.DeploymentsLast90Days
	snapshot.TotalEarnings = &metrics.TotalEarnings
	snapshot.EarningsLast90Days = &metrics.EarningsLast90Days
	snapshot.EarningsLast30Days = &metrics.EarningsLast30Days
	snapshot.TemplateHealth = &metrics.TemplateHealth
	snapshot.SupportHealth = &metrics.SupportHealth
	snapshot.EligibleForSupportBonus = &metrics.EligibleForSupportBonus

	snapshot.Health = snapshot.TemplateHealth
	snapshot.Projects = metrics.TotalDeployments
	snapshot.RecentProjects = metrics.DeploymentsLast90Days
	snapshot.ActiveProjects = metrics.ActiveDeployments
	snapshot.TotalPayout = metrics.TotalEarnings

	return snapshot
}
