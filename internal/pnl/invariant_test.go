package pnl

import (
	"fmt"
	"math/rand"
	"strconv"
	"testing"
	"time"
)

// An independent integer cash/coin ledger verifies economic conservation across
// interleaved fills. It does not reuse the calculator's averages or PNL formulas.
func TestCashAndCoinConservationAcrossTrades(t *testing.T) {
	for seed := int64(1); seed <= 5; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			cashBalance, coins := int64(10000), int64(0)
			events := []Event{cash("2026-12-08T09:00:00Z", "10000")}
			for i := 0; i < 100; i++ {
				price := int64(20 + rng.Intn(180))
				fee := int64(rng.Intn(2))
				side := "BUY"
				if coins > 0 && (rng.Intn(2) == 0 || cashBalance < price+fee) {
					side = "SELL"
					coins--
					cashBalance += price - fee
				} else if cashBalance >= price+fee {
					coins++
					cashBalance -= price + fee
				} else {
					continue
				}
				at := stamp("2026-12-08T10:00:00Z").Add(time.Duration(i) * time.Minute).Format(time.RFC3339)
				events = append(events, transaction(fmt.Sprintf("fill-%d", i), at, side, "1", strconv.FormatInt(price, 10), strconv.FormatInt(price, 10), strconv.FormatInt(fee, 10)))
			}
			r := calculate(t, baseInput(events, []Price{priceAt("2026-12-08T23:59:00Z", "150")}))
			assertAmount(t, amount(position(t, r, "BTC").Quantity), strconv.FormatInt(coins, 10))
			assertAmount(t, amount(position(t, r, "USDT").Quantity), strconv.FormatInt(cashBalance, 10))
			profit := strconv.FormatInt(cashBalance+coins*150-10000, 10)
			assertAmount(t, r.Summary.PNL, profit)
			assertAmount(t, r.TradeTotals.TotalPNL, profit)
		})
	}
}
