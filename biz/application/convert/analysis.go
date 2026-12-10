package convert

import (
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/dto"
	"github.com/everfid-ever/pnl-engine/biz/domain/pnl"
)

func (m *mapper) fromIssue(v pnl.Issue) dto.Issue {
	var r dto.Issue
	r.Asset = v.Asset
	r.At = v.At
	r.Reason = v.Reason
	return r
}

func (m *mapper) fromPosition(v pnl.Position) dto.Position {
	var r dto.Position
	r.Asset = v.Asset
	r.Quantity = m.amount(v.Quantity)
	if v.Value != nil {
		var v15 dto.Decimal
		v15 = m.amount(*v.Value)
		r.Value = &v15
	}
	if v.Mark != nil {
		var v16 dto.Decimal
		v16 = m.amount(*v.Mark)
		r.Mark = &v16
	}
	if v.MarkAt != nil {
		var v17 time.Time
		v17 = *v.MarkAt
		r.MarkAt = &v17
	}
	r.Status = v.Status
	return r
}

func (m *mapper) fromValuation(v pnl.Valuation) dto.Valuation {
	var r dto.Valuation
	r.At = v.At
	if v.Equity != nil {
		var v21 dto.Decimal
		v21 = m.amount(*v.Equity)
		r.Equity = &v21
	}
	if v.Items != nil {
		r.Items = make([]dto.Position, len(v.Items))
		for k22, item22 := range v.Items {
			var v22 dto.Position
			v22 = m.fromPosition(item22)
			r.Items[k22] = v22
		}
	}
	if v.Issues != nil {
		r.Issues = make([]dto.Issue, len(v.Issues))
		for k23, item23 := range v.Issues {
			var v23 dto.Issue
			v23 = m.fromIssue(item23)
			r.Issues[k23] = v23
		}
	}
	return r
}

func (m *mapper) fromDailyPoint(v pnl.DailyPoint) dto.DailyPoint {
	var r dto.DailyPoint
	r.Date = v.Date
	if v.Opening != nil {
		var v27 dto.Decimal
		v27 = m.amount(*v.Opening)
		r.Opening = &v27
	}
	if v.Closing != nil {
		var v28 dto.Decimal
		v28 = m.amount(*v.Closing)
		r.Closing = &v28
	}
	r.In = m.amount(v.In)
	r.Out = m.amount(v.Out)
	if v.PNL != nil {
		var v29 dto.Decimal
		v29 = m.amount(*v.PNL)
		r.PNL = &v29
	}
	if v.Rate != nil {
		var v30 dto.Decimal
		v30 = m.amount(*v.Rate)
		r.Rate = &v30
	}
	if v.CumulativeRate != nil {
		var v31 dto.Decimal
		v31 = m.amount(*v.CumulativeRate)
		r.CumulativeRate = &v31
	}
	if v.Issues != nil {
		r.Issues = make([]dto.Issue, len(v.Issues))
		for k32, item32 := range v.Issues {
			var v32 dto.Issue
			v32 = m.fromIssue(item32)
			r.Issues[k32] = v32
		}
	}
	return r
}

func (m *mapper) fromSummary(v pnl.Summary) dto.Summary {
	var r dto.Summary
	r.From = v.From
	r.To = v.To
	if v.Opening != nil {
		var v39 dto.Decimal
		v39 = m.amount(*v.Opening)
		r.Opening = &v39
	}
	if v.Closing != nil {
		var v40 dto.Decimal
		v40 = m.amount(*v.Closing)
		r.Closing = &v40
	}
	r.In = m.amount(v.In)
	r.Out = m.amount(v.Out)
	if v.PNL != nil {
		var v41 dto.Decimal
		v41 = m.amount(*v.PNL)
		r.PNL = &v41
	}
	if v.CumulativeRate != nil {
		var v42 dto.Decimal
		v42 = m.amount(*v.CumulativeRate)
		r.CumulativeRate = &v42
	}
	r.RateMethod = v.RateMethod
	if v.Issues != nil {
		r.Issues = make([]dto.Issue, len(v.Issues))
		for k43, item43 := range v.Issues {
			var v43 dto.Issue
			v43 = m.fromIssue(item43)
			r.Issues[k43] = v43
		}
	}
	return r
}

func (m *mapper) fromTradePNL(v pnl.TradePNL) dto.TradePNL {
	var r dto.TradePNL
	r.Asset = v.Asset
	r.Symbol = v.Symbol
	r.BuyQuantity = m.amount(v.BuyQuantity)
	if v.BuyValue != nil {
		var v49 dto.Decimal
		v49 = m.amount(*v.BuyValue)
		r.BuyValue = &v49
	}
	r.SellQuantity = m.amount(v.SellQuantity)
	r.SellValue = m.amount(v.SellValue)
	if v.AverageBuy != nil {
		var v50 dto.Decimal
		v50 = m.amount(*v.AverageBuy)
		r.AverageBuy = &v50
	}
	if v.AverageSell != nil {
		var v51 dto.Decimal
		v51 = m.amount(*v.AverageSell)
		r.AverageSell = &v51
	}
	r.Matched = m.amount(v.Matched)
	r.Holding = m.amount(v.Holding)
	if v.Fees != nil {
		r.Fees = make(map[string]dto.Decimal, len(v.Fees))
		for k52, item52 := range v.Fees {
			var v52 dto.Decimal
			v52 = m.amount(item52)
			r.Fees[k52] = v52
		}
	}
	r.FeeValue = m.amount(v.FeeValue)
	r.PTFeeValue = m.amount(v.PTFeeValue)
	if v.ClosingPNL != nil {
		var v53 dto.Decimal
		v53 = m.amount(*v.ClosingPNL)
		r.ClosingPNL = &v53
	}
	if v.UnrealizedPNL != nil {
		var v54 dto.Decimal
		v54 = m.amount(*v.UnrealizedPNL)
		r.UnrealizedPNL = &v54
	}
	if v.TotalPNL != nil {
		var v55 dto.Decimal
		v55 = m.amount(*v.TotalPNL)
		r.TotalPNL = &v55
	}
	if v.ROI != nil {
		var v56 dto.Decimal
		v56 = m.amount(*v.ROI)
		r.ROI = &v56
	}
	if v.DilutedCost != nil {
		var v57 dto.Decimal
		v57 = m.amount(*v.DilutedCost)
		r.DilutedCost = &v57
	}
	if v.LastPrice != nil {
		var v58 dto.Decimal
		v58 = m.amount(*v.LastPrice)
		r.LastPrice = &v58
	}
	if v.Issues != nil {
		r.Issues = make([]dto.Issue, len(v.Issues))
		for k59, item59 := range v.Issues {
			var v59 dto.Issue
			v59 = m.fromIssue(item59)
			r.Issues[k59] = v59
		}
	}
	return r
}

