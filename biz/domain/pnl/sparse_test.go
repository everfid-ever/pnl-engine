package pnl

import (
	"reflect"
	"testing"
)

func sparseGapInput(t *testing.T) (*Engine, Input) {
	t.Helper()
	e := multiEngine(t, contractRules(t))
	in := Input{Now: stamp("2026-12-07T12:00:00Z"), From: stamp("2026-12-02T00:00:00Z"), To: stamp("2026-12-07T00:00:00Z"), At: stamp("2026-12-07T00:00:00Z")}
	in.Events = []Event{{ID: "opening", Revision: 1, Type: Opening, OccurredAt: stamp("2026-12-01T09:00:00Z"), Sequence: 1, Opening: []Holding{{Asset: "ETH", Quantity: number("1"), BasisMode: Provided, TotalCost: amount(number("100"))}, {Asset: "USDT", Quantity: number("100"), BasisMode: Provided, TotalCost: amount(number("100"))}}}}
	for _, v := range []struct{ at, value string }{{"2026-12-01T08:59:00Z", "100"}, {"2026-12-01T23:59:00Z", "110"}, {"2026-12-02T23:59:00Z", "120"}, {"2026-12-05T23:59:00Z", "150"}, {"2026-12-06T23:59:00Z", "160"}} {
		in.Prices = append(in.Prices, Price{Asset: "ETH", ObservedAt: stamp(v.at), Revision: 1, Value: amount(number(v.value))})
	}
	return e, in
}
func TestSparseDailyFillRevaluesEveryBoundaryAndPreservesUnknownLinks(t *testing.T) {
	e, in := sparseGapInput(t)
	p, err := e.Project(in.Events, in.Prices, in.Now, 1000)
	if err != nil {
		t.Fatal(err)
	}
	state := SparseState{From: *p.From, Through: p.Through}
	// Hand-selected sparse rows: USDT never changes after the opening; the second
	// expired ETH boundary is omitted. Inputs remain intact for full auditing.
	for _, r := range p.Assets {
		keep := r.AsOf.Equal(*p.From) || (r.Asset == "USDT" && r.AsOf.Equal(stamp("2026-12-02T00:00:00Z"))) || (r.Asset == "ETH" && !r.AsOf.Equal(stamp("2026-12-05T00:00:00Z")))
		if keep {
			state.Assets = append(state.Assets, CheckpointAsset{r.Asset, r.State})
		}
	}
	full, err := e.Analyze(in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := e.AnalyzeSparse(in, state)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, full) {
		t.Fatal("sparse report differs from complete reference")
	}
	assertAmount(t, got.Summary.PNL, "50")
	if got.Summary.CumulativeRate != nil || len(got.Daily) != 5 {
		t.Fatal("gap link healed or query days omitted")
	}
	assertAmount(t, got.Daily[0].PNL, "10")
	assertAmount(t, got.Daily[4].PNL, "10")
	assertAmount(t, got.Daily[4].Rate, "0.04")
	for _, i := range []int{1, 2, 3} {
		if got.Daily[i].PNL != nil || got.Daily[i].Rate != nil {
			t.Fatal("missing valuation converted to zero")
		}
	}
	if len(got.BTC.Issues) != 2 || got.BTC.Issues[0].Reason != "MISSING_PRICE" {
		t.Fatal(got.BTC)
	}
	for _, from := range []string{"2026-12-01T00:00:00Z", "2026-12-05T00:00:00Z", "2026-12-06T00:00:00Z"} {
		q := in
		q.From = stamp(from)
		a, err := e.Analyze(q)
		if err != nil {
			t.Fatal(err)
		}
		b, err := e.AnalyzeSparse(q, state)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Fatal("query origin or skipped-boundary fill differs", from)
		}
		if from == "2026-12-06T00:00:00Z" {
			assertAmount(t, b.Summary.CumulativeRate, "0.04")
		}
	}
	for _, at := range []string{"2026-12-01T09:00:00Z", "2026-12-01T09:00:01Z", "2026-12-05T00:00:00Z", "2026-12-07T00:04:00Z", "2026-12-07T00:04:01Z"} {
		a, err := e.Positions(in.Events, in.Prices, in.Now, stamp(at))
		if err != nil {
			t.Fatal(err)
		}
		b, err := e.PositionsSparse(in.Events, in.Prices, in.Now, stamp(at), state)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Fatal("sparse intraday / half-open / exact age boundary differs", at)
		}
	}
	q := in
	q.Now = stamp("2026-12-10T12:00:00Z")
	q.From = stamp("2026-12-08T00:00:00Z")
	q.To = stamp("2026-12-10T00:00:00Z")
	q.At = q.Now
	a, err := e.Analyze(q)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.AnalyzeSparse(q, state)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatal("query beyond publication must fill without writing")
	}
}
func TestSparseSeedRejectsMissingOrForeignState(t *testing.T) {
	e, in := sparseGapInput(t)
	p, err := e.Project(in.Events, in.Prices, in.Now, 1000)
	if err != nil {
		t.Fatal(err)
	}
	state := SparseState{From: *p.From, Through: p.Through}
	for _, r := range p.Assets {
		state.Assets = append(state.Assets, CheckpointAsset{r.Asset, r.State})
	}
	for _, kind := range []string{"missing", "rules", "future", "negative"} {
		bad := state
		bad.Assets = append([]CheckpointAsset{}, state.Assets...)
		for i := range bad.Assets {
			if bad.Assets[i].Asset == "ETH" {
				switch kind {
				case "rules":
					bad.Assets[i].State.RulesDigest = ""
				case "future":
					bad.Assets[i].State.AsOf = in.Now
				case "negative":
					bad.Assets[i].State.Quantity = "-1"
				}
			}
		}
		if kind == "missing" {
			rows := bad.Assets[:0]
			for _, v := range bad.Assets {
				if v.Asset != "ETH" {
					rows = append(rows, v)
				}
			}
			bad.Assets = rows
		}
		if _, err := e.AnalyzeSparse(in, bad); err == nil {
			t.Fatal("invalid sparse seed accepted", kind)
		}
	}
}

