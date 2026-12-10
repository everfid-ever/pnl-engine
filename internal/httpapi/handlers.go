package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/everfid-ever/pnl-engine/internal/pnl"
	"github.com/everfid-ever/pnl-engine/internal/service"
)

func uintString(v uint64) string { return strconv.FormatUint(v, 10) }
func parameters(r *http.Request, names string) (url.Values, error) {
	v, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, invalid("query")
	}
	allowed := make(map[string]bool)
	for _, k := range strings.Fields(names) {
		allowed[k] = true
	}
	for k, values := range v {
		if !allowed[k] || len(values) != 1 {
			return nil, invalid("query")
		}
	}
	return v, nil
}
func date(s, field string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil || t.Year() < 1000 || t.Format(time.DateOnly) != s {
		return time.Time{}, invalid(field)
	}
	return t, nil
}
func dateQuery(v url.Values) (service.Query, error) {
	q := service.Query{}
	if s, ok := v["from_date"]; ok {
		t, err := date(s[0], "from_date")
		if err != nil {
			return q, err
		}
		q.From = &t
	}
	if s, ok := v["to_date"]; ok {
		t, err := date(s[0], "to_date")
		if err != nil {
			return q, err
		}
		q.To = &t
	}
	return q, nil
}
func cutoff(v url.Values) (*time.Time, error) {
	if s, ok := v["at"]; ok {
		t, err := parseTime(s[0], "at")
		return &t, err
	}
	return nil, nil
}
func filter(v url.Values, name string, pattern string) (string, error) {
	s, ok := v[name]
	if !ok {
		return "", nil
	}
	valid := false
	switch pattern {
	case "asset":
		valid = assetSyntax.MatchString(s[0])
	case "symbol":
		valid = symbolSyntax.MatchString(s[0])
	case "event":
		valid = eventSyntax.MatchString(s[0])
	}
	if !valid {
		return "", invalid(name)
	}
	return s[0], nil
}

type accountView struct {
	ID        string    `json:"account_id"`
	Name      string    `json:"name"`
	Version   string    `json:"data_version"`
	CreatedAt time.Time `json:"created_at"`
}

