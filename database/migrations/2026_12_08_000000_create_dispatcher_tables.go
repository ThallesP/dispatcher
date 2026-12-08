package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createDispatcherTables(ctx context.Context) error {
	err := schema.Create(ctx, "railway_credentials", func(table *schema.Blueprint) {
		table.ID()
		table.Text("client_id")
		table.Text("client_secret")
		table.Text("access_token")
		table.Text("refresh_token")
		table.Timestamp("token_expires_at")
		table.Timestamp("created_at")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "template_snapshots", func(table *schema.Blueprint) {
		table.ID()
		table.Timestamp("sampled_at")
		table.String("template_id")
		table.Text("name")
		table.String("code")
		table.String("status")
		table.BigInteger("total_deployments").Nullable()
		table.BigInteger("active_deployments").Nullable()
		table.BigInteger("deployments_last90_days").Nullable()
		table.Double("total_earnings").Nullable()
		table.Double("earnings_last90_days").Nullable()
		table.Double("earnings_last30_days").Nullable()
		table.Double("template_health").Nullable()
		table.Double("support_health").Nullable()
		table.Boolean("eligible_for_support_bonus").Nullable()
		table.Double("health").Nullable()
		table.Double("support_solved").Nullable()
		table.Double("support_csat").Nullable()
		table.BigInteger("projects")
		table.BigInteger("recent_projects")
		table.BigInteger("active_projects")
		table.Double("total_payout")

		table.Index("sampled_at")
		table.Index("template_id", "sampled_at", "total_earnings")
		table.Index("code", "sampled_at")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "payouts", func(table *schema.Blueprint) {
		table.String("id").Primary()
		table.Timestamp("created_at")
		table.BigInteger("amount_cents")
		table.String("status")
		table.String("kind")
		table.String("destination")
		table.String("account_id")
		table.Timestamp("synced_at")
	})
	if err != nil {
		return err
	}

	err = schema.Create(ctx, "auto_withdraw_settings", func(table *schema.Blueprint) {
		table.ID()
		table.Boolean("enabled")
		table.String("withdrawal_account_id")
		table.String("schedule")
		table.Timestamp("updated_at")
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "notification_targets", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("kind")
		table.Text("url")
		table.Text("headers_json")
		table.Text("body_template")
		table.Boolean("enabled")
		table.Boolean("on_payout")
		table.Boolean("on_health_drop")
		table.Boolean("on_weekly_summary")
		table.Timestamps()
	})
}
