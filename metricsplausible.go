// Package metricsplausible is a Plausible Analytics Stats API v2 client for Laravel for Go, with
// its credentials stored in the database: visitors, pageviews, breakdowns, timeseries, realtime
// visitors, and the Sites API (sites and goals). Works with Plausible Cloud and self-hosted
// Community Edition.
package metricsplausible

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/httpclient"

	settings "github.com/jeffersongoncalves/laravel-go-settings"
)

// Metric names (Metric enum of the PHP package).
const (
	MetricVisitors            = "visitors"
	MetricVisits              = "visits"
	MetricPageviews           = "pageviews"
	MetricViewsPerVisit       = "views_per_visit"
	MetricBounceRate          = "bounce_rate"
	MetricVisitDuration       = "visit_duration"
	MetricEvents              = "events"
	MetricScrollDepth         = "scroll_depth"
	MetricPercentage          = "percentage"
	MetricConversionRate      = "conversion_rate"
	MetricGroupConversionRate = "group_conversion_rate"
	MetricTimeOnPage          = "time_on_page"
	MetricExitRate            = "exit_rate"
	MetricAverageRevenue      = "average_revenue"
	MetricTotalRevenue        = "total_revenue"
)

// Dimension names (Dimension enum of the PHP package).
const (
	DimensionPage           = "event:page"
	DimensionHostname       = "event:hostname"
	DimensionEventName      = "event:name"
	DimensionGoal           = "event:goal"
	DimensionSource         = "visit:source"
	DimensionReferrer       = "visit:referrer"
	DimensionChannel        = "visit:channel"
	DimensionUTMSource      = "visit:utm_source"
	DimensionUTMMedium      = "visit:utm_medium"
	DimensionUTMCampaign    = "visit:utm_campaign"
	DimensionUTMContent     = "visit:utm_content"
	DimensionUTMTerm        = "visit:utm_term"
	DimensionDevice         = "visit:device"
	DimensionBrowser        = "visit:browser"
	DimensionBrowserVersion = "visit:browser_version"
	DimensionOS             = "visit:os"
	DimensionOSVersion      = "visit:os_version"
	DimensionCountry        = "visit:country"
	DimensionCountryName    = "visit:country_name"
	DimensionRegion         = "visit:region"
	DimensionRegionName     = "visit:region_name"
	DimensionCity           = "visit:city"
	DimensionCityName       = "visit:city_name"
	DimensionEntryPage      = "visit:entry_page"
	DimensionExitPage       = "visit:exit_page"
	DimensionTimeMinute     = "time:minute"
	DimensionTimeHour       = "time:hour"
	DimensionTimeDay        = "time:day"
	DimensionTimeWeek       = "time:week"
	DimensionTimeMonth      = "time:month"
)

// DimensionProperty is a custom property dimension, e.g. event:props:plan.
func DimensionProperty(key string) string { return "event:props:" + key }

// Date ranges (DateRange enum of the PHP package).
const (
	DateRangeDay          = "day"
	DateRangeLast7Days    = "7d"
	DateRangeLast28Days   = "28d"
	DateRangeLast30Days   = "30d"
	DateRangeLast91Days   = "91d"
	DateRangeMonth        = "month"
	DateRangeLast6Months  = "6mo"
	DateRangeLast12Months = "12mo"
	DateRangeYear         = "year"
	DateRangeAll          = "all"
)

// Settings is the metrics-plausible settings group. Empty values fall back to the PLAUSIBLE_*
// env vars read by the [Package] (the PHP migration seeds them from there).
type Settings struct {
	APIKey  string `json:"api_key"`  // PLAUSIBLE_API_KEY
	SiteID  string `json:"site_id"`  // PLAUSIBLE_SITE_ID, site domain as registered in Plausible
	BaseURL string `json:"base_url"` // PLAUSIBLE_BASE_URL, default https://plausible.io
}

func (Settings) Group() string { return "metrics-plausible" }

func (Settings) Defaults() Settings { return Settings{BaseURL: "https://plausible.io"} }

