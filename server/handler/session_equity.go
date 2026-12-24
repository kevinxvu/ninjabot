package handler

import (
	"slices"
	"time"

	"github.com/rodrigo-brito/ninjabot/exchange"
	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/plot"
)

// timeValue is one point of an equity series.
type timeValue struct {
	Time  time.Time `json:"time"`
	Value float64   `json:"value"`
}

// sessionEquity values the session's wallet at the close of each chart candle,
// in the pair's quote asset. It replays the stored orders, so the curve covers
// every run of the session and stays available once it is stopped.
func sessionEquity(session *model.Session, candles []plot.Candle) (assets, equity []timeValue) {
	assets, equity = []timeValue{}, []timeValue{}
	base, quote := exchange.SplitAssetQuote(session.Pair)

	orders := slices.DeleteFunc(slices.Clone(session.Orders), func(order model.Order) bool {
		return order.Status != model.OrderStatusTypeFilled
	})
	slices.SortStableFunc(orders, func(a, b model.Order) int { return a.UpdatedAt.Compare(b.UpdatedAt) })

	// One candle before the start gives the curve its first point right away.
	duration, _ := timeframeDuration(session.Timeframe)
	from := session.CreatedAt.Add(-2 * duration)

	balances := map[string]float64{session.InitialAsset: session.InitialAmount}
	next := 0
	for _, candle := range candles {
		// Orders carry the open time of the candle that filled them.
		for next < len(orders) && !orders[next].UpdatedAt.After(candle.Time) {
			applyOrder(balances, orders[next])
			next++
		}
		if !candle.Time.After(from) {
			continue
		}
		held := balances[base] * candle.Close
		assets = append(assets, timeValue{Time: candle.Time, Value: held})
		equity = append(equity, timeValue{Time: candle.Time, Value: held + balances[quote]})
	}
	return assets, equity
}
