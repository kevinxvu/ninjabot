package order

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	expaperwallet "github.com/rodrigo-brito/ninjabot/exchange/paperwallet"
	"github.com/rodrigo-brito/ninjabot/model"
	storagebuntdb "github.com/rodrigo-brito/ninjabot/storage/buntdb"
)

func TestPosition_Update(t *testing.T) {
	const buy, sell = "BUY", "SELL"
	tt := []struct {
		name           string
		side           model.SideType
		order          model.Order
		profit         float64
		profitValue    float64
		finished       bool
		wantSide       model.SideType
		wantAvg, wantQ float64
	}{
		{"sell most of a long", buy, model.Order{Side: sell, Price: 110, Quantity: 8}, 0.1, 80, false, buy, 100, 2},
		{"close a long", buy, model.Order{Side: sell, Price: 90, Quantity: 10}, -0.1, -100, true, buy, 100, 10},
		{"flip long to short", buy, model.Order{Side: sell, Price: 110, Quantity: 15}, 0.1, 100, false, sell, 110, 5},
		{"close a winning short", sell, model.Order{Side: buy, Price: 90, Quantity: 10}, 0.1, 100, true, sell, 100, 10},
		{"cover part of a losing short", sell, model.Order{Side: buy, Price: 110, Quantity: 4}, -0.1, -40, false, sell, 100, 6},
		{"sell with a fee", buy, model.Order{Side: sell, Price: 110, Quantity: 10, Fee: 10}, 0.09, 90, true, buy, 100, 10},
		{"dust left is a close", buy, model.Order{Side: sell, Price: 110, Quantity: 10 - 1e-12}, 0.1, 100, true, buy, 100, 10},
	}
	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			p := &Position{Side: tc.side, AvgPrice: 100, Quantity: 10}
			result, finished := p.Update(&tc.order)

			require.NotNil(t, result)
			require.Equal(t, tc.side, result.Side, "the result belongs to the closed side")
			require.InDelta(t, tc.profit, result.ProfitPercent, 1e-9)
			require.InDelta(t, tc.profitValue, result.ProfitValue, 1e-6)
			require.Equal(t, tc.finished, finished)
			require.Equal(t, tc.wantSide, p.Side)
			require.InDelta(t, tc.wantAvg, p.AvgPrice, 1e-9)
			require.InDelta(t, tc.wantQ, p.Quantity, 1e-9)
		})
	}
}

// With every position closed, realized profits must add up to the wallet's gain.
func TestController_ProfitMatchesWalletWithFees(t *testing.T) {
	const pair = "BTCUSDT"
	ctx := context.Background()
	storage, err := storagebuntdb.FromMemory()
	require.NoError(t, err)
	wallet := expaperwallet.NewPaperWallet(ctx, "USDT",
		expaperwallet.WithPaperAsset("USDT", 10000), expaperwallet.WithPaperFee(0.001, 0.002))
	controller := NewController(ctx, wallet, storage, NewOrderFeed())

	price := func(p float64) {
		wallet.OnCandle(model.Candle{Pair: pair, Time: time.Unix(0, 0), Close: p, High: p, Low: p, Complete: true})
		controller.UpdateOrders()
	}

	price(100)
	first, err := controller.CreateOrderMarket(model.SideTypeBuy, pair, 40)
	require.NoError(t, err)
	require.InDelta(t, 8, first.Fee, 1e-9)
	require.InDelta(t, 39.92, first.NetQuantity(), 1e-9)
	_, err = controller.CreateOrderOCO(model.SideTypeSell, pair, first.NetQuantity(), 110, 95, 95)
	require.NoError(t, err)

	price(104)
	second, err := controller.CreateOrderMarket(model.SideTypeBuy, pair, 30)
	require.NoError(t, err)
	_, err = controller.CreateOrderOCO(model.SideTypeSell, pair, second.NetQuantity(), 120, 98, 98)
	require.NoError(t, err)

	price(111) // first takes profit
	price(97)  // second stops out

	asset, quote, err := wallet.Position(pair)
	require.NoError(t, err)
	require.InDelta(t, 0, asset, 1e-9)
	require.Empty(t, controller.position)
	results := controller.Results[pair]
	require.Len(t, append(results.Win(), results.Lose()...), 2)
	require.InDelta(t, quote-10000, results.Profit(), 1e-6)
	// 0.2% taker on both buys and the stop, 0.1% maker on the take profit.
	require.InDelta(t, 8+6.24+39.92*110*0.001+29.94*98*0.002, wallet.FeesPaid(), 1e-6)
}

// Live exchanges may report a filled stop order without its stop price.
func TestPosition_StopFillWithoutStopPrice(t *testing.T) {
	position := Position{Side: model.SideTypeBuy, AvgPrice: 100, Quantity: 1}
	result, finished := position.Update(&model.Order{
		Side: model.SideTypeSell, Type: model.OrderTypeStopLossLimit, Price: 90, Quantity: 1,
	})
	require.True(t, finished)
	require.InDelta(t, -10, result.ProfitValue, 1e-9)
}

func TestSummary_String(t *testing.T) {
	report := summary{
		Pair:    "BTCUSDT",
		WinLong: []float64{1, 1}, WinLongPercent: []float64{0.1, 0.1},
		LoseLong: []float64{-1}, LoseLongPercent: []float64{-0.05},
	}
	require.Regexp(t, `Payoff\s+\|\s+2\.000`, report.String())
	require.Regexp(t, `Pr\.Fact\s+\|\s+4\.000`, report.String())
}