var (
	ErrMissingAPIKey = errors.New("Plausible API key is not configured. Set PLAUSIBLE_API_KEY or the api_key setting.")
	ErrMissingSiteID = errors.New("Plausible site id is not configured. Set PLAUSIBLE_SITE_ID or the site_id setting.")
	ErrInvalidAPIKey = errors.New("The provided Plausible API key is invalid.")                   // HTTP 401
	ErrForbidden     = errors.New("The Plausible API key does not have access to this resource.") // HTTP 403
	ErrRateLimited   = errors.New("Plausible API rate limit exceeded. Try again later.")          // HTTP 429
)

// APIError is any other failed call.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Plausible API error (%d): %s", e.Status, e.Message)
}

// StatsQuery is a Stats API v2 query builder.
type StatsQuery struct {
	siteID     string
	metrics    []string
	dateRange  any
	dimensions []string
	filters    []any
	orderBy    []any
	limit      *int
	offset     *int
	include    map[string]any
}

// NewQuery returns an empty query.
func NewQuery() *StatsQuery { return &StatsQuery{} }

func (q *StatsQuery) Site(siteID string) *StatsQuery { q.siteID = siteID; return q }

func (q *StatsQuery) Metrics(metrics ...string) *StatsQuery {
	q.metrics = append(q.metrics, metrics...)
	return q
}

// DateRange sets 30d, month, ... (the DateRange constants). Default 30d.
func (q *StatsQuery) DateRange(dateRange string) *StatsQuery { q.dateRange = dateRange; return q }

// Between sets a custom range of Y-m-d dates.
func (q *StatsQuery) Between(from, to string) *StatsQuery { q.dateRange = []string{from, to}; return q }

func (q *StatsQuery) Dimensions(dimensions ...string) *StatsQuery {
	q.dimensions = append(q.dimensions, dimensions...)
	return q
}

// Filter adds [operator, dimension, values], e.g. Filter("is", DimensionCountry, "BR").
func (q *StatsQuery) Filter(operator, dimension string, values ...string) *StatsQuery {
	q.filters = append(q.filters, []any{operator, dimension, values})
	return q
}

// RawFilter adds a raw filter clause, for and, or and not.
func (q *StatsQuery) RawFilter(clause any) *StatsQuery {
	q.filters = append(q.filters, clause)
	return q
}

func (q *StatsQuery) OrderBy(field, direction string) *StatsQuery {
	q.orderBy = append(q.orderBy, []string{field, direction})
	return q
}

func (q *StatsQuery) Limit(limit int) *StatsQuery   { q.limit = &limit; return q }
func (q *StatsQuery) Offset(offset int) *StatsQuery { q.offset = &offset; return q }

func (q *StatsQuery) Include(key string, value any) *StatsQuery {
	if q.include == nil {
		q.include = map[string]any{}
	}
	q.include[key] = value
	return q
}

func (q *StatsQuery) WithImports(enabled bool) *StatsQuery { return q.Include("imports", enabled) }

func (q *StatsQuery) WithTimeLabels(enabled bool) *StatsQuery {
	return q.Include("time_labels", enabled)
}

// Body is the request body, with defaultSite when no site was set. It fails with
// [ErrMissingSiteID] without any site.
func (q *StatsQuery) Body(defaultSite string) (map[string]any, error) {
	site := q.siteID
	if site == "" {
		site = defaultSite
	}
	if site == "" {
		return nil, ErrMissingSiteID
	}
	metrics := q.metrics
	if len(metrics) == 0 {
		metrics = []string{MetricVisitors}
	}
	dateRange := q.dateRange
	if dateRange == nil {
		dateRange = DateRangeLast30Days
	}
	body := map[string]any{"site_id": site, "metrics": metrics, "date_range": dateRange}
	if len(q.dimensions) > 0 {
		body["dimensions"] = q.dimensions
	}
	if len(q.filters) > 0 {
		body["filters"] = q.filters
	}
	if len(q.orderBy) > 0 {
		body["order_by"] = q.orderBy
	}
	if q.limit != nil || q.offset != nil {
		pagination := map[string]int{}
		if q.limit != nil {
			pagination["limit"] = *q.limit
		}
		if q.offset != nil {
			pagination["offset"] = *q.offset
		}
		body["pagination"] = pagination
	}
	if len(q.include) > 0 {
		body["include"] = q.include
	}
	return body, nil
}

