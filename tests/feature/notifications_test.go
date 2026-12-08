package feature_test

import (
	"strconv"
	"testing"

	"go.laravel.com/db"

	"dispatcher/notify"
)

func TestNotificationTargetsKeepTheirHeadersThroughCreateUpdateAndDelete(t *testing.T) {
	client, user := signedIn(t)
	ntfy := notify.Presets["ntfy"]
	target := map[string]any{
		"name": "  Phone  ", "kind": "ntfy", "url": " https://ntfy.sh/dispatcher ",
		"headers": ntfy.Headers, "bodyTemplate": ntfy.BodyTemplate,
		"enabled": true, "onPayout": true,
	}

	created := user.PostJSON("/api/notify/targets", target).AssertCreated().
		AssertJSONPath("name", "Phone").
		AssertJSONPath("url", "https://ntfy.sh/dispatcher").
		AssertJSONPath("headers.X-Priority", ntfy.Headers["X-Priority"]).
		JSON[struct {
		ID int64 `json:"id"`
	}]()
	client.AssertDatabaseHas("notification_targets", db.Values{"id": created.ID, "name": "Phone"})

	target["headers"] = map[string]string{}
	target["bodyTemplate"] = `{"text": {{json .Message}}}`
	path := "/api/notify/targets/" + strconv.FormatInt(created.ID, 10)
	user.PutJSON(path, target).AssertOK().AssertJSONPath("headers", map[string]any{})
	user.Get("/api/notify/targets").AssertOK().AssertJSONCount("", 1).AssertJSONPath("0.bodyTemplate", `{"text": {{json .Message}}}`)

	target["bodyTemplate"] = `{"text": {{.Message}}}`
	user.PutJSON(path, target).AssertBadRequest().AssertJSONPath("error", "body template renders invalid JSON for payout")

	user.DeleteJSON(path).AssertOK().AssertJSONPath("ok", true)
	user.DeleteJSON(path).AssertNotFound()
	user.DeleteJSON("/api/notify/targets/abc").AssertBadRequest()
}
