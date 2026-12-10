package pnlapi

import (
	"net/http"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/dto"
)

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
		Items []dto.DailyPoint `json:"items"`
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
	result, err := a.service.Trades(r.Context(), r.PathValue("id"), dto.TradeQuery{Query: q, Asset: asset, Symbol: symbol})
	if err != nil {
		return reply{}, err
	}
	type row struct {
		dto.TradePNL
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
		Totals dto.TradeTotals `json:"totals"`
		Issues []dto.Issue     `json:"issues"`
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
		Equity *dto.Decimal     `json:"equity_usdt"`
		Items  []dto.Allocation `json:"items"`
		Issues []dto.Issue      `json:"issues"`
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
		dto.Benchmark
	}{result.Report.Summary.From, result.Report.Summary.To, result.Report.BTC}, meta: readMeta(result.Meta, "ZENG_ASSET_CHANGE")}, nil
}