func TestSparseDailyAndOrdinaryPriceAgeBoundariesDiffer(t *testing.T) {
	for _, age := range []struct {
		stamp string
		known bool
	}{{"2026-12-06T23:45:00Z", true}, {"2026-12-06T23:44:59Z", false}} {
		e, in := sparseGapInput(t)
		in.Prices[len(in.Prices)-1].ObservedAt = stamp(age.stamp)
		p, err := e.Project(in.Events, in.Prices, in.Now, 1000)
		if err != nil {
			t.Fatal(err)
		}
		state := SparseState{From: *p.From, Through: p.Through}
		for _, r := range p.Assets {
			state.Assets = append(state.Assets, CheckpointAsset{r.Asset, r.State})
		}
		got, err := e.AnalyzeSparse(in, state)
		if err != nil {
			t.Fatal(err)
		}
		want, err := e.Analyze(in)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatal("daily age behavior differs")
		}
		if (got.Summary.Closing != nil) != age.known || got.Positions.Equity != nil {
			t.Fatal("daily 900s vs ordinary 300s age mixed", age)
		}
		for _, p := range got.AssetDaily["BTC"] {
			assertAmount(t, p.PNL, "0")
			assertAmount(t, p.Rate, "0")
		}
	}
}

func TestM2AuditSparsePriceAgesAtOneMicrosecondResolution(t *testing.T) {
	for _, v := range []struct {
		observed, at              string
		dailyKnown, ordinaryKnown bool
	}{{"2026-12-06T23:59:00Z", "2026-12-07T00:04:00Z", true, true}, {"2026-12-06T23:59:00Z", "2026-12-07T00:04:00.000001Z", true, false}, {"2026-12-06T23:45:00Z", "2026-12-07T00:00:00Z", true, false}, {"2026-12-06T23:44:59.999999Z", "2026-12-07T00:00:00Z", false, false}} {
		e, in := sparseGapInput(t)
		in.Prices[len(in.Prices)-1].ObservedAt = stamp(v.observed)
		in.At = stamp(v.at)
		p, err := e.Project(in.Events, in.Prices, in.Now, 1000)
		if err != nil {
			t.Fatal(err)
		}
		state := SparseState{From: *p.From, Through: p.Through}
		for _, row := range p.Assets {
			state.Assets = append(state.Assets, CheckpointAsset{row.Asset, row.State})
		}
		got, err := e.AnalyzeSparse(in, state)
		if err != nil {
			t.Fatal(err)
		}
		full, err := e.Analyze(in)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, full) || (got.Summary.Closing != nil) != v.dailyKnown || (got.Positions.Equity != nil) != v.ordinaryKnown {
			t.Fatal("microsecond age boundary or null semantics changed", v)
		}
	}
}
