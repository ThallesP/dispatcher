package notify

type Preset struct {
	Headers      map[string]string `json:"headers"`
	BodyTemplate string            `json:"bodyTemplate"`
}

var Presets = map[string]Preset{
	"discord": {
		Headers: map[string]string{},
		BodyTemplate: `{
  "embeds": [
    {
      "title": {{json .Title}},
      "color": {{if eq .Event "payout"}}5763719{{else if eq .Event "health_drop"}}15548997{{else if .Data.Positive}}5763719{{else}}15548997{{end}},
      "fields": [{{if eq .Event "payout"}}
        { "name": "Amount", "value": {{json .Data.Amount}}, "inline": true },
        { "name": "Account", "value": {{json .Data.AccountID}}, "inline": true }{{else if eq .Event "health_drop"}}
        { "name": "Template", "value": {{json .Data.TemplateName}}, "inline": true },
        { "name": "Health", "value": "{{printf "%.0f" .Data.Previous}}% → {{printf "%.0f" .Data.Current}}%", "inline": true },
        { "name": "Threshold", "value": "{{printf "%.0f" .Data.Threshold}}%", "inline": true }{{else}}
        { "name": "Net new projects", "value": "{{printf "%+d" .Data.TotalNetNewProjects}}", "inline": true },
        { "name": "Payout", "value": {{json .Data.TotalPayoutDeltaUSD}}, "inline": true }{{range .Data.Templates}},
        { "name": {{json .Name}}, "value": "{{printf "%+d" .NetNewProjects}} projects · {{.PayoutDeltaUSD}}{{if .Health}} · {{.Health}}% health{{end}}" }{{end}}{{end}}
      ],
      "timestamp": {{json .OccurredAt}}
    }
  ]
}`,
	},
	"slack": {
		Headers: map[string]string{},
		BodyTemplate: `{
  "attachments": [
    {
      "color": "{{if eq .Event "payout"}}good{{else if eq .Event "health_drop"}}danger{{else if .Data.Positive}}good{{else}}danger{{end}}",
      "title": {{json .Title}},
      "fallback": {{json .Title}},
      "fields": [{{if eq .Event "payout"}}
        { "title": "Amount", "value": {{json .Data.Amount}}, "short": true },
        { "title": "Account", "value": {{json .Data.AccountID}}, "short": true }{{else if eq .Event "health_drop"}}
        { "title": "Template", "value": {{json .Data.TemplateName}}, "short": true },
        { "title": "Health", "value": "{{printf "%.0f" .Data.Previous}}% → {{printf "%.0f" .Data.Current}}%", "short": true }{{else}}
        { "title": "Net new projects", "value": "{{printf "%+d" .Data.TotalNetNewProjects}}", "short": true },
        { "title": "Payout", "value": {{json .Data.TotalPayoutDeltaUSD}}, "short": true }{{range .Data.Templates}},
        { "title": {{json .Name}}, "value": "{{printf "%+d" .NetNewProjects}} projects · {{.PayoutDeltaUSD}}{{if .Health}} · {{.Health}}% health{{end}}" }{{end}}{{end}}
      ]
    }
  ]
}`,
	},
	"ntfy": {
		Headers: map[string]string{
			"X-Title":      "{{.Title}}",
			"X-Tags":       `{{if eq .Event "payout"}}moneybag{{else if eq .Event "health_drop"}}rotating_light{{else if .Data.Positive}}chart_with_upwards_trend{{else}}chart_with_downwards_trend{{end}}`,
			"X-Priority":   `{{if eq .Event "health_drop"}}4{{else}}3{{end}}`,
			"Content-Type": "text/plain",
		},
		BodyTemplate: "{{.Message}}",
	},
	"custom": {
		Headers:      map[string]string{},
		BodyTemplate: "",
	},
}
