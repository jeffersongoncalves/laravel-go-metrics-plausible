![Laravel Go Metrics Plausible](banners/laravel-go-metrics-plausible.png)

# Laravel Go Metrics Plausible

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-metrics-plausible?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-metrics-plausible/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-metrics-plausible/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-metrics-plausible/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-metrics-plausible?style=flat-square)](LICENSE.md)

[Plausible Analytics](https://plausible.io) Stats API v2 client for [Laravel for Go](https://go.laravel.com). Fetch visitors, pageviews, sources, countries, devices, goal conversions and realtime visitors, and manage sites and goals. Works with Plausible Cloud and self-hosted Plausible Community Edition.

The credentials are stored in the database with [laravel-go-settings](https://github.com/jeffersongoncalves/laravel-go-settings), in the same rows as the PHP package (group `metrics-plausible`).

Go port of [jeffersongoncalves/laravel-metrics-plausible](https://github.com/jeffersongoncalves/laravel-metrics-plausible). Where the PHP package throws or returns `null`/`[]`, every call here returns an `error`.

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

> Looking for the tracking script instead? Use [laravel-go-plausible](https://github.com/jeffersongoncalves/laravel-go-plausible).

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-metrics-plausible
```

```go
import (
	metricsplausible "github.com/jeffersongoncalves/laravel-go-metrics-plausible"
	settings "github.com/jeffersongoncalves/laravel-go-settings"
)

laravel.Options{
	Packages: []laravel.Package{settings.New(), metricsplausible.New()},
}
```

## Configuration

| Setting | Env fallback | Default |
|---|---|---|
| `api_key` | `PLAUSIBLE_API_KEY` | |
| `site_id` | `PLAUSIBLE_SITE_ID` | |
| `base_url` | `PLAUSIBLE_BASE_URL` | `https://plausible.io` |

An empty setting uses its env var, like the PHP settings migration that seeds them from `.env`. Change them with `settings.Save(ctx, metricsplausible.Settings{...})`.

## Usage

```go
import p "github.com/jeffersongoncalves/laravel-go-metrics-plausible"

plausible, err := p.FromSettings(r)

stats, err := plausible.Aggregate(r, nil, p.DateRangeLast30Days, "")
stats.Visitors(); stats.Pageviews(); stats.BounceRate()

days, err := plausible.Timeseries(r, p.DateRangeMonth, p.DimensionTimeDay, nil, "")
pages, err := plausible.Pages(r, p.DateRangeLast7Days, 10) // []p.StatsRow
pages[0].Label; pages[0].Visitors()

// any v2 query
query := plausible.Query().
	Metrics(p.MetricVisitors, p.MetricConversionRate).
	Between("2026-01-01", "2026-01-31").
	Dimensions(p.DimensionGoal).
	Filter("is", p.DimensionCountry, "BR").
	Limit(20)
rows, err := plausible.Rows(r, query) // or Run() for the raw JSON

plausible.RealtimeVisitors(r, "")
plausible.Sites(r, 100, "", "")
plausible.CreateEventGoal(r, "Signup", "")
```

A site argument of `""` uses the configured `site_id`. Metric values are `*float64` (`nil` when the API returned `null`).

Breakdowns: `Pages`, `EntryPages`, `ExitPages`, `Sources`, `Channels`, `Countries`, `Regions`, `Cities`, `Devices`, `Browsers`, `OperatingSystems`, `UTM`, `GoalConversions`, `CustomEvents` (default metrics as in the PHP package; `Breakdown` takes custom metrics and a site). Sites API: `Sites`, `Site`, `CreateSite`, `DeleteSite`, `Goals`, `CreateEventGoal`, `CreatePageGoal`, `DeleteGoal`.

## Errors

`ErrMissingAPIKey`, `ErrMissingSiteID`, `ErrInvalidAPIKey` (401), `ErrForbidden` (403), `ErrRateLimited` (429) — check with `errors.Is` — and `*metricsplausible.APIError{Status, Message}` for any other failure. Transport failures are wrapped.

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
