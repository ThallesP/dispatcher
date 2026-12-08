package analytics

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"dispatcher/actions"
)

const maxPayoutSeries = 5

type metricChange struct {
	Current   float64  `json:"current"`
	Previous  *float64 `json:"previous"`
	ChangePct *float64 `json:"changePct"`
}

type snapshotTotals struct {
	TotalPayout    float64
	Projects       float64
	RecentProjects float64
	ActiveProjects float64
}

func windowDays(r *web.Request) int {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil || days < 1 || days > 365 {
		return 30
	}

	return days
}

type payoutSeriesEntry struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type payoutSeriesPoint struct {
	SampledAt time.Time          `json:"sampledAt"`
	Values    map[string]float64 `json:"values"`
}

type payoutSeriesResponse struct {
	Series []payoutSeriesEntry `json:"series"`
	Points []payoutSeriesPoint `json:"points"`
}

type payoutSampleRow struct {
	SampledAt   time.Time
	TemplateID  string
	Name        string
	TotalPayout float64
}

func PayoutSeries(r *web.Request) *web.Response {
	since := date.Now(r).UTC().AddDate(0, 0, -windowDays(r))
	rows, err := db.Select[payoutSampleRow](r, `
		SELECT sampled_at, template_id, name, total_earnings AS total_payout
		FROM template_snapshots
		WHERE sampled_at >= ? AND total_earnings IS NOT NULL
		ORDER BY sampled_at`, since)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(buildPayoutSeries(rows))
}

func buildPayoutSeries(rows []payoutSampleRow) payoutSeriesResponse {
	resp := payoutSeriesResponse{Series: []payoutSeriesEntry{}, Points: []payoutSeriesPoint{}}
	if len(rows) == 0 {
		return resp
	}

	peak := map[string]float64{}
	names := map[string]string{}
	ranked := []string{}
	for _, row := range rows {
		if _, seen := peak[row.TemplateID]; !seen {
			ranked = append(ranked, row.TemplateID)
			names[row.TemplateID] = row.Name
		}
		peak[row.TemplateID] = max(peak[row.TemplateID], row.TotalPayout)
	}
	slices.SortStableFunc(ranked, func(a, b string) int {
		switch {
		case peak[a] > peak[b]:
			return -1
		case peak[a] < peak[b]:
			return 1
		default:
			return 0
		}
	})

	topKeys := map[string]bool{}
	for _, id := range ranked[:min(len(ranked), maxPayoutSeries)] {
		topKeys[id] = true
		resp.Series = append(resp.Series, payoutSeriesEntry{Key: id, Name: names[id]})
	}
	if len(ranked) > maxPayoutSeries {
		resp.Series = append(resp.Series, payoutSeriesEntry{Key: "other", Name: "Other"})
	}

	for _, row := range rows {
		n := len(resp.Points)
		if n == 0 || !resp.Points[n-1].SampledAt.Equal(row.SampledAt) {
			values := make(map[string]float64, len(resp.Series))
			for _, series := range resp.Series {
				values[series.Key] = 0
			}
			resp.Points = append(resp.Points, payoutSeriesPoint{SampledAt: row.SampledAt, Values: values})
			n++
		}

		key := "other"
		if topKeys[row.TemplateID] {
			key = row.TemplateID
		}
		resp.Points[n-1].Values[key] += row.TotalPayout
	}

	return resp
}

type summaryResponse struct {
	SampledAt      time.Time    `json:"sampledAt"`
	ComparedTo     *time.Time   `json:"comparedTo"`
	TotalPayout    metricChange `json:"totalPayout"`
	Projects       metricChange `json:"projects"`
	RecentProjects metricChange `json:"recentProjects"`
	ActiveProjects metricChange `json:"activeProjects"`
}

func Summary(r *web.Request) *web.Response {
	latest, previous, err := comparisonTimestamps(r)
	if err != nil {
		return web.Fail(err)
	}
	if latest == nil {
		return web.JSON(nil)
	}

	current, err := totalsAt(r, *latest)
	if err != nil {
		return web.Fail(err)
	}
	var prev *snapshotTotals
	if previous != nil {
		totals, err := totalsAt(r, *previous)
		if err != nil {
			return web.Fail(err)
		}
		prev = &totals
	}

	return web.JSON(summaryResponse{
		SampledAt:      *latest,
		ComparedTo:     previous,
		TotalPayout:    changeOf(current.TotalPayout, prev, func(t snapshotTotals) float64 { return t.TotalPayout }),
		Projects:       changeOf(current.Projects, prev, func(t snapshotTotals) float64 { return t.Projects }),
		RecentProjects: changeOf(current.RecentProjects, prev, func(t snapshotTotals) float64 { return t.RecentProjects }),
		ActiveProjects: changeOf(current.ActiveProjects, prev, func(t snapshotTotals) float64 { return t.ActiveProjects }),
	})
}

