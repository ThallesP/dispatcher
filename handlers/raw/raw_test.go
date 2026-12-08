package raw

import (
	"net/url"
	"testing"
	"time"
)

func TestParseRawQuery(t *testing.T) {
	now := time.Date(2026, time.October, 5, 12, 0, 0, 0, time.UTC)

	q, err := parseQuery(url.Values{}, now)
	if err != nil || q.Limit != defaultLimit || q.Since != nil || q.Until != nil {
		t.Fatalf("defaults = %+v, %v", q, err)
	}

	q, err = parseQuery(url.Values{"days": {"7"}, "until": {"2026-10-04"}, "limit": {"50"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !q.Since.Equal(now.AddDate(0, 0, -7)) || !q.Until.Equal(time.Date(2026, 10, 4, 0, 0, 0, 0, time.UTC)) || q.Limit != 50 {
		t.Fatalf("query = %+v", q)
	}

	q, err = parseQuery(url.Values{"since": {"2026-09-01T10:00:00-03:00"}}, now)
	if err != nil || !q.Since.Equal(time.Date(2026, 9, 1, 13, 0, 0, 0, time.UTC)) {
		t.Fatalf("RFC 3339 since = %+v, %v", q.Since, err)
	}

	for _, bad := range []url.Values{
		{"days": {"7"}, "since": {"2026-09-01"}},
		{"days": {"0"}},
		{"limit": {"0"}},
		{"limit": {"10001"}},
		{"since": {"yesterday"}},
		{"since": {"2026-10-02"}, "until": {"2026-10-01"}},
	} {
		if _, err := parseQuery(bad, now); err == nil {
			t.Errorf("parseQuery(%v) accepted invalid filters", bad)
		}
	}
}
