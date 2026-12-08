package notify

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"go.laravel.com/db"

	"dispatcher/models"
)

func WeeklySummary(ctx context.Context, now time.Time) (Event, bool, error) {
	from := now.AddDate(0, 0, -7)
	snapshots, err := db.Select[models.TemplateSnapshot](ctx, `
		SELECT * FROM template_snapshots
		WHERE total_earnings IS NOT NULL AND sampled_at >= ? AND sampled_at <= ?
		UNION ALL
		SELECT * FROM template_snapshots
		WHERE id IN (
			SELECT (
				SELECT baseline.id FROM template_snapshots baseline
				WHERE baseline.template_id = templates.template_id
				  AND baseline.total_earnings IS NOT NULL
				  AND baseline.sampled_at < ?
				ORDER BY baseline.sampled_at DESC, baseline.id DESC
				LIMIT 1)
			FROM (SELECT DISTINCT template_id FROM template_snapshots) templates)
		ORDER BY sampled_at, id`, from, now, from)
	if err != nil {
		return Event{}, false, err
	}

	data, ok := AggregateWeek(snapshots, from, now)
	if !ok {
		return Event{}, false, nil
	}

	return WeeklySummaryEvent(data, now), true, nil
}

func AggregateWeek(snapshots []models.TemplateSnapshot, from, to time.Time) (WeeklySummaryData, bool) {
	byTemplate := map[string][]models.TemplateSnapshot{}
	for _, snapshot := range snapshots {
		if snapshot.SampledAt.After(to) || snapshot.TotalDeployments == nil || snapshot.TotalEarnings == nil {
			continue
		}
		byTemplate[snapshot.TemplateID] = append(byTemplate[snapshot.TemplateID], snapshot)
	}
	if len(byTemplate) == 0 {
		return WeeklySummaryData{}, false
	}

	data := WeeklySummaryData{From: from, To: to, Templates: []WeeklyTemplateSummary{}}
	for _, samples := range byTemplate {
		slices.SortStableFunc(samples, func(a, b models.TemplateSnapshot) int {
			return cmp.Or(a.SampledAt.Compare(b.SampledAt), cmp.Compare(a.ID, b.ID))
		})
		baseline, ok := weekBaseline(samples, from)
		if !ok {
			continue
		}

		current := samples[len(samples)-1]
		summary := WeeklyTemplateSummary{
			Name:           current.Name,
			NetNewProjects: *current.TotalDeployments - *baseline.TotalDeployments,
			PayoutDelta:    *current.TotalEarnings - *baseline.TotalEarnings,
			Health:         current.TemplateHealth,
		}
		data.Templates = append(data.Templates, summary)
		data.TotalNetNewProjects += summary.NetNewProjects
		data.TotalPayoutDelta += summary.PayoutDelta
	}
	slices.SortFunc(data.Templates, func(a, b WeeklyTemplateSummary) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})

	return data, len(data.Templates) > 0
}

func weekBaseline(samples []models.TemplateSnapshot, from time.Time) (models.TemplateSnapshot, bool) {
	baseline, found := models.TemplateSnapshot{}, false
	for _, sample := range samples {
		if !sample.SampledAt.After(from) {
			baseline, found = sample, true
		}
	}
	if found {
		return baseline, true
	}

	for _, sample := range samples {
		if !sample.SampledAt.Before(from) {
			return sample, true
		}
	}

	return models.TemplateSnapshot{}, false
}