type templateAnalytics struct {
	TemplateID      string   `json:"templateId"`
	Name            string   `json:"name"`
	Code            string   `json:"code"`
	Status          string   `json:"status"`
	Health          *float64 `json:"health"`
	SupportSolved   *float64 `json:"supportSolved"`
	SupportCsat     *float64 `json:"supportCsat"`
	SupportHealth   *float64 `json:"supportHealth"`
	Projects        int64    `json:"projects"`
	RecentProjects  int64    `json:"recentProjects"`
	ActiveProjects  int64    `json:"activeProjects"`
	TotalPayout     float64  `json:"totalPayout"`
	PayoutPrevious  *float64 `json:"payoutPrevious"`
	PayoutChangePct *float64 `json:"payoutChangePct" db:"-"`
}

type templatesResponse struct {
	SampledAt  time.Time           `json:"sampledAt"`
	ComparedTo *time.Time          `json:"comparedTo"`
	Templates  []templateAnalytics `json:"templates"`
}

func Templates(r *web.Request) *web.Response {
	latest, previous, err := comparisonTimestamps(r)
	if err != nil {
		return web.Fail(err)
	}
	if latest == nil {
		return web.JSON(nil)
	}

	joinAt := time.Time{}
	if previous != nil {
		joinAt = *previous
	}
	templates, err := db.Select[templateAnalytics](r, `
		SELECT cur.template_id, cur.name, cur.code, cur.status, cur.template_health AS health,
		       cur.support_solved, cur.support_csat, cur.support_health,
		       COALESCE(cur.total_deployments, 0) AS projects,
		       COALESCE(cur.deployments_last90_days, 0) AS recent_projects,
		       COALESCE(cur.active_deployments, 0) AS active_projects,
		       COALESCE(cur.total_earnings, 0) AS total_payout,
		       prev.total_earnings AS payout_previous
		FROM template_snapshots cur
		LEFT JOIN template_snapshots prev
		  ON prev.template_id = cur.template_id AND prev.sampled_at = ?
		WHERE cur.sampled_at = ?
		ORDER BY cur.total_earnings DESC NULLS LAST, cur.name`, joinAt, *latest)
	if err != nil {
		return web.Fail(err)
	}

	for i := range templates {
		templates[i].PayoutChangePct = pctChange(templates[i].TotalPayout, templates[i].PayoutPrevious)
	}

	return web.JSON(templatesResponse{SampledAt: *latest, ComparedTo: previous, Templates: templates})
}

type templateRef struct {
	TemplateID string `json:"templateId"`
	Name       string `json:"name"`
	Code       string `json:"code"`
	Status     string `json:"status"`
}

func ResolveTemplate(ctx context.Context, ref string) (templateRef, bool, error) {
	byID, ok, err := latestTemplate(ctx, "template_id", ref)
	if err != nil || ok {
		return byID, ok, err
	}
	byCode, ok, err := latestTemplate(ctx, "code", ref)
	if err != nil || !ok {
		return templateRef{}, false, err
	}

	return latestTemplate(ctx, "template_id", byCode.TemplateID)
}

func latestTemplate(ctx context.Context, column, value string) (templateRef, bool, error) {
	template, err := db.SelectOne[templateRef](ctx, `
		SELECT template_id, name, code, status FROM template_snapshots
		WHERE `+column+` = ? AND `+column+` <> ''
		ORDER BY sampled_at DESC, id DESC
		LIMIT 1`, value)
	if db.IsNotFound(err) {
		return templateRef{}, false, nil
	}

	return template, err == nil, err
}

type projectPoint struct {
	SampledAt      time.Time `json:"sampledAt"`
	Projects       int64     `json:"projects"`
	RecentProjects int64     `json:"recentProjects"`
	ActiveProjects int64     `json:"activeProjects"`
}

type projectChanges struct {
	Projects       metricChange `json:"projects"`
	RecentProjects metricChange `json:"recentProjects"`
	ActiveProjects metricChange `json:"activeProjects"`
}