// cast keeps numbers, turns numeric strings into numbers and anything else into nil.
func cast(value any) *float64 {
	switch v := value.(type) {
	case float64:
		return &v
	case string:
		var n float64
		var err error
		if strings.Contains(v, ".") {
			n, err = strconv.ParseFloat(v, 64)
		} else {
			var i int64
			i, err = strconv.ParseInt(v, 10, 64)
			n = float64(i)
		}
		if err == nil {
			return &n
		}
	}
	return nil
}

func text(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case nil:
		return ""
	}
	data, _ := json.Marshal(value)
	return string(data)
}

func list(value any) []any { l, _ := value.([]any); return l }

func object(value any) map[string]any { m, _ := value.(map[string]any); return m }

func names(response map[string]any, key string) []string {
	var out []string
	for _, v := range list(object(response["query"])[key]) {
		out = append(out, text(v))
	}
	return out
}

func zipMetrics(names []string, values any) map[string]*float64 {
	out := map[string]*float64{}
	l := list(values)
	for i, name := range names {
		var v any
		if i < len(l) {
			v = l[i]
		}
		out[name] = cast(v)
	}
	return out
}

func value(metrics map[string]*float64, name string) float64 {
	if v := metrics[name]; v != nil {
		return *v
	}
	return 0
}

// AggregateStats are the totals of an aggregate query, by metric name (nil = null).
type AggregateStats struct {
	Metrics map[string]*float64
}

// AggregateFromResponse reads a raw v2 response.
func AggregateFromResponse(response map[string]any) AggregateStats {
	first := object(firstOf(list(response["results"])))
	return AggregateStats{Metrics: zipMetrics(names(response, "metrics"), first["metrics"])}
}

func firstOf(l []any) any {
	if len(l) == 0 {
		return nil
	}
	return l[0]
}

// Get returns a metric and whether it has a value.
func (s AggregateStats) Get(metric string) (float64, bool) {
	v := s.Metrics[metric]
	if v == nil {
		return 0, false
	}
	return *v, true
}

func (s AggregateStats) Visitors() int64        { return int64(value(s.Metrics, MetricVisitors)) }
func (s AggregateStats) Visits() int64          { return int64(value(s.Metrics, MetricVisits)) }
func (s AggregateStats) Pageviews() int64       { return int64(value(s.Metrics, MetricPageviews)) }
func (s AggregateStats) BounceRate() float64    { return value(s.Metrics, MetricBounceRate) }
func (s AggregateStats) VisitDuration() float64 { return value(s.Metrics, MetricVisitDuration) }

// StatsRow is one result row of a breakdown or timeseries. Label is the first dimension value.
type StatsRow struct {
	Label      string
	Dimensions map[string]string
	Metrics    map[string]*float64
}

// RowsFromResponse reads a raw v2 response.
func RowsFromResponse(response map[string]any) []StatsRow {
	metricNames := names(response, "metrics")
	dimensionNames := names(response, "dimensions")
	var rows []StatsRow
	for _, result := range list(response["results"]) {
		r, ok := result.(map[string]any)
		if !ok {
			continue
		}
		values := list(r["dimensions"])
		at := func(i int) string {
			if i < len(values) {
				return text(values[i])
			}
			return ""
		}
		row := StatsRow{Label: at(0), Dimensions: map[string]string{}, Metrics: zipMetrics(metricNames, r["metrics"])}
		for i, name := range dimensionNames {
			row.Dimensions[name] = at(i)
		}
		rows = append(rows, row)
	}
	return rows
}