func accountDTO(a service.Account) accountView {
	return accountView{a.ID, a.Name, uintString(a.DataVersion), a.CreatedAt.UTC()}
}
func (a *API) createAccount(w http.ResponseWriter, r *http.Request) (reply, error) {
	if _, err := parameters(r, ""); err != nil {
		return reply{}, err
	}
	b, err := readBody(w, r)
	if err != nil {
		return reply{}, err
	}
	m, err := object(b, "account_id name", "account_id name", "")
	if err != nil {
		return reply{}, err
	}
	id, err := stringField(m, "account_id", "")
	if err != nil {
		return reply{}, err
	}
	name, err := stringField(m, "name", "")
	if err != nil {
		return reply{}, err
	}
	account, created, err := a.service.CreateAccount(r.Context(), id, name)
	if err != nil {
		return reply{}, err
	}
	status := 200
	if created {
		status = 201
	}
	return reply{status, accountDTO(account), versionMeta(account.DataVersion, account.RulesVersion, "")}, nil
}
func (a *API) accounts(_ http.ResponseWriter, r *http.Request) (reply, error) {
	if _, err := parameters(r, ""); err != nil {
		return reply{}, err
	}
	accounts, err := a.service.ListAccounts(r.Context())
	if err != nil {
		return reply{}, err
	}
	items := []accountView{}
	for _, account := range accounts {
		items = append(items, accountDTO(account))
	}
	return reply{data: struct {
		Items []accountView `json:"items"`
	}{items}}, nil
}
func (a *API) config(_ http.ResponseWriter, r *http.Request) (reply, error) {
	if _, err := parameters(r, ""); err != nil {
		return reply{}, err
	}
	rules, limits := a.service.Configuration()
	type asset struct {
		Asset string `json:"asset"`
		Scale uint32 `json:"quantity_scale"`
	}
	type symbol struct {
		Symbol string `json:"symbol"`
		pnl.SymbolRules
	}
	assets := []asset{}
	symbols := []symbol{}
	for name, cfg := range rules.Assets {
		assets = append(assets, asset{name, cfg.QuantityScale})
	}
	for name, cfg := range rules.Symbols {
		symbols = append(symbols, symbol{name, cfg})
	}
	sort.Slice(assets, func(i, j int) bool { return assets[i].Asset < assets[j].Asset })
	sort.Slice(symbols, func(i, j int) bool { return symbols[i].Symbol < symbols[j].Symbol })
	return reply{data: map[string]any{"stage": "M1_P06", "capabilities": map[string]any{"rest_operations": 14, "csv": false, "web": false, "multi_quote": false, "incremental": false, "kafka": false, "websocket": false, "redis": false, "clickhouse": false}, "valuation_asset": "USDT", "rules_version": rules.Version, "rate_method": "ZENG_DAILY_LINKED", "assets": assets, "symbols": symbols, "price_max_age_seconds": rules.PriceMaxAgeSeconds, "daily_price_max_age_seconds": rules.DailyPriceMaxAgeSeconds, "limits": map[string]any{"accounts": limits.Accounts, "assets": 100, "events_per_batch": limits.EventsPerBatch, "prices_per_batch": limits.PricesPerBatch, "body_bytes": BodyBytes, "event_records_per_account": limits.EventRecordsPerAccount, "price_records_per_account": limits.PriceRecordsPerAccount, "query_days": 366, "projection_rows_per_account": limits.ProjectionRowsPerAccount}}}, nil
}
func importReply(result service.WriteResult) reply {
	return reply{data: struct {
		Added      int `json:"added"`
		Duplicates int `json:"duplicates"`
	}{result.Added, result.Duplicates}, meta: versionMeta(result.DataVersion, result.RulesVersion, "")}
}
func inputFailure(err error, kind string, events []pnl.Event) error {
	var e *service.Error
	if !errors.As(err, &e) || e.Code == "INTERNAL_ERROR" || e.Code == "UNAVAILABLE" || e.Code == "NOT_FOUND" {
		return err
	}
	field := "/" + kind
	for i, v := range events {
		if v.ID == e.EventID {
			field = fmt.Sprintf("/events/%d", i)
			break
		}
	}
	return &apiError{e.Code, e.Reason, field, e.EventID}
}
func (a *API) importEvents(w http.ResponseWriter, r *http.Request) (reply, error) {
	if _, err := parameters(r, ""); err != nil {
		return reply{}, err
	}
	b, err := readBody(w, r)
	if err != nil {
		return reply{}, err
	}
	_, limits := a.service.Configuration()
	raw, err := batch(b, "events", limits.EventsPerBatch)
	if err != nil {
		return reply{}, err
	}
	rows := make([]pnl.Event, 0, len(raw))
	for i, b := range raw {
		e, err := event(b, fmt.Sprintf("/events/%d", i))
		if err != nil {
			return reply{}, err
		}
		rows = append(rows, e)
	}
	result, err := a.service.ImportEvents(r.Context(), r.PathValue("id"), rows)
	if err != nil {
		return reply{}, inputFailure(err, "events", rows)
	}
	return importReply(result), nil
}
func (a *API) importPrices(w http.ResponseWriter, r *http.Request) (reply, error) {
	if _, err := parameters(r, ""); err != nil {
		return reply{}, err
	}
	b, err := readBody(w, r)
	if err != nil {
		return reply{}, err
	}
	_, limits := a.service.Configuration()
	raw, err := batch(b, "prices", limits.PricesPerBatch)
	if err != nil {
		return reply{}, err
	}
	rows := make([]pnl.Price, 0, len(raw))
	for i, b := range raw {
		p, err := price(b, fmt.Sprintf("/prices/%d", i))
		if err != nil {
			return reply{}, err
		}
		rows = append(rows, p)
	}
	result, err := a.service.ImportPrices(r.Context(), r.PathValue("id"), rows)
	if err != nil {
		return reply{}, inputFailure(err, "prices", nil)
	}
	return importReply(result), nil
}