type templateProjectsResponse struct {
	templateRef
	Days   int             `json:"days"`
	Change *projectChanges `json:"change"`
	Points []projectPoint  `json:"points"`
}

func TemplateProjects(r *web.Request) *web.Response {
	days := windowDays(r)
	template, ok, err := ResolveTemplate(r, r.PathValue("template"))
	if err != nil {
		return web.Fail(err)
	}
	if !ok {
		return web.Abortf(http.StatusNotFound, "template not found")
	}

	points, err := db.Select[projectPoint](r, `
		SELECT sampled_at,
		       total_deployments AS projects,
		       deployments_last90_days AS recent_projects,
		       active_deployments AS active_projects
		FROM template_snapshots
		WHERE template_id = ? AND sampled_at >= ? AND total_deployments IS NOT NULL
		ORDER BY sampled_at`, template.TemplateID, date.Now(r).UTC().AddDate(0, 0, -days))
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(templateProjectsResponse{
		templateRef: template,
		Days:        days,
		Change:      buildProjectChanges(points),
		Points:      points,
	})
}

func buildProjectChanges(points []projectPoint) *projectChanges {
	if len(points) == 0 {
		return nil
	}

	totals := func(p projectPoint) snapshotTotals {
		return snapshotTotals{
			Projects:       float64(p.Projects),
			RecentProjects: float64(p.RecentProjects),
			ActiveProjects: float64(p.ActiveProjects),
		}
	}
	current := totals(points[len(points)-1])
	var first *snapshotTotals
	if len(points) > 1 {
		t := totals(points[0])
		first = &t
	}

	return &projectChanges{
		Projects:       changeOf(current.Projects, first, func(t snapshotTotals) float64 { return t.Projects }),
		RecentProjects: changeOf(current.RecentProjects, first, func(t snapshotTotals) float64 { return t.RecentProjects }),
		ActiveProjects: changeOf(current.ActiveProjects, first, func(t snapshotTotals) float64 { return t.ActiveProjects }),
	}
}

func comparisonTimestamps(ctx context.Context) (latest, previous *time.Time, err error) {
	latest, err = db.SelectOne[*time.Time](ctx, "SELECT max(sampled_at) FROM template_snapshots WHERE total_earnings IS NOT NULL")
	if err != nil || latest == nil {
		return nil, nil, err
	}

	previous, err = db.SelectOne[*time.Time](ctx,
		"SELECT max(sampled_at) FROM template_snapshots WHERE total_earnings IS NOT NULL AND sampled_at <= ?", latest.AddDate(0, 0, -7))
	if err != nil || previous != nil {
		return latest, previous, err
	}

	previous, err = db.SelectOne[*time.Time](ctx,
		"SELECT min(sampled_at) FROM template_snapshots WHERE total_earnings IS NOT NULL AND sampled_at < ?", *latest)

	return latest, previous, err
}

func totalsAt(ctx context.Context, at time.Time) (snapshotTotals, error) {
	return db.SelectOne[snapshotTotals](ctx, `
		SELECT COALESCE(SUM(total_earnings), 0) AS total_payout,
		       COALESCE(SUM(total_deployments), 0) AS projects,
		       COALESCE(SUM(deployments_last90_days), 0) AS recent_projects,
		       COALESCE(SUM(active_deployments), 0) AS active_projects
		FROM template_snapshots
		WHERE sampled_at = ? AND total_earnings IS NOT NULL`, at)
}

func changeOf(current float64, prev *snapshotTotals, pick func(snapshotTotals) float64) metricChange {
	if prev == nil {
		return metricChange{Current: current}
	}

	value := pick(*prev)
	return metricChange{Current: current, Previous: &value, ChangePct: pctChange(current, &value)}
}

func pctChange(current float64, previous *float64) *float64 {
	if previous == nil || *previous == 0 {
		return nil
	}

	pct := (current - *previous) / *previous * 100
	return &pct
}

func Refresh(r *web.Request) *web.Response {
	if err := actions.CollectTemplateSnapshots(r); err != nil {
		return web.Abortf(http.StatusBadGateway, "%v", err)
	}
	if _, _, err := actions.SyncPayouts(r); err != nil {
		return web.Abortf(http.StatusBadGateway, "%v", err)
	}

	return web.JSON(map[string]string{"status": "ok"})
}
