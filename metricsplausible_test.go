package metricsplausible_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	settings "github.com/jeffersongoncalves/laravel-go-settings"

	p "github.com/jeffersongoncalves/laravel-go-metrics-plausible"
)

func newApp(t *testing.T) (*laraveltest.Client, *httpclienttest.Fake) {
	t.Helper()
	client := laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{settings.New(), p.New()},
	}, laraveltest.Env(map[string]string{
		"DATABASE_URL":      "sqlite::memory:",
		"PLAUSIBLE_API_KEY": "env-key",
	}), laraveltest.RefreshDatabase)
	return client, httpclienttest.New(client)
}

func plausible() *p.Plausible {
	return p.WithSettings(p.Settings{APIKey: "key", SiteID: "example.com", BaseURL: "https://plausible.io"})
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBuildsTheQueryBody(t *testing.T) {
	body, err := p.NewQuery().
		Metrics(p.MetricVisitors, p.MetricBounceRate).
		Between("2026-01-01", "2026-01-31").
		Dimensions(p.DimensionProperty("plan")).
		Filter("is", p.DimensionCountry, "BR").
		OrderBy(p.MetricVisitors, "desc").
		Limit(5).
		WithImports(true).
		Body("example.com")
	if err != nil {
		t.Fatal(err)
	}
	want := `{"date_range":["2026-01-01","2026-01-31"],"dimensions":["event:props:plan"],"filters":[["is","visit:country",["BR"]]],"include":{"imports":true},"metrics":["visitors","bounce_rate"],"order_by":[["visitors","desc"]],"pagination":{"limit":5},"site_id":"example.com"}`
	if got := jsonOf(t, body); got != want {
		t.Errorf("body = %s", got)
	}
	minimal, err := p.NewQuery().Body("a.com")
	if err != nil || jsonOf(t, minimal["metrics"]) != `["visitors"]` || minimal["date_range"] != "30d" {
		t.Errorf("minimal = %v, %v", minimal, err)
	}
	if _, err := p.NewQuery().Body(""); !errors.Is(err, p.ErrMissingSiteID) {
		t.Errorf("no site = %v", err)
	}
}

func TestAggregateAndBreakdownParseTheV2Response(t *testing.T) {
	client, fake := newApp(t)
	fake.Respond("*", httpclienttest.JSON(map[string]any{
		"results": []any{
			map[string]any{"dimensions": []any{"/"}, "metrics": []any{10, "2.5"}},
			map[string]any{"dimensions": []any{"/blog"}, "metrics": []any{3, nil}},
		},
		"query": map[string]any{"metrics": []any{"visitors", "bounce_rate"}, "dimensions": []any{"event:page"}},
	}))
	ctx := client.Context()
	api := plausible()
	stats, err := api.Aggregate(ctx, []string{p.MetricVisitors, p.MetricBounceRate}, p.DateRangeMonth, "")
	if err != nil || stats.Visitors() != 10 || stats.BounceRate() != 2.5 {
		t.Fatalf("stats = %+v, %v", stats, err)
	}

	rows, err := api.Pages(ctx, p.DateRangeLast7Days, 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	if rows[1].Label != "/blog" || rows[1].Dimensions["event:page"] != "/blog" || rows[1].Metrics["bounce_rate"] != nil {
		t.Errorf("row = %+v", rows[1])
	}

	sent := fake.Sent()
	if !strings.HasSuffix(sent[0].URL, "/api/v2/query") || sent[0].Header.Get("Authorization") != "Bearer key" {
		t.Errorf("sent = %s %v", sent[0].URL, sent[0].Header)
	}
	var body map[string]any
	if err := json.Unmarshal(sent[1].Body, &body); err != nil {
		t.Fatal(err)
	}
	if jsonOf(t, body["dimensions"]) != `["event:page"]` || jsonOf(t, body["pagination"]) != `{"limit":10}` || body["site_id"] != "example.com" {
		t.Errorf("body = %s", sent[1].Body)
	}
}

func TestRealtimeSitesAndErrors(t *testing.T) {
	client, fake := newApp(t)
	ctx := client.Context()
	fake.Respond("realtime/*", httpclienttest.JSON(7)).
		Respond("/api/v1/sites?*", httpclienttest.JSON(map[string]any{}).WithStatus(401)).
		Respond("*", httpclienttest.JSON(map[string]any{"error": "bad metric"}).WithStatus(400))

	if n, err := plausible().RealtimeVisitors(ctx, ""); err != nil || n != 7 {
		t.Errorf("realtime = %d, %v", n, err)
	}
	if _, err := plausible().Sites(ctx, 10, "", ""); !errors.Is(err, p.ErrInvalidAPIKey) {
		t.Errorf("sites = %v", err)
	}
	_, err := plausible().Run(ctx, p.NewQuery())
	if err == nil || err.Error() != "Plausible API error (400): bad metric" {
		t.Errorf("run = %v", err)
	}
	if _, err := p.WithSettings(p.Settings{}).Sites(ctx, 1, "", ""); !errors.Is(err, p.ErrMissingAPIKey) {
		t.Errorf("no key = %v", err)
	}
}

func TestFromSettingsFallsBackToEnv(t *testing.T) {
	client, _ := newApp(t)
	ctx := client.Context()
	if err := settings.Save(ctx, p.Settings{SiteID: "stored.com", BaseURL: "https://stats.example.com"}); err != nil {
		t.Fatal(err)
	}
	api, err := p.FromSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := api.Settings(); got != (p.Settings{APIKey: "env-key", SiteID: "stored.com", BaseURL: "https://stats.example.com"}) {
		t.Errorf("settings = %+v", got)
	}
}
