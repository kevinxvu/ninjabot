package plot

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	expaperwallet "github.com/rodrigo-brito/ninjabot/exchange/paperwallet"
	"github.com/rodrigo-brito/ninjabot/model"
)

// The web app reads the chart and wallet while a bot is still writing to them.
// Unsynchronized map access there is a fatal error that no recover can catch.
func TestChartReadsWhileBotRuns(t *testing.T) {
	const pair = "BTCUSDT"
	wallet := expaperwallet.NewPaperWallet(context.Background(), "USDT", expaperwallet.WithPaperAsset("USDT", 1e6))
	chart, err := NewChart(WithPaperWallet(wallet))
	require.NoError(t, err)

	done := make(chan struct{})
	errs := make(chan error, 1)
	go func() {
		defer close(done)
		for i := 0; i < 500; i++ {
			candle := model.Candle{Pair: pair, Time: time.Unix(int64(i)*60, 0), Close: 100, Complete: true}
			wallet.OnCandle(candle)
			chart.OnCandle(candle)
			order, err := wallet.CreateOrderMarket(model.SideTypeBuy, pair, 1)
			if err != nil {
				errs <- err
				return
			}
			order.ID = order.ExchangeID
			chart.OnOrder(order)
		}
		chart.Reset()
	}()

	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		chart.EquityValuesByPair(pair)
		chart.ShapesByPair(pair)
		chart.OrderStringByPair(pair)
		chart.CandlesByPair(pair)
		wallet.MaxDrawdown()
		wallet.AvgLongPrice(pair)
		wallet.Pairs()
		_, _ = wallet.Order(pair, 1)
		_, err := wallet.Account()
		require.NoError(t, err)
	}
	require.Empty(t, errs)
}
