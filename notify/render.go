package notify

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"text/template"

	"dispatcher/models"
)

const maxTemplateBytes = 8 * 1024

var templateFuncs = template.FuncMap{
	"json": func(v any) (string, error) {
		b, err := json.Marshal(v)
		return string(b), err
	},
}

func Render(target models.NotificationTarget, ev Event) ([]byte, http.Header, error) {
	body, err := renderTemplate("body", target.BodyTemplate, ev)
	if err != nil {
		return nil, nil, fmt.Errorf("body template: %w", err)
	}

	headers := make(http.Header, len(target.Headers.V)+1)
	seen := map[string]bool{}
	for name, source := range target.Headers.V {
		if strings.ContainsAny(name, "\r\n") {
			return nil, nil, errors.New("header name contains a newline")
		}
		canonical := http.CanonicalHeaderKey(name)
		lower := strings.ToLower(canonical)
		if seen[lower] {
			return nil, nil, fmt.Errorf("duplicate header %q", canonical)
		}
		seen[lower] = true
		if isProhibitedHeader(lower) {
			return nil, nil, fmt.Errorf("header %q is not allowed", canonical)
		}

		value, err := renderTemplate("header "+name, source, ev)
		if err != nil {
			return nil, nil, fmt.Errorf("header %q: %w", name, err)
		}
		if strings.ContainsAny(value, "\r\n") {
			return nil, nil, fmt.Errorf("header %q contains a newline", name)
		}
		headers.Set(canonical, value)
	}
	if headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", "application/json")
	}

	return []byte(body), headers, nil
}

func Validate(target models.NotificationTarget) error {
	if strings.TrimSpace(target.Name) == "" {
		return errors.New("name is required")
	}
	if _, ok := Presets[target.Kind]; !ok {
		return errors.New("kind must be discord, slack, ntfy, or custom")
	}
	parsedURL, err := url.Parse(target.URL)
	if err != nil || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") || parsedURL.Host == "" {
		return errors.New("url must be an http or https URL with a host")
	}
	if parsedURL.User != nil {
		return errors.New("url must not contain user credentials")
	}
	if len(target.BodyTemplate) > maxTemplateBytes {
		return fmt.Errorf("bodyTemplate must be at most %d bytes", maxTemplateBytes)
	}
	if target.BodyTemplate == "" {
		return errors.New("bodyTemplate is required")
	}
	if _, err := parseTemplate("body", target.BodyTemplate); err != nil {
		return fmt.Errorf("body template: %w", err)
	}

	for name, value := range target.Headers.V {
		if strings.ContainsAny(name, "\r\n") {
			return errors.New("header name contains a newline")
		}
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("header %q contains a newline", name)
		}
		if isProhibitedHeader(strings.ToLower(http.CanonicalHeaderKey(name))) {
			return fmt.Errorf("header %q is not allowed", name)
		}
		if _, err := parseTemplate("header "+name, value); err != nil {
			return fmt.Errorf("header %q: %w", name, err)
		}
	}

	for _, ev := range subscribedSampleEvents(target) {
		body, headers, err := Render(target, ev)
		if err != nil {
			return err
		}
		if isJSONContentType(headers.Get("Content-Type")) && !json.Valid(body) {
			return fmt.Errorf("body template renders invalid JSON for %s", ev.Event)
		}
	}

	return nil
}

func subscribedSampleEvents(target models.NotificationTarget) []Event {
	events := []Event{}
	if target.OnPayout {
		events = append(events, SampleEvent("payout"))
	}
	if target.OnHealthDrop {
		events = append(events, SampleEvent("health_drop"))
	}
	if target.OnWeeklySummary {
		events = append(events, SampleEvent("weekly_summary"))
	}

	return events
}

func renderTemplate(name, source string, ev Event) (string, error) {
	t, err := parseTemplate(name, source)
	if err != nil {
		return "", err
	}

	var rendered bytes.Buffer
	if err := t.Execute(&rendered, ev); err != nil {
		return "", err
	}

	return rendered.String(), nil
}

func parseTemplate(name, source string) (*template.Template, error) {
	return template.New(name).Funcs(templateFuncs).Option("missingkey=error").Parse(source)
}

func isProhibitedHeader(lower string) bool {
	switch lower {
	case "host", "content-length", "transfer-encoding", "connection":
		return true
	default:
		return false
	}
}

func isJSONContentType(value string) bool {
	mediaType, _, err := mime.ParseMediaType(value)
	return err == nil && strings.EqualFold(mediaType, "application/json")
}
