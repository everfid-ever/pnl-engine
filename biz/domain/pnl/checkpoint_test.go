package pnl

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func checkpointTail(p Projection, at time.Time) Projection {
	p.Assets = append([]AssetSnapshot{}, p.Assets...)
	assets := p.Assets[:0]
	for _, a := range p.Assets {
		if a.AsOf.After(at) {
			assets = append(assets, a)
		}
	}
	p.Assets = assets
	p.Trades = append([]TradeSnapshot{}, p.Trades...)
	trades := p.Trades[:0]
	for _, a := range p.Trades {
		if a.AsOf.After(at) {
			trades = append(trades, a)
		}
	}
	p.Trades = trades
	cps := []Checkpoint{}
	for _, cp := range p.Checkpoints {
		if cp.AsOf.After(at) {
			cps = append(cps, cp)
		}
	}
	p.Checkpoints = nil
	if len(cps) > 0 {
		p.Checkpoints = cps
	}
	return p
}
func roundTripCheckpoint(t *testing.T, cp Checkpoint) Checkpoint {
	t.Helper()
	b, err := json.Marshal(cp)
	if err != nil {
		t.Fatal(err)
	}
	var copy Checkpoint
	if err = json.Unmarshal(b, &copy); err != nil {
		t.Fatal(err)
	}
	return copy
}
func TestCheckpointContinuationMatchesExactFullReplay(t *testing.T) {
	e := multiEngine(t, contractRules(t))
	in := multiInput(t)
	full, err := e.Project(in.Events, in.Prices, in.Now, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Checkpoints) != 3 {
		t.Fatal("daily checkpoints missing")
	}
	for _, original := range full.Checkpoints {
		cp := roundTripCheckpoint(t, original)
		tail, err := e.ResumeProjection(in.Events, in.Prices, in.Now, 100, cp)
		if err != nil {
			t.Fatal(cp.AsOf, err)
		}
		if !reflect.DeepEqual(tail, checkpointTail(full, cp.AsOf)) {
			t.Fatal("exact state/PNL/link continuation differs", cp.AsOf)
		}
	}
	// Independent reference calculations verify that link products have the
	// checkpoint's frozen origin; an HTTP query may use a different origin.
	reportIn := in
	reportIn.From = *full.From
	report, err := e.Analyze(reportIn)
	if err != nil {
		t.Fatal(err)
	}
	last := full.Checkpoints[len(full.Checkpoints)-1]
	d, err := stateDecimal(*last.Links.Account)
	if err != nil {
		t.Fatal(err)
	}
	rate, _ := d.Sub(one())
	if report.Summary.CumulativeRate == nil || rate.Cmp(*report.Summary.CumulativeRate) != 0 {
		t.Fatal("account link differs")
	}
	for asset, product := range last.Links.Assets {
		rows := report.AssetDaily[asset]
		expected := rows[len(rows)-1].CumulativeRate
		if product == nil {
			if expected != nil {
				t.Fatal("lost known link", asset)
			}
			continue
		}
		value, err := stateDecimal(*product)
		if err != nil {
			t.Fatal(err)
		}
		rate, _ := value.Sub(one())
		if expected == nil || rate.Cmp(*expected) != 0 {
			t.Fatal("asset link differs", asset)
		}
	}
}
func TestCheckpointExactPrecisionAndUnknownValuationSurvive(t *testing.T) {
	rules := contractRules(t)
	rules.TradeAllocation.WeightsByBase["ETH"] = map[string]int64{"ETH-BTC": 1, "ETH-USDT": 2}
	e := multiEngine(t, rules)
	in := multiInput(t)
	in.Events = []Event{{ID: "tiny", Revision: 1, Type: Opening, OccurredAt: stamp("2026-12-08T09:00:00Z"), Sequence: 1, Opening: []Holding{{Asset: "ETH", Quantity: number("0.00000003"), BasisMode: Provided, TotalCost: amount(number("1"))}}}}
	in.Now = stamp("2026-12-11T12:00:00Z")
	full, err := e.Project(in.Events, in.Prices, in.Now, 100)
	if err != nil {
		t.Fatal(err)
	}
	long := false
	for _, cp := range full.Checkpoints {
		for _, tr := range cp.Trades {
			if len(tr.State.AllocatedFlows.InValue) > 70 {
				long = true
			}
		}
		tail, err := e.ResumeProjection(in.Events, in.Prices, in.Now, 100, roundTripCheckpoint(t, cp))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(tail, checkpointTail(full, cp.AsOf)) {
			t.Fatal("precision/null lost", cp.AsOf)
		}
	}
	if !long || full.Checkpoints[len(full.Checkpoints)-1].Links.Account != nil {
		t.Fatal("fixture must exercise exact allocation and unknown linked rate")
	}
}
func TestCheckpointTrustValidation(t *testing.T) {
	e := multiEngine(t, contractRules(t))
	in := multiInput(t)
	full, err := e.Project(in.Events, in.Prices, in.Now, 100)
	if err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*Checkpoint){
		"schema":             func(cp *Checkpoint) { cp.SchemaVersion++ },
		"projection_schema":  func(cp *Checkpoint) { cp.ProjectionSchema = 1 },
		"rules_version":      func(cp *Checkpoint) { cp.RulesVersion = "other" },
		"rules_digest":       func(cp *Checkpoint) { cp.RulesDigest = "bad" },
		"boundary":           func(cp *Checkpoint) { cp.AsOf = cp.AsOf.Add(time.Second) },
		"future":             func(cp *Checkpoint) { cp.AsOf = cp.AsOf.AddDate(0, 0, 10) },
		"coverage":           func(cp *Checkpoint) { cp.InputDigest = "bad" },
		"physical_count":     func(cp *Checkpoint) { cp.EventRecords++ },
		"cursor":             func(cp *Checkpoint) { cp.Cursor.Sequence++ },
		"effective_count":    func(cp *Checkpoint) { cp.EffectiveEvents++ },
		"dimension":          func(cp *Checkpoint) { cp.Assets = cp.Assets[1:] },
		"duplicate_asset":    func(cp *Checkpoint) { cp.Assets[0].Asset = cp.Assets[1].Asset },
		"link_dimension":     func(cp *Checkpoint) { delete(cp.Links.Assets, cp.Assets[0].Asset) },
		"rounded_value":      func(cp *Checkpoint) { s := "0.1"; cp.Assets[0].State.Value = &s },
		"noncanonical":       func(cp *Checkpoint) { cp.Assets[0].State.InValue = "01" },
		"exponent":           func(cp *Checkpoint) { cp.Assets[0].State.InValue = "1e3" },
		"negative_balance":   func(cp *Checkpoint) { cp.Assets[0].State.Quantity = "-1" },
		"oversized_number":   func(cp *Checkpoint) { cp.Assets[0].State.InValue = string(make([]byte, 1025)) },
		"missing_allocation": func(cp *Checkpoint) { cp.Trades[0].State.AllocatedFlows = nil },
		"fee_asset":          func(cp *Checkpoint) { cp.Trades[0].State.Fees["UNKNOWN"] = "0" },
		"price_provenance":   func(cp *Checkpoint) { cp.Prices[0].Revision++ },
	} {
		t.Run(name, func(t *testing.T) {
			cp := roundTripCheckpoint(t, full.Checkpoints[1])
			mutate(&cp)
			cp.Digest, _, err = CheckpointDigest(cp)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = e.ResumeProjection(in.Events, in.Prices, in.Now, 100, cp); err == nil {
				t.Fatal("invalid state accepted")
			}
		})
	}
	cp := roundTripCheckpoint(t, full.Checkpoints[1])
	cp.Digest = "corrupt"
	if _, err = e.ResumeProjection(in.Events, in.Prices, in.Now, 100, cp); err == nil {
		t.Fatal("bad checksum accepted")
	}
	// An immutable historical revision changes coverage, even when the resulting
	// financial effect is unchanged. VOID and price correction cannot reuse it.
	changed := append([]Event{}, in.Events...)
	v := changed[len(changed)-1]
	v.Revision++
	changed = append(changed, v)
	if _, err = e.ResumeProjection(changed, in.Prices, in.Now, 100, full.Checkpoints[1]); err == nil {
		t.Fatal("stale input accepted")
	}
	if _, err = e.ResumeProjection(nil, in.Prices, in.Now, 100, full.Checkpoints[1]); err == nil {
		t.Fatal("checkpoint resurrected empty input")
	}
}
func TestM1AndPriceOnlyKeepReferencePath(t *testing.T) {
	in := multiInput(t)
	e, err := New(DefaultRules())
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.Project(nil, nil, in.Now, 100)
	if err != nil || len(p.Checkpoints) != 0 {
		t.Fatal(err)
	}
	multi := multiEngine(t, contractRules(t))
	p, err = multi.Project(nil, in.Prices, in.Now, 100)
	if err != nil || len(p.Checkpoints) != 0 {
		t.Fatal("price-only created recovery point", err)
	}
}