// Metric returns a metric and whether it has a value.
func (r StatsRow) Metric(name string) (float64, bool) {
	return AggregateStats{Metrics: r.Metrics}.Get(name)
}

func (r StatsRow) Visitors() int64  { return int64(value(r.Metrics, MetricVisitors)) }
func (r StatsRow) Pageviews() int64 { return int64(value(r.Metrics, MetricPageviews)) }

// Package reads the PLAUSIBLE_* env vars, the fallback for empty settings.
type Package struct{ env Settings }

// New returns the package: add it to laravel.Options.Packages, next to settings.New().
func New() *Package { return &Package{} }

// Register reads PLAUSIBLE_API_KEY, PLAUSIBLE_SITE_ID and PLAUSIBLE_BASE_URL.
func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	p.env = Settings{
		APIKey:  env.String("PLAUSIBLE_API_KEY", ""),
		SiteID:  env.String("PLAUSIBLE_SITE_ID", ""),
		BaseURL: env.String("PLAUSIBLE_BASE_URL", Settings{}.Defaults().BaseURL),
	}
	app.Services(p)
	return nil
}

// Plausible is the API client.
type Plausible struct{ settings Settings }

// WithSettings returns a client for s (for use without the database).
func WithSettings(s Settings) *Plausible { return &Plausible{settings: s} }

// FromSettings returns a client from the stored settings, empty values filled from the
// PLAUSIBLE_* env vars. The [Package] must be registered.
func FromSettings(ctx context.Context) (*Plausible, error) {
	s, err := settings.Get[Settings](ctx)
	if err != nil {
		return nil, err
	}
	env := laravel.ServicesOf[*Package](ctx).env
	for _, f := range []struct{ value, fallback *string }{
		{&s.APIKey, &env.APIKey}, {&s.SiteID, &env.SiteID}, {&s.BaseURL, &env.BaseURL},
	} {
		if *f.value == "" {
			*f.value = *f.fallback
		}
	}
	return WithSettings(s), nil
}

// Settings returns the client's settings.
func (p *Plausible) Settings() Settings { return p.settings }

// Request is a raw call. GET sends query, the others send body as JSON. A bare number response
// becomes {"value": n}, a bare array {"data": [...]}.
func (p *Plausible) Request(ctx context.Context, method, path string, body any, query url.Values) (map[string]any, error) {
	if p.settings.APIKey == "" {
		return nil, ErrMissingAPIKey
	}
	client := httpclient.BaseURL(strings.TrimRight(p.settings.BaseURL, "/")).AcceptJSON().Token(p.settings.APIKey)
	method = strings.ToUpper(method)
	switch method {
	case http.MethodGet:
		client = client.Query(query)
	case http.MethodPost, http.MethodPut, http.MethodDelete:
		client = client.JSON(body)
	default:
		return nil, &APIError{Status: 0, Message: fmt.Sprintf("Unsupported HTTP method [%s].", method)}
	}
	res, err := client.Send(ctx, method, "/"+strings.TrimLeft(path, "/"))
	if err != nil {
		return nil, fmt.Errorf("Plausible request failed: %w", err)
	}
	switch res.Status {
	case http.StatusUnauthorized:
		return nil, ErrInvalidAPIKey
	case http.StatusForbidden:
		return nil, ErrForbidden
	case http.StatusTooManyRequests:
		return nil, ErrRateLimited
	}
	var data any
	_ = json.Unmarshal(res.Body, &data)
	if res.Failed() {
		message := res.Text()
		if m := object(data); m != nil {
			if e, ok := m["error"].(string); ok {
				message = e
			} else if e, ok := m["errors"].([]any); ok {
				message = text(e)
			}
		}
		return nil, &APIError{Status: res.Status, Message: message}
	}
	switch v := data.(type) {
	case float64:
		return map[string]any{"value": v}, nil
	case map[string]any:
		return v, nil
	case []any:
		return map[string]any{"data": v}, nil
	}
	return map[string]any{}, nil
}

