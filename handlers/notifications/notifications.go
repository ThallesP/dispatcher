package notifications

import (
	"errors"
	"net/http"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"dispatcher/models"
	"dispatcher/notify"
)

type targetInput struct {
	Name            string            `json:"name"`
	Kind            string            `json:"kind"`
	URL             string            `json:"url"`
	Headers         map[string]string `json:"headers"`
	BodyTemplate    string            `json:"bodyTemplate"`
	Enabled         bool              `json:"enabled"`
	OnPayout        bool              `json:"onPayout"`
	OnHealthDrop    bool              `json:"onHealthDrop"`
	OnWeeklySummary bool              `json:"onWeeklySummary"`
	Event           string            `json:"event"`
}

func (in targetInput) apply(target *models.NotificationTarget) {
	headers := in.Headers
	if headers == nil {
		headers = map[string]string{}
	}

	target.Name = strings.TrimSpace(in.Name)
	target.Kind = in.Kind
	target.URL = strings.TrimSpace(in.URL)
	target.Headers = db.NewJSON(headers)
	target.BodyTemplate = in.BodyTemplate
	target.Enabled = in.Enabled
	target.OnPayout = in.OnPayout
	target.OnHealthDrop = in.OnHealthDrop
	target.OnWeeklySummary = in.OnWeeklySummary
}

func Index(r *web.Request) *web.Response {
	targets, err := model.Query[models.NotificationTarget]().OrderBy("created_at").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(targets)
}

func Store(r *web.Request) *web.Response {
	input, err := r.JSON[targetInput]()
	if err != nil {
		return web.Abortf(http.StatusBadRequest, "invalid request body")
	}

	target := models.NotificationTarget{}
	input.apply(&target)
	if err := notify.Validate(target); err != nil {
		return web.Abortf(http.StatusBadRequest, "%v", err)
	}
	if err := model.Create(r, &target); err != nil {
		return web.Fail(err)
	}

	return web.Created(target)
}

func Update(r *web.Request) *web.Response {
	target, response := find(r)
	if response != nil {
		return response
	}
	input, err := r.JSON[targetInput]()
	if err != nil {
		return web.Abortf(http.StatusBadRequest, "invalid request body")
	}

	input.apply(&target)
	if err := notify.Validate(target); err != nil {
		return web.Abortf(http.StatusBadRequest, "%v", err)
	}
	if err := model.Save(r, &target); err != nil {
		return web.Fail(err)
	}

	return web.JSON(target)
}

func Destroy(r *web.Request) *web.Response {
	target, response := find(r)
	if response != nil {
		return response
	}
	if err := model.Delete(r, &target); err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]bool{"ok": true})
}

func Test(r *web.Request) *web.Response {
	target, response := find(r)
	if response != nil {
		return response
	}
	input, err := r.JSON[struct {
		Event string `json:"event"`
	}]()
	if err != nil {
		return web.Abortf(http.StatusBadRequest, "invalid request body")
	}

	return sendTest(r, target, input.Event)
}

func TestDraft(r *web.Request) *web.Response {
	input, err := r.JSON[targetInput]()
	if err != nil {
		return web.Abortf(http.StatusBadRequest, "invalid request body")
	}

	target := models.NotificationTarget{}
	input.apply(&target)
	if err := notify.Validate(target); err != nil {
		return web.Abortf(http.StatusBadRequest, "%v", err)
	}

	return sendTest(r, target, input.Event)
}

func Presets(r *web.Request) *web.Response {
	return web.JSON(notify.Presets)
}

func find(r *web.Request) (models.NotificationTarget, *web.Response) {
	id, err := r.PathInt("id")
	if err != nil || id < 1 {
		return models.NotificationTarget{}, web.Abortf(http.StatusBadRequest, "invalid notification target id")
	}

	target, err := model.Find[models.NotificationTarget](r, id)
	if db.IsNotFound(err) {
		return models.NotificationTarget{}, web.Abortf(http.StatusNotFound, "notification target not found")
	}
	if err != nil {
		return models.NotificationTarget{}, web.Fail(err)
	}

	return target, nil
}

type testResponse struct {
	OK         bool   `json:"ok"`
	StatusCode int    `json:"statusCode"`
	Error      string `json:"error,omitempty"`
}

func sendTest(r *web.Request, target models.NotificationTarget, event string) *web.Response {
	if !notify.IsSubscribableEvent(event) {
		return web.Abortf(http.StatusBadRequest, "event must be payout, health_drop, or weekly_summary")
	}

	err := notify.Send(r, target, notify.SampleEvent(event))
	if err == nil {
		return web.JSON(testResponse{OK: true, StatusCode: http.StatusOK})
	}

	statusCode := 0
	if statusErr, ok := errors.AsType[*notify.StatusError](err); ok {
		statusCode = statusErr.StatusCode
	}

	return web.JSON(testResponse{StatusCode: statusCode, Error: err.Error()}).WithStatus(http.StatusBadGateway)
}
