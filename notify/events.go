package notify

import (
	"fmt"
	"strings"
	"time"

	"dispatcher/models"
)

const HealthDropThreshold = 90.0

type Event struct {
	Event      string    `json:"event"`
	Title      string    `json:"title"`
	Message    string    `json:"message"`
	OccurredAt time.Time `json:"occurredAt"`
	Data       any       `json:"data"`
}

type PayoutData struct {
	AmountCents int64  `json:"amountCents"`
	Amount      string `json:"amount"`
	AccountID   string `json:"accountId"`
}

type HealthDropData struct {
	TemplateID   string  `json:"templateId"`
	TemplateName string  `json:"templateName"`
	Previous     float64 `json:"previous"`
	Current      float64 `json:"current"`
	Threshold    float64 `json:"threshold"`
}

type WeeklyTemplateSummary struct {
	Name           string   `json:"name"`
	NetNewProjects int64    `json:"netNewProjects"`
	PayoutDelta    float64  `json:"payoutDelta"`
	PayoutDeltaUSD string   `json:"payoutDeltaUSD"`
	Health         *float64 `json:"health"`
}

type WeeklySummaryData struct {
	From                time.Time               `json:"from"`
	To                  time.Time               `json:"to"`
	Templates           []WeeklyTemplateSummary `json:"templates"`
	TotalPayoutDelta    float64                 `json:"totalPayoutDelta"`
	TotalPayoutDeltaUSD string                  `json:"totalPayoutDeltaUSD"`
	TotalNetNewProjects int64                   `json:"totalNetNewProjects"`
	Positive            bool                    `json:"positive"`
}

func PayoutEvent(amountCents int64, accountID string, occurredAt time.Time) Event {
	amount := fmt.Sprintf("$%.2f", float64(amountCents)/100)

	return Event{
		Event:      "payout",
		Title:      "Withdrawal requested",
		Message:    fmt.Sprintf("Requested a %s withdrawal from your Railway balance.", amount),
		OccurredAt: occurredAt,
		Data:       PayoutData{AmountCents: amountCents, Amount: amount, AccountID: accountID},
	}
}

func CrossedHealthThreshold(previous, current *float64) bool {
	return previous != nil && current != nil && *previous >= HealthDropThreshold && *current < HealthDropThreshold
}

func HealthDropEvent(current models.TemplateSnapshot, previous float64) Event {
	return Event{
		Event: "health_drop",
		Title: "Template health dropped",
		Message: fmt.Sprintf("%s health dropped from %.0f%% to %.0f%% (below %.0f%%).",
			current.Name, previous, *current.TemplateHealth, HealthDropThreshold),
		OccurredAt: current.SampledAt,
		Data: HealthDropData{
			TemplateID:   current.TemplateID,
			TemplateName: current.Name,
			Previous:     previous,
			Current:      *current.TemplateHealth,
			Threshold:    HealthDropThreshold,
		},
	}
}

func WeeklySummaryEvent(data WeeklySummaryData, occurredAt time.Time) Event {
	data.Positive = data.TotalPayoutDelta >= 0
	data.TotalPayoutDeltaUSD = signedUSD(data.TotalPayoutDelta)
	for i := range data.Templates {
		data.Templates[i].PayoutDeltaUSD = signedUSD(data.Templates[i].PayoutDelta)
	}

	var message strings.Builder
	message.WriteString("Weekly template summary")
	fmt.Fprintf(&message, "\n%+d net new projects · %s payout", data.TotalNetNewProjects, data.TotalPayoutDeltaUSD)
	for _, item := range data.Templates {
		fmt.Fprintf(&message, "\n%s: %+d projects · %s payout", item.Name, item.NetNewProjects, item.PayoutDeltaUSD)
	}

	return Event{
		Event:      "weekly_summary",
		Title:      "Weekly template summary",
		Message:    message.String(),
		OccurredAt: occurredAt,
		Data:       data,
	}
}

func signedUSD(amount float64) string {
	if amount < 0 {
		return fmt.Sprintf("-$%.2f", -amount)
	}

	return fmt.Sprintf("+$%.2f", amount)
}

func SampleEvent(event string) Event {
	at := time.Date(2026, time.July, 18, 9, 0, 0, 0, time.UTC)
	switch event {
	case "payout":
		return PayoutEvent(12345, "account_example", at)
	case "health_drop":
		return Event{
			Event:      event,
			Title:      "Template health dropped",
			Message:    "Example template health dropped from 96% to 87% (below 90%).",
			OccurredAt: at,
			Data: HealthDropData{
				TemplateID:   "template_example",
				TemplateName: "Example template",
				Previous:     96,
				Current:      87,
				Threshold:    HealthDropThreshold,
			},
		}
	case "weekly_summary":
		health := 98.0
		return WeeklySummaryEvent(WeeklySummaryData{
			From: at.AddDate(0, 0, -7),
			To:   at,
			Templates: []WeeklyTemplateSummary{{
				Name:           "Example template",
				NetNewProjects: 12,
				PayoutDelta:    45.67,
				Health:         &health,
			}},
			TotalPayoutDelta:    45.67,
			TotalNetNewProjects: 12,
		}, at)
	default:
		return Event{
			Event:      "test",
			Title:      "Test notification",
			Message:    "Your Dispatcher notification target is working.",
			OccurredAt: at,
			Data:       struct{}{},
		}
	}
}

func IsSubscribableEvent(event string) bool {
	return event == "payout" || event == "health_drop" || event == "weekly_summary"
}