type eventView struct {
	ID        string        `json:"event_id"`
	Revision  uint32        `json:"revision"`
	Type      pnl.EventType `json:"type"`
	At        *time.Time    `json:"occurred_at"`
	Sequence  *string       `json:"sequence"`
	Payload   any           `json:"payload"`
	CreatedAt time.Time     `json:"created_at"`
	Version   string        `json:"data_version"`
	Latest    bool          `json:"is_latest"`
}

func (a *API) events(_ http.ResponseWriter, r *http.Request) (reply, error) {
	v, err := parameters(r, "event_id history page page_size data_version")
	if err != nil {
		return reply{}, err
	}
	q := service.EventQuery{Page: 1, PageSize: 100}
	q.ID, err = filter(v, "event_id", "event")
	if err != nil {
		return reply{}, err
	}
	if s, ok := v["history"]; ok {
		if s[0] != "true" && s[0] != "false" {
			return reply{}, invalid("history")
		}
		q.History = s[0] == "true"
	}
	for _, name := range []string{"page", "page_size"} {
		if s, ok := v[name]; ok {
			n, err := unsigned(s[0], name, 32, false)
			if err != nil {
				return reply{}, err
			}
			if name == "page" {
				q.Page = int(n)
			} else {
				q.PageSize = int(n)
			}
		}
	}
	if s, ok := v["data_version"]; ok {
		n, err := unsigned(s[0], "data_version", 64, true)
		if err != nil {
			return reply{}, err
		}
		q.Version = &n
	}
	page, err := a.service.Events(r.Context(), r.PathValue("id"), q)
	if err != nil {
		return reply{}, err
	}
	items := []eventView{}
	for _, row := range page.Items {
		e := row.Event
		v := eventView{ID: e.ID, Revision: e.Revision, Type: e.Type, CreatedAt: row.CreatedAt.UTC(), Version: uintString(row.DataVersion), Latest: row.IsLatest}
		if e.Type != pnl.Void {
			t := e.OccurredAt.UTC()
			s := uintString(e.Sequence)
			v.At = &t
			v.Sequence = &s
			switch e.Type {
			case pnl.Opening:
				v.Payload = struct {
					Holdings []pnl.Holding `json:"holdings"`
				}{e.Opening}
			case pnl.TransferIn, pnl.TransferOut:
				v.Payload = e.Transfer
			case pnl.TradeEvent:
				v.Payload = e.Trade
			}
		}
		items = append(items, v)
	}
	return reply{data: struct {
		Items    []eventView `json:"items"`
		Total    int         `json:"total"`
		Page     int         `json:"page"`
		PageSize int         `json:"page_size"`
	}{items, page.Total, page.Page, page.PageSize}, meta: readMeta(page.Meta, "")}, nil
}
func (a *API) positions(_ http.ResponseWriter, r *http.Request) (reply, error) {
	v, err := parameters(r, "at")
	if err != nil {
		return reply{}, err
	}
	at, err := cutoff(v)
	if err != nil {
		return reply{}, err
	}
	result, err := a.service.Positions(r.Context(), r.PathValue("id"), at)
	if err != nil {
		return reply{}, err
	}
	return reply{data: result.Valuation, meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}
func (a *API) summary(_ http.ResponseWriter, r *http.Request) (reply, error) {
	v, err := parameters(r, "from_date to_date")
	if err != nil {
		return reply{}, err
	}
	q, err := dateQuery(v)
	if err != nil {
		return reply{}, err
	}
	result, err := a.service.Analyze(r.Context(), r.PathValue("id"), q)
	if err != nil {
		return reply{}, err
	}
	return reply{data: result.Report.Summary, meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}
func (a *API) daily(_ http.ResponseWriter, r *http.Request) (reply, error) {
	v, err := parameters(r, "from_date to_date asset")
	if err != nil {
		return reply{}, err
	}
	q, err := dateQuery(v)
	if err != nil {
		return reply{}, err
	}
	asset, err := filter(v, "asset", "asset")
	if err != nil {
		return reply{}, err
	}
	result, err := a.service.Daily(r.Context(), r.PathValue("id"), q, asset)
	if err != nil {
		return reply{}, err
	}
	return reply{data: struct {
		From  string           `json:"from_date"`
		To    string           `json:"to_date"`
		Asset *string          `json:"asset"`
		Items []pnl.DailyPoint `json:"items"`
		Rate  string           `json:"rate_method"`
	}{result.From, result.To, result.Asset, result.Items, "ZENG_DAILY_LINKED"}, meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}
func (a *API) trades(_ http.ResponseWriter, r *http.Request) (reply, error) {
	v, err := parameters(r, "from_date to_date asset symbol mode")
	if err != nil {
		return reply{}, err
	}
	q, err := dateQuery(v)
	if err != nil {
		return reply{}, err
	}
	if mode, ok := v["mode"]; ok {
		switch mode[0] {
		case "period":
		case "cumulative":
			q.Cumulative = true
		default:
			return reply{}, invalid("mode")
		}
	}
	asset, err := filter(v, "asset", "asset")
	if err != nil {
		return reply{}, err
	}
	symbol, err := filter(v, "symbol", "symbol")
	if err != nil {
		return reply{}, err
	}
	result, err := a.service.Trades(r.Context(), r.PathValue("id"), service.TradeQuery{Query: q, Asset: asset, Symbol: symbol})
	if err != nil {
		return reply{}, err
	}
	type row struct {
		pnl.TradePNL
		Asset  *string `json:"asset"`
		Symbol *string `json:"symbol"`
	}
	items := []row{}
	for _, item := range result.Items {
		x := row{TradePNL: item}
		if result.Scope == "asset" {
			s := item.Asset
			x.Asset = &s
		} else {
			s := item.Symbol
			x.Symbol = &s
		}
		items = append(items, x)
	}
	m := readMeta(result.Meta, "ZENG_PERIOD_AGGREGATE")
	m.ValueBasis = "QUOTE_CONVERTED"
	return reply{data: struct {
		From   string          `json:"from_date"`
		To     string          `json:"to_date"`
		Scope  string          `json:"scope"`
		Items  []row           `json:"items"`
		Totals pnl.TradeTotals `json:"totals"`
		Issues []pnl.Issue     `json:"issues"`
	}{result.From, result.To, result.Scope, items, result.Totals, result.Issues}, meta: m}, nil
}
func (a *API) allocation(_ http.ResponseWriter, r *http.Request) (reply, error) {
	v, err := parameters(r, "at")
	if err != nil {
		return reply{}, err
	}
	at, err := cutoff(v)
	if err != nil {
		return reply{}, err
	}
	result, err := a.service.Allocation(r.Context(), r.PathValue("id"), at)
	if err != nil {
		return reply{}, err
	}
	return reply{data: struct {
		At     time.Time        `json:"at"`
		Equity *pnl.Decimal     `json:"equity_usdt"`
		Items  []pnl.Allocation `json:"items"`
		Issues []pnl.Issue      `json:"issues"`
	}{result.At, result.Equity, result.Items, result.Issues}, meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}
func (a *API) benchmark(_ http.ResponseWriter, r *http.Request) (reply, error) {
	v, err := parameters(r, "from_date to_date")
	if err != nil {
		return reply{}, err
	}
	q, err := dateQuery(v)
	if err != nil {
		return reply{}, err
	}
	result, err := a.service.Analyze(r.Context(), r.PathValue("id"), q)
	if err != nil {
		return reply{}, err
	}
	return reply{data: struct {
		From string `json:"from_date"`
		To   string `json:"to_date"`
		pnl.Benchmark
	}{result.Report.Summary.From, result.Report.Summary.To, result.Report.BTC}, meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}