func TestCheckpointBoundaryIsHalfOpenAndInputCoverageIsStable(t *testing.T) {
	e := multiEngine(t, contractRules(t))
	in := multiInput(t)
	boundary := stamp("2026-12-08T00:00:00Z")
	in.Events = append(in.Events, Event{ID: "at-boundary", Revision: 1, Type: TransferIn, OccurredAt: boundary, Sequence: 99, Transfer: &Holding{Asset: "USDT", Quantity: number("1"), BasisMode: Provided, TotalCost: amount(number("1"))}})
	in.Prices = append(in.Prices, Price{Asset: "ETH", ObservedAt: boundary, Revision: 1, Value: amount(number("100"))})
	full, err := e.Project(in.Events, in.Prices, in.Now, 100)
	if err != nil {
		t.Fatal(err)
	}
	cp := full.Checkpoints[1]
	if cp.EffectiveEvents != 1 || cp.Cursor == nil || cp.Cursor.ID != "opening" {
		t.Fatal("event at T entered prefix", cp.Cursor)
	}
	found := false
	for _, p := range cp.Prices {
		if p.Asset == "ETH" && p.At.Equal(boundary) {
			found = true
		}
	}
	if !found {
		t.Fatal("price at T excluded")
	}
	// Empty-vs-nil holdings and explicit-vs-default fees survive SQL normalization.
	for i := range in.Events {
		if len(in.Events[i].Opening) == 0 {
			in.Events[i].Opening = []Holding{}
		}
		if in.Events[i].Trade != nil && in.Events[i].Trade.FeeCategory == "" {
			v := *in.Events[i].Trade
			v.FeeCategory = "STANDARD"
			in.Events[i].Trade = &v
		}
	}
	tail, err := e.ResumeProjection(in.Events, in.Prices, in.Now, 100, cp)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tail, checkpointTail(full, cp.AsOf)) {
		t.Fatal("normalized coverage changed continuation")
	}
}