// Query returns a new [StatsQuery].
func (p *Plausible) Query() *StatsQuery { return NewQuery() }

// Run runs a Stats API v2 query, raw response.
func (p *Plausible) Run(ctx context.Context, query *StatsQuery) (map[string]any, error) {
	body, err := query.Body(p.settings.SiteID)
	if err != nil {
		return nil, err
	}
	return p.Request(ctx, http.MethodPost, "/api/v2/query", body, nil)
}

// Rows runs a query and reads its rows.
func (p *Plausible) Rows(ctx context.Context, query *StatsQuery) ([]StatsRow, error) {
	response, err := p.Run(ctx, query)
	if err != nil {
		return nil, err
	}
	return RowsFromResponse(response), nil
}

func base(dateRange, site string) *StatsQuery { return NewQuery().DateRange(dateRange).Site(site) }

func or(metrics []string, fallback ...string) []string {
	if len(metrics) == 0 {
		return fallback
	}
	return metrics
}

// Aggregate returns totals. No metrics = visitors, visits, pageviews, bounce rate, visit
// duration. site "" = the configured site.
func (p *Plausible) Aggregate(ctx context.Context, metrics []string, dateRange, site string) (AggregateStats, error) {
	metrics = or(metrics, MetricVisitors, MetricVisits, MetricPageviews, MetricBounceRate, MetricVisitDuration)
	response, err := p.Run(ctx, base(dateRange, site).Metrics(metrics...))
	if err != nil {
		return AggregateStats{}, err
	}
	return AggregateFromResponse(response), nil
}

// Timeseries returns one row per interval (DimensionTimeDay, ...). No metrics = visitors,
// pageviews.
func (p *Plausible) Timeseries(ctx context.Context, dateRange, interval string, metrics []string, site string) ([]StatsRow, error) {
	metrics = or(metrics, MetricVisitors, MetricPageviews)
	return p.Rows(ctx, base(dateRange, site).Metrics(metrics...).Dimensions(interval))
}

// Breakdown returns the top values of a dimension. No metrics = visitors, pageviews.
func (p *Plausible) Breakdown(ctx context.Context, dimension, dateRange string, metrics []string, limit int, site string) ([]StatsRow, error) {
	metrics = or(metrics, MetricVisitors, MetricPageviews)
	return p.Rows(ctx, base(dateRange, site).Metrics(metrics...).Dimensions(dimension).Limit(limit))
}

func (p *Plausible) Pages(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionPage, dateRange, nil, limit, "")
}

func (p *Plausible) EntryPages(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionEntryPage, dateRange, nil, limit, "")
}

func (p *Plausible) ExitPages(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionExitPage, dateRange, nil, limit, "")
}

// Sources returns visitors and bounce rate per source.
func (p *Plausible) Sources(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionSource, dateRange, []string{MetricVisitors, MetricBounceRate}, limit, "")
}

func (p *Plausible) Channels(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionChannel, dateRange, nil, limit, "")
}

// Countries returns visitors and percentage per country.
func (p *Plausible) Countries(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionCountry, dateRange, []string{MetricVisitors, MetricPercentage}, limit, "")
}

func (p *Plausible) Regions(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionRegion, dateRange, nil, limit, "")
}

func (p *Plausible) Cities(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionCity, dateRange, nil, limit, "")
}

// Devices returns visitors and percentage per device.
func (p *Plausible) Devices(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionDevice, dateRange, []string{MetricVisitors, MetricPercentage}, limit, "")
}

func (p *Plausible) Browsers(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionBrowser, dateRange, nil, limit, "")
}

func (p *Plausible) OperatingSystems(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionOS, dateRange, nil, limit, "")
}

// UTM returns visitors and bounce rate per utm_source, utm_medium, ...
func (p *Plausible) UTM(ctx context.Context, param, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, "visit:"+param, dateRange, []string{MetricVisitors, MetricBounceRate}, limit, "")
}