func (m *mapper) fromTradeTotals(v pnl.TradeTotals) dto.TradeTotals {
	var r dto.TradeTotals
	if v.BuyValue != nil {
		var v71 dto.Decimal
		v71 = m.amount(*v.BuyValue)
		r.BuyValue = &v71
	}
	r.SellValue = m.amount(v.SellValue)
	r.FeeValue = m.amount(v.FeeValue)
	r.PTFeeValue = m.amount(v.PTFeeValue)
	if v.ClosingPNL != nil {
		var v72 dto.Decimal
		v72 = m.amount(*v.ClosingPNL)
		r.ClosingPNL = &v72
	}
	if v.UnrealizedPNL != nil {
		var v73 dto.Decimal
		v73 = m.amount(*v.UnrealizedPNL)
		r.UnrealizedPNL = &v73
	}
	if v.TotalPNL != nil {
		var v74 dto.Decimal
		v74 = m.amount(*v.TotalPNL)
		r.TotalPNL = &v74
	}
	if v.ROI != nil {
		var v75 dto.Decimal
		v75 = m.amount(*v.ROI)
		r.ROI = &v75
	}
	return r
}

func (m *mapper) fromAllocation(v pnl.Allocation) dto.Allocation {
	var r dto.Allocation
	r.Asset = v.Asset
	if v.Value != nil {
		var v81 dto.Decimal
		v81 = m.amount(*v.Value)
		r.Value = &v81
	}
	if v.Ratio != nil {
		var v82 dto.Decimal
		v82 = m.amount(*v.Ratio)
		r.Ratio = &v82
	}
	return r
}

func (m *mapper) fromBenchmark(v pnl.Benchmark) dto.Benchmark {
	var r dto.Benchmark
	if v.StartPrice != nil {
		var v85 dto.Decimal
		v85 = m.amount(*v.StartPrice)
		r.StartPrice = &v85
	}
	if v.EndPrice != nil {
		var v86 dto.Decimal
		v86 = m.amount(*v.EndPrice)
		r.EndPrice = &v86
	}
	if v.Rate != nil {
		var v87 dto.Decimal
		v87 = m.amount(*v.Rate)
		r.Rate = &v87
	}
	if v.Issues != nil {
		r.Issues = make([]dto.Issue, len(v.Issues))
		for k88, item88 := range v.Issues {
			var v88 dto.Issue
			v88 = m.fromIssue(item88)
			r.Issues[k88] = v88
		}
	}
	return r
}

func FromReport(v pnl.Report) (dto.Report, error) {
	m := new(mapper)
	r := m.fromReport(v)
	return r, m.err
}

func (m *mapper) fromReport(v pnl.Report) dto.Report {
	var r dto.Report
	r.RulesVersion = v.RulesVersion
	r.AssetBasis = v.AssetBasis
	r.TradeBasis = v.TradeBasis
	r.Positions = m.fromValuation(v.Positions)
	r.Summary = m.fromSummary(v.Summary)
	if v.Daily != nil {
		r.Daily = make([]dto.DailyPoint, len(v.Daily))
		for k93, item93 := range v.Daily {
			var v93 dto.DailyPoint
			v93 = m.fromDailyPoint(item93)
			r.Daily[k93] = v93
		}
	}
	if v.AssetDaily != nil {
		r.AssetDaily = make(map[string][]dto.DailyPoint, len(v.AssetDaily))
		for k94, item94 := range v.AssetDaily {
			var v94 []dto.DailyPoint
			if item94 != nil {
				v94 = make([]dto.DailyPoint, len(item94))
				for k95, item95 := range item94 {
					var v95 dto.DailyPoint
					v95 = m.fromDailyPoint(item95)
					v94[k95] = v95
				}
			}
			r.AssetDaily[k94] = v94
		}
	}
	if v.Trades != nil {
		r.Trades = make([]dto.TradePNL, len(v.Trades))
		for k96, item96 := range v.Trades {
			var v96 dto.TradePNL
			v96 = m.fromTradePNL(item96)
			r.Trades[k96] = v96
		}
	}
	r.TradeTotals = m.fromTradeTotals(v.TradeTotals)
	if v.Allocation != nil {
		r.Allocation = make([]dto.Allocation, len(v.Allocation))
		for k97, item97 := range v.Allocation {
			var v97 dto.Allocation
			v97 = m.fromAllocation(item97)
			r.Allocation[k97] = v97
		}
	}
	r.BTC = m.fromBenchmark(v.BTC)
	return r
}