// GoalConversions returns visitors, events and conversion rate per goal.
func (p *Plausible) GoalConversions(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionGoal, dateRange, []string{MetricVisitors, MetricEvents, MetricConversionRate}, limit, "")
}

// CustomEvents returns visitors and events per custom event name.
func (p *Plausible) CustomEvents(ctx context.Context, dateRange string, limit int) ([]StatsRow, error) {
	return p.Breakdown(ctx, DimensionEventName, dateRange, []string{MetricVisitors, MetricEvents}, limit, "")
}

func (p *Plausible) siteID(site string) (string, error) {
	if site == "" {
		site = p.settings.SiteID
	}
	if site == "" {
		return "", ErrMissingSiteID
	}
	return site, nil
}

// RealtimeVisitors returns the visitors of the last 5 minutes.
func (p *Plausible) RealtimeVisitors(ctx context.Context, site string) (int64, error) {
	id, err := p.siteID(site)
	if err != nil {
		return 0, err
	}
	response, err := p.Request(ctx, http.MethodGet, "/api/v1/stats/realtime/visitors", nil, url.Values{"site_id": {id}})
	if err != nil {
		return 0, err
	}
	n, _ := response["value"].(float64)
	return int64(n), nil
}

// Sites lists the sites; after and before ("" = none) paginate.
func (p *Plausible) Sites(ctx context.Context, limit int, after, before string) (map[string]any, error) {
	query := url.Values{"limit": {strconv.Itoa(limit)}}
	if after != "" {
		query.Set("after", after)
	}
	if before != "" {
		query.Set("before", before)
	}
	return p.Request(ctx, http.MethodGet, "/api/v1/sites", nil, query)
}

func (p *Plausible) Site(ctx context.Context, site string) (map[string]any, error) {
	id, err := p.siteID(site)
	if err != nil {
		return nil, err
	}
	return p.Request(ctx, http.MethodGet, "/api/v1/sites/"+url.PathEscape(id), nil, nil)
}

// CreateSite creates a site; timezone "" = Plausible's default.
func (p *Plausible) CreateSite(ctx context.Context, domain, timezone string) (map[string]any, error) {
	body := map[string]any{"domain": domain}
	if timezone != "" {
		body["timezone"] = timezone
	}
	return p.Request(ctx, http.MethodPost, "/api/v1/sites", body, nil)
}

func (p *Plausible) DeleteSite(ctx context.Context, site string) (map[string]any, error) {
	id, err := p.siteID(site)
	if err != nil {
		return nil, err
	}
	return p.Request(ctx, http.MethodDelete, "/api/v1/sites/"+url.PathEscape(id), map[string]any{}, nil)
}

func (p *Plausible) Goals(ctx context.Context, site string) (map[string]any, error) {
	id, err := p.siteID(site)
	if err != nil {
		return nil, err
	}
	return p.Request(ctx, http.MethodGet, "/api/v1/sites/goals", nil, url.Values{"site_id": {id}})
}

func (p *Plausible) CreateEventGoal(ctx context.Context, eventName, site string) (map[string]any, error) {
	id, err := p.siteID(site)
	if err != nil {
		return nil, err
	}
	return p.Request(ctx, http.MethodPut, "/api/v1/sites/goals", map[string]any{"site_id": id, "goal_type": "event", "event_name": eventName}, nil)
}

func (p *Plausible) CreatePageGoal(ctx context.Context, pagePath, site string) (map[string]any, error) {
	id, err := p.siteID(site)
	if err != nil {
		return nil, err
	}
	return p.Request(ctx, http.MethodPut, "/api/v1/sites/goals", map[string]any{"site_id": id, "goal_type": "page", "page_path": pagePath}, nil)
}

func (p *Plausible) DeleteGoal(ctx context.Context, goalID, site string) (map[string]any, error) {
	id, err := p.siteID(site)
	if err != nil {
		return nil, err
	}
	return p.Request(ctx, http.MethodDelete, "/api/v1/sites/goals/"+url.PathEscape(goalID), map[string]any{"site_id": id}, nil)
}
