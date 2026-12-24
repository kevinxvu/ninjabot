package paperwallet

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	xch "github.com/rodrigo-brito/ninjabot/exchange"
	"github.com/rodrigo-brito/ninjabot/model"
)

func TestPaperWallet_Funds(t *testing.T) {
	t.Run("simple lock limit", func(t *testing.T) {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
		_, err := wallet.CreateOrderLimit(model.SideTypeBuy, "BTCUSDT", 1, 100)
		require.NoError(t, err)
		require.Equal(t, 0.0, wallet.assets["USDT"].Free)
		require.Equal(t, 100.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 0.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	})

	t.Run("simple buy market", func(t *testing.T) {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
		wallet.lastCandle["BTCUSDT"] = model.Candle{Pair: "BTCUSDT", Close: 100}
		_, err := wallet.CreateOrderMarket(model.SideTypeBuy, "BTCUSDT", 1)
		require.NoError(t, err)
		require.Equal(t, 0.0, wallet.assets["USDT"].Free)
		require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 1.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	})

	t.Run("simple short market", func(t *testing.T) {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
		wallet.lastCandle["BTCUSDT"] = model.Candle{Pair: "BTCUSDT", Close: 100}
		_, err := wallet.CreateOrderMarket(model.SideTypeSell, "BTCUSDT", 1)
		require.NoError(t, err)
		require.Equal(t, 0.0, wallet.assets["USDT"].Free)
		require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
		require.Equal(t, -1.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	})

	t.Run("simple short limit", func(t *testing.T) {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
		_, err := wallet.CreateOrderLimit(model.SideTypeSell, "BTCUSDT", 1, 100)
		require.NoError(t, err)
		require.Equal(t, 0.0, wallet.assets["USDT"].Free)
		require.Equal(t, 100.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 0.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	})

	t.Run("invert position long to short", func(t *testing.T) {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("BTC", 1), WithPaperAsset("USDT", 100))
		wallet.avgLongPrice["BTCUSDT"] = 100

		wallet.lastCandle["BTCUSDT"] = model.Candle{Pair: "BTCUSDT", Close: 100}
		_, err := wallet.CreateOrderMarket(model.SideTypeSell, "BTCUSDT", 2)
		require.NoError(t, err)
		require.Equal(t, 100.0, wallet.assets["USDT"].Free)
		require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
		require.Equal(t, -1.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	})

	t.Run("invert position short to long", func(t *testing.T) {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("BTC", -1), WithPaperAsset("USDT", 100))
		wallet.avgShortPrice["BTCUSDT"] = 100

		wallet.lastCandle["BTCUSDT"] = model.Candle{Pair: "BTCUSDT", Close: 150}
		_, err := wallet.CreateOrderMarket(model.SideTypeBuy, "BTCUSDT", 2)
		require.NoError(t, err)
		require.Equal(t, 0.0, wallet.assets["USDT"].Free)
		require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 1.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	})
}

func TestPaperWallet_OrderLimit(t *testing.T) {
	t.Run("normal order", func(t *testing.T) {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
		order, err := wallet.CreateOrderLimit(model.SideTypeBuy, "BTCUSDT", 1, 100)
		require.NoError(t, err)

		// create order and lock values
		require.Len(t, wallet.orders, 1)
		require.Equal(t, 1.0, order.Quantity)
		require.Equal(t, 100.0, order.Price)
		require.Equal(t, 0.0, wallet.assets["USDT"].Free)
		require.Equal(t, 100.0, wallet.assets["USDT"].Lock)

		// a new candle should execute order and unlock values
		wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 100})
		require.Equal(t, model.OrderStatusTypeFilled, wallet.orders[0].Status)
		require.Equal(t, 0.0, wallet.assets["USDT"].Free)
		require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 1.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
		require.Equal(t, 100.0, wallet.avgLongPrice["BTCUSDT"])

		// try to buy again without funds
		order, err = wallet.CreateOrderLimit(model.SideTypeBuy, "BTCUSDT", 1, 100)
		require.Empty(t, order)
		require.Equal(t, &xch.OrderError{
			Err:      xch.ErrInsufficientFunds,
			Pair:     "BTCUSDT",
			Quantity: 1,
		}, err)

		// try to sell and profit 100 USDT
		order, err = wallet.CreateOrderLimit(model.SideTypeSell, "BTCUSDT", 1, 200)
		require.NoError(t, err)
		require.Len(t, wallet.orders, 2)
		require.Equal(t, 1.0, order.Quantity)
		require.Equal(t, 200.0, order.Price)
		require.Equal(t, 0.0, wallet.assets["USDT"].Free)
		require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 0.0, wallet.assets["BTC"].Free)
		require.Equal(t, 1.0, wallet.assets["BTC"].Lock)

		// a new candle should execute order and unlock values
		wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 200, High: 200})
		require.Equal(t, model.OrderStatusTypeFilled, wallet.orders[1].Status)
		require.Equal(t, 200.0, wallet.assets["USDT"].Free)
		require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 0.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	})

	t.Run("multiple pending orders", func(t *testing.T) {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
		wallet.lastCandle["BTCUSDT"] = model.Candle{Close: 10}

		order, err := wallet.CreateOrderLimit(model.SideTypeBuy, "BTCUSDT", 1, 10)
		require.NoError(t, err)
		require.NotEmpty(t, order)

		require.Equal(t, 90.0, wallet.assets["USDT"].Free)
		require.Equal(t, 10.0, wallet.assets["USDT"].Lock)

		order, err = wallet.CreateOrderLimit(model.SideTypeBuy, "BTCUSDT", 1, 20)
		require.NoError(t, err)
		require.NotEmpty(t, order)

		require.Equal(t, 70.0, wallet.assets["USDT"].Free)
		require.Equal(t, 30.0, wallet.assets["USDT"].Lock)

		order, err = wallet.CreateOrderLimit(model.SideTypeBuy, "BTCUSDT", 1, 50)
		require.NoError(t, err)
		require.NotEmpty(t, order)

		require.Equal(t, 20.0, wallet.assets["USDT"].Free)
		require.Equal(t, 80.0, wallet.assets["USDT"].Lock)

		// should execute two orders and keep one pending
		wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 15, Low: 15})
		require.Equal(t, 20.0, wallet.assets["USDT"].Free)
		require.Equal(t, 10.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
		require.Equal(t, 2.0, wallet.assets["BTC"].Free)
		require.Equal(t, 35.0, wallet.avgLongPrice["BTCUSDT"])
		require.Equal(t, model.OrderStatusTypeNew, wallet.orders[0].Status)
		require.Equal(t, model.OrderStatusTypeFilled, wallet.orders[1].Status)
		require.Equal(t, model.OrderStatusTypeFilled, wallet.orders[2].Status)

		// sell all bitcoin position
		order, err = wallet.CreateOrderLimit(model.SideTypeSell, "BTCUSDT", 2, 40)
		require.NoError(t, err)
		require.NotEmpty(t, order)

		require.Equal(t, 20.0, wallet.assets["USDT"].Free)
		require.Equal(t, 10.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 0.0, wallet.assets["BTC"].Free)
		require.Equal(t, 2.0, wallet.assets["BTC"].Lock)

		wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 50, High: 50, Low: 50})
		require.Equal(t, 0.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
		require.Equal(t, 100.0, wallet.assets["USDT"].Free)
		require.Equal(t, 10.0, wallet.assets["USDT"].Lock)

		// execute old buy position
		wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 9, High: 9})
		require.Equal(t, 1.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
		require.Equal(t, 100.0, wallet.assets["USDT"].Free)
		require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 10.0, wallet.avgLongPrice["BTCUSDT"])
	})

	t.Run("cancel buy order before executing", func(t *testing.T) {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
		order, err := wallet.CreateOrderLimit(model.SideTypeBuy, "BTCUSDT", 1, 100)
		require.NoError(t, err)

		// create order and lock values
		require.Len(t, wallet.orders, 1)
		require.Equal(t, 1.0, order.Quantity)
		require.Equal(t, 100.0, order.Price)
		require.Equal(t, 0.0, wallet.assets["USDT"].Free)
		require.Equal(t, 100.0, wallet.assets["USDT"].Lock)

		// cancel limit order and it should unlock funds
		err = wallet.Cancel(order)
		require.NoError(t, err)

		require.Equal(t, model.OrderStatusTypeCanceled, wallet.orders[0].Status)
		require.Equal(t, 100.0, wallet.assets["USDT"].Free)
		require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 0.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	})

	t.Run("cancel sell order before executing", func(t *testing.T) {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
		order, err := wallet.CreateOrderLimit(model.SideTypeSell, "BTCUSDT", 1, 100)
		require.NoError(t, err)

		// create order and lock values
		require.Len(t, wallet.orders, 1)
		require.Equal(t, 1.0, order.Quantity)
		require.Equal(t, 100.0, order.Price)
		require.Equal(t, 0.0, wallet.assets["USDT"].Free)
		require.Equal(t, 100.0, wallet.assets["USDT"].Lock)

		// cancel limit order and it should unlock funds
		err = wallet.Cancel(order)
		require.NoError(t, err)

		require.Equal(t, model.OrderStatusTypeCanceled, wallet.orders[0].Status)
		require.Equal(t, 100.0, wallet.assets["USDT"].Free)
		require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 0.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	})
}

func TestPaperWallet_OrderMarket(t *testing.T) {
	wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
	wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 50})
	order, err := wallet.CreateOrderMarket(model.SideTypeBuy, "BTCUSDT", 1)
	require.NoError(t, err)

	// create buy order
	require.Len(t, wallet.orders, 1)
	require.Equal(t, model.OrderStatusTypeFilled, order.Status)
	require.Equal(t, 1.0, order.Quantity)
	require.Equal(t, 50.0, order.Price)
	require.Equal(t, 50.0, wallet.assets["USDT"].Free)
	require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
	require.Equal(t, 1.0, wallet.assets["BTC"].Free)
	require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	require.Equal(t, 50.0, wallet.avgLongPrice["BTCUSDT"])

	// insufficient funds
	order, err = wallet.CreateOrderMarket(model.SideTypeBuy, "BTCUSDT", 100)
	require.Equal(t, &xch.OrderError{
		Err:      xch.ErrInsufficientFunds,
		Pair:     "BTCUSDT",
		Quantity: 100}, err)
	require.Empty(t, order)

	// sell
	wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 100})
	order, err = wallet.CreateOrderMarket(model.SideTypeSell, "BTCUSDT", 1)
	require.NoError(t, err)
	require.Equal(t, 1.0, order.Quantity)
	require.Equal(t, 100.0, order.Price)
	require.Equal(t, 150.0, wallet.assets["USDT"].Free)
	require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
	require.Equal(t, 0.0, wallet.assets["BTC"].Free)
	require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	require.Equal(t, 50.0, wallet.avgLongPrice["BTCUSDT"])
}

func TestPaperWallet_OrderOCO(t *testing.T) {
	wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 50))
	wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 50})
	_, err := wallet.CreateOrderMarket(model.SideTypeBuy, "BTCUSDT", 1)
	require.NoError(t, err)

	orders, err := wallet.CreateOrderOCO(model.SideTypeSell, "BTCUSDT", 1, 100, 40, 39)
	require.NoError(t, err)

	// create buy order
	require.Len(t, wallet.orders, 3)
	require.Equal(t, model.OrderStatusTypeNew, orders[0].Status)
	require.Equal(t, model.OrderStatusTypeNew, orders[1].Status)
	require.Equal(t, 1.0, orders[0].Quantity)
	require.Equal(t, 1.0, orders[1].Quantity)

	require.Equal(t, 0.0, wallet.assets["USDT"].Free)
	require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
	require.Equal(t, 0.0, wallet.assets["BTC"].Free)
	require.Equal(t, 1.0, wallet.assets["BTC"].Lock)

	// insufficient funds
	orders, err = wallet.CreateOrderOCO(model.SideTypeSell, "BTCUSDT", 1, 100, 40, 39)
	require.Equal(t, &xch.OrderError{
		Err:      xch.ErrInsufficientFunds,
		Pair:     "BTCUSDT",
		Quantity: 1}, err)
	require.Nil(t, orders)

	// execute stop and cancel target
	wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 30})
	require.Equal(t, 40.0, wallet.assets["USDT"].Free)
	require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
	require.Equal(t, 0.0, wallet.assets["BTC"].Free)
	require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
	require.Equal(t, wallet.orders[1].Status, model.OrderStatusTypeCanceled)
	require.Equal(t, wallet.orders[2].Status, model.OrderStatusTypeFilled)
}

func TestPaperWallet_Order(t *testing.T) {
	wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
	expectOrder, err := wallet.CreateOrderMarket(model.SideTypeBuy, "BTCUSDT", 1)
	require.NoError(t, err)
	require.Equal(t, int64(1), expectOrder.ExchangeID)

	order, err := wallet.Order("BTCUSDT", expectOrder.ExchangeID)
	require.NoError(t, err)
	require.Equal(t, expectOrder, order)
}

func TestPaperWallet_MaxDrawndown(t *testing.T) {
	tt := []struct {
		name   string
		values []AssetValue
		result float64
		start  time.Time
		end    time.Time
	}{
		{
			name: "down only",
			values: []AssetValue{
				{Time: time.Date(2019, time.January, 1, 0, 0, 0, 0, time.UTC), Value: 10},
				{Time: time.Date(2019, time.January, 2, 0, 0, 0, 0, time.UTC), Value: 5},
			},
			result: -0.5,
			start:  time.Date(2019, time.January, 1, 0, 0, 0, 0, time.UTC),
			end:    time.Date(2019, time.January, 2, 0, 0, 0, 0, time.UTC),
		},
		{
			name:   "single value",
			values: []AssetValue{{Time: time.Date(2019, time.January, 1, 0, 0, 0, 0, time.UTC), Value: 10}},
			result: 0,
		},
		{
			name: "only up",
			values: []AssetValue{
				{Time: time.Date(2019, time.January, 1, 0, 0, 0, 0, time.UTC), Value: 10},
				{Time: time.Date(2019, time.January, 2, 0, 0, 0, 0, time.UTC), Value: 12},
				{Time: time.Date(2019, time.January, 3, 0, 0, 0, 0, time.UTC), Value: 15},
			},
			result: 0,
		},
		{
			name: "up and down",
			values: []AssetValue{
				{Time: time.Date(2019, time.January, 1, 0, 0, 0, 0, time.UTC), Value: 1},
				{Time: time.Date(2019, time.January, 2, 0, 0, 0, 0, time.UTC), Value: 10},
				{Time: time.Date(2019, time.January, 3, 0, 0, 0, 0, time.UTC), Value: 5},
			},
			result: -0.5,
			start:  time.Date(2019, time.January, 2, 0, 0, 0, 0, time.UTC),
			end:    time.Date(2019, time.January, 3, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "down and up",
			values: []AssetValue{
				{Time: time.Date(2019, time.January, 1, 0, 0, 0, 0, time.UTC), Value: 4},
				{Time: time.Date(2019, time.January, 2, 0, 0, 0, 0, time.UTC), Value: 5},
				{Time: time.Date(2019, time.January, 3, 0, 0, 0, 0, time.UTC), Value: 4},
				{Time: time.Date(2019, time.January, 4, 0, 0, 0, 0, time.UTC), Value: 3},
				{Time: time.Date(2019, time.January, 5, 0, 0, 0, 0, time.UTC), Value: 4},
				{Time: time.Date(2019, time.January, 6, 0, 0, 0, 0, time.UTC), Value: 5},
				{Time: time.Date(2019, time.January, 7, 0, 0, 0, 0, time.UTC), Value: 6},
				{Time: time.Date(2019, time.January, 8, 0, 0, 0, 0, time.UTC), Value: 7},
				{Time: time.Date(2019, time.January, 9, 0, 0, 0, 0, time.UTC), Value: 6},
			},
			result: -0.4,
			start:  time.Date(2019, time.January, 2, 0, 0, 0, 0, time.UTC),
			end:    time.Date(2019, time.January, 4, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "two drawn downs",
			values: []AssetValue{
				{Time: time.Date(2019, time.January, 1, 0, 0, 0, 0, time.UTC), Value: 1},
				{Time: time.Date(2019, time.January, 2, 0, 0, 0, 0, time.UTC), Value: 5},
				{Time: time.Date(2019, time.January, 3, 0, 0, 0, 0, time.UTC), Value: 4},
				{Time: time.Date(2019, time.January, 4, 0, 0, 0, 0, time.UTC), Value: 7},
				{Time: time.Date(2019, time.January, 5, 0, 0, 0, 0, time.UTC), Value: 8},
				{Time: time.Date(2019, time.January, 6, 0, 0, 0, 0, time.UTC), Value: 4},
				{Time: time.Date(2019, time.January, 7, 0, 0, 0, 0, time.UTC), Value: 5},
				{Time: time.Date(2019, time.January, 8, 0, 0, 0, 0, time.UTC), Value: 2},
				{Time: time.Date(2019, time.January, 9, 0, 0, 0, 0, time.UTC), Value: 3},
			},
			result: -0.75,
			start:  time.Date(2019, time.January, 5, 0, 0, 0, 0, time.UTC),
			end:    time.Date(2019, time.January, 8, 0, 0, 0, 0, time.UTC),
		},
		{
			name: "largest percentage, not largest amount",
			values: []AssetValue{
				{Time: time.Date(2019, time.January, 1, 0, 0, 0, 0, time.UTC), Value: 100},
				{Time: time.Date(2019, time.January, 2, 0, 0, 0, 0, time.UTC), Value: 50},
				{Time: time.Date(2019, time.January, 3, 0, 0, 0, 0, time.UTC), Value: 1000},
				{Time: time.Date(2019, time.January, 4, 0, 0, 0, 0, time.UTC), Value: 900},
			},
			result: -0.5,
			start:  time.Date(2019, time.January, 1, 0, 0, 0, 0, time.UTC),
			end:    time.Date(2019, time.January, 2, 0, 0, 0, 0, time.UTC),
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			wallet := PaperWallet{
				equityValues: tc.values,
			}

			max, start, end := wallet.MaxDrawdown()
			require.Equal(t, tc.result, max)
			require.Equal(t, tc.start, start)
			require.Equal(t, tc.end, end)
		})
	}
}

func TestPaperWallet_AssetsInfo(t *testing.T) {
	wallet := PaperWallet{}
	info := wallet.AssetsInfo("BTCUSDT")
	require.Equal(t, info.QuotePrecision, 8)
	require.Equal(t, info.BaseAsset, "BTC")
	require.Equal(t, info.QuoteAsset, "USDT")
}

func TestPaperWallet_CreateOrderStop(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
		wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 100})
		_, err := wallet.CreateOrderMarket(model.SideTypeBuy, "BTCUSDT", 1)
		require.NoError(t, err)

		order, err := wallet.CreateOrderStop("BTCUSDT", 1, 50)
		require.NoError(t, err)

		// create order and lock values
		require.Len(t, wallet.orders, 2)
		require.Equal(t, 1.0, order.Quantity)
		require.Equal(t, 50.0, order.Price)
		require.Equal(t, 50.0, *order.Stop)
		require.Equal(t, 0.0, wallet.assets["BTC"].Free)
		require.Equal(t, 1.0, wallet.assets["BTC"].Lock)

		// a new candle should execute order and unlock values
		wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 40})
		require.Equal(t, model.OrderStatusTypeFilled, wallet.orders[1].Status)
		require.Equal(t, 50.0, wallet.assets["USDT"].Free)
		require.Equal(t, 0.0, wallet.assets["USDT"].Lock)
		require.Equal(t, 0.0, wallet.assets["BTC"].Free)
		require.Equal(t, 0.0, wallet.assets["BTC"].Lock)
		require.Equal(t, 100.0, wallet.avgLongPrice["BTCUSDT"])
	})
}

func TestUpdateAveragePrice(t *testing.T) {
	t.Run("long", func(t *testing.T) {
		wallet := NewPaperWallet(
			context.Background(),
			"USDT",
			WithPaperAsset("BTC", 0),
			WithPaperAsset("USDT", 100),
		)

		tt := []struct {
			name     string
			quantity float64
			price    float64
			avgPrice float64
		}{
			{
				name:     "first order",
				quantity: 1,
				price:    100,
				avgPrice: 100,
			},
			{
				name:     "second order",
				quantity: 1,
				price:    50,
				avgPrice: 75,
			},
			{
				name:     "third order",
				quantity: 2,
				price:    101,
				avgPrice: 88,
			},
		}

		for _, tc := range tt {
			t.Run(tc.name, func(t *testing.T) {
				wallet.updateAveragePrice(model.SideTypeBuy, "BTCUSDT", tc.quantity, tc.price)
				require.Equal(t, tc.avgPrice, wallet.avgLongPrice["BTCUSDT"])
				wallet.assets["BTC"].Free += tc.quantity
			})
		}
	})

	t.Run("short", func(t *testing.T) {
		wallet := NewPaperWallet(
			context.Background(),
			"USDT",
			WithPaperAsset("BTC", 0),
			WithPaperAsset("USDT", 100),
		)

		tt := []struct {
			name     string
			quantity float64
			price    float64
			avgPrice float64
		}{
			{
				name:     "first order",
				quantity: 1,
				price:    100,
				avgPrice: 100,
			},
			{
				name:     "second order",
				quantity: 1,
				price:    50,
				avgPrice: 75,
			},
			{
				name:     "third order",
				quantity: 2,
				price:    101,
				avgPrice: 88,
			},
		}

		for _, tc := range tt {
			t.Run(tc.name, func(t *testing.T) {
				wallet.updateAveragePrice(model.SideTypeSell, "BTCUSDT", tc.quantity, tc.price)
				require.Equal(t, tc.avgPrice, wallet.avgShortPrice["BTCUSDT"])
				wallet.assets["BTC"].Free -= tc.quantity
			})
		}
	})

	t.Run("mixed order", func(t *testing.T) {
		wallet := NewPaperWallet(
			context.Background(),
			"USDT",
			WithPaperAsset("BTC", 0),
			WithPaperAsset("USDT", 100),
		)

		tt := []struct {
			name          string
			side          model.SideType
			quantity      float64
			price         float64
			avgLongPrice  float64
			avgShortPrice float64
		}{
			{
				name:         "first buy order",
				side:         model.SideTypeBuy,
				quantity:     1,
				price:        100,
				avgLongPrice: 100,
			},
			{
				name:         "second buy order",
				side:         model.SideTypeBuy,
				quantity:     1,
				price:        50,
				avgLongPrice: 75,
			},
			{
				name:         "sell half",
				side:         model.SideTypeSell,
				quantity:     1,
				price:        50,
				avgLongPrice: 75,
			},
			{
				name:          "long to short",
				side:          model.SideTypeSell,
				quantity:      2,
				price:         100,
				avgLongPrice:  75,
				avgShortPrice: 100,
			},
			{
				name:          "back to long",
				side:          model.SideTypeBuy,
				quantity:      2,
				price:         50,
				avgLongPrice:  50,
				avgShortPrice: 100,
			},
		}

		for _, tc := range tt {
			t.Run(tc.name, func(t *testing.T) {
				wallet.updateAveragePrice(tc.side, "BTCUSDT", tc.quantity, tc.price)
				require.Equal(t, tc.avgLongPrice, wallet.avgLongPrice["BTCUSDT"])
				require.Equal(t, tc.avgShortPrice, wallet.avgShortPrice["BTCUSDT"])
				if tc.side == model.SideTypeBuy {
					wallet.assets["BTC"].Free += tc.quantity
				} else {
					wallet.assets["BTC"].Free -= tc.quantity
				}
			})
		}
	})
}

func TestPaperWallet_OCOCandleReachesBothLegs(t *testing.T) {
	const pair = "BTCUSDT"
	tt := []struct {
		name            string
		open, high, low float64
		wantType        model.OrderType
		wantQuote       float64
	}{
		{"both levels: assume the stop", 100, 111, 94, model.OrderTypeStopLoss, 95},
		{"opens above the take profit", 112, 113, 94, model.OrderTypeLimitMaker, 110},
		{"only the take profit", 100, 111, 96, model.OrderTypeLimitMaker, 110},
		{"only the stop", 100, 109, 94, model.OrderTypeStopLoss, 95},
	}
	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 100))
			wallet.OnCandle(model.Candle{Pair: pair, Close: 100})
			_, err := wallet.CreateOrderMarket(model.SideTypeBuy, pair, 1)
			require.NoError(t, err)
			legs, err := wallet.CreateOrderOCO(model.SideTypeSell, pair, 1, 110, 95, 95)
			require.NoError(t, err)

			wallet.OnCandle(model.Candle{Pair: pair, Open: tc.open, High: tc.high, Low: tc.low, Close: 100})

			for _, leg := range legs {
				order, err := wallet.Order(pair, leg.ExchangeID)
				require.NoError(t, err)
				want := model.OrderStatusTypeCanceled
				if order.Type == tc.wantType {
					want = model.OrderStatusTypeFilled
				}
				require.Equal(t, want, order.Status, order.Type)
			}
			asset, quote, err := wallet.Position(pair)
			require.NoError(t, err)
			require.Zero(t, asset)
			require.Equal(t, tc.wantQuote, quote)
		})
	}
}

// flat is a complete candle that traded at a single price.
func flat(price float64) model.Candle {
	return model.Candle{Pair: "BTCUSDT", Open: price, High: price, Low: price, Close: price, Complete: true}
}

func requireWallet(t *testing.T, wallet *PaperWallet, asset, quote, equity float64) {
	t.Helper()
	require.Equal(t, assetInfo{Free: asset}, *wallet.assets["BTC"])
	require.Equal(t, assetInfo{Free: quote}, *wallet.assets["USDT"])
	require.Equal(t, equity, wallet.equityValues[len(wallet.equityValues)-1].Value)
	require.Empty(t, wallet.locks)
}

func TestPaperWallet_Short(t *testing.T) {
	newWallet := func(btc float64) *PaperWallet {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 1000), WithPaperAsset("BTC", btc))
		wallet.OnCandle(flat(100))
		return wallet
	}

	t.Run("selling more than held shorts only the excess", func(t *testing.T) {
		wallet := newWallet(1)
		_, err := wallet.CreateOrderMarket(model.SideTypeSell, "BTCUSDT", 2)
		require.NoError(t, err)
		wallet.OnCandle(flat(100))
		requireWallet(t, wallet, -1, 1000, 1100)
	})

	t.Run("partial cover returns only the covered part", func(t *testing.T) {
		wallet := newWallet(0)
		_, err := wallet.CreateOrderMarket(model.SideTypeSell, "BTCUSDT", 2)
		require.NoError(t, err)
		_, err = wallet.CreateOrderMarket(model.SideTypeBuy, "BTCUSDT", 1)
		require.NoError(t, err)
		wallet.OnCandle(flat(100))
		requireWallet(t, wallet, -1, 900, 1000)
	})

	t.Run("enter and cover with limit orders", func(t *testing.T) {
		wallet := newWallet(0)
		_, err := wallet.CreateOrderLimit(model.SideTypeSell, "BTCUSDT", 2, 110)
		require.NoError(t, err)
		wallet.OnCandle(flat(110))
		requireWallet(t, wallet, -2, 780, 1000)

		_, err = wallet.CreateOrderLimit(model.SideTypeBuy, "BTCUSDT", 2, 90)
		require.NoError(t, err)
		wallet.OnCandle(flat(90))
		requireWallet(t, wallet, 0, 1040, 1040)
	})
}

func TestPaperWallet_Cancel(t *testing.T) {
	newWallet := func() *PaperWallet {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 1000), WithPaperAsset("BTC", 1))
		wallet.OnCandle(flat(100))
		return wallet
	}

	t.Run("buy while a sell is pending", func(t *testing.T) {
		wallet := newWallet()
		buy, err := wallet.CreateOrderLimit(model.SideTypeBuy, "BTCUSDT", 1, 90)
		require.NoError(t, err)
		_, err = wallet.CreateOrderLimit(model.SideTypeSell, "BTCUSDT", 1, 120)
		require.NoError(t, err)

		require.NoError(t, wallet.Cancel(buy))
		require.Equal(t, assetInfo{Free: 1000}, *wallet.assets["USDT"])
		require.Equal(t, assetInfo{Lock: 1}, *wallet.assets["BTC"])
	})

	t.Run("twice releases the funds once", func(t *testing.T) {
		wallet := newWallet()
		buy, err := wallet.CreateOrderLimit(model.SideTypeBuy, "BTCUSDT", 1, 90)
		require.NoError(t, err)

		require.NoError(t, wallet.Cancel(buy))
		require.ErrorIs(t, wallet.Cancel(buy), xch.ErrOrderNotOpen)
		require.Equal(t, assetInfo{Free: 1000}, *wallet.assets["USDT"])
	})

	t.Run("filled order", func(t *testing.T) {
		wallet := newWallet()
		order, err := wallet.CreateOrderMarket(model.SideTypeBuy, "BTCUSDT", 1)
		require.NoError(t, err)
		require.ErrorIs(t, wallet.Cancel(order), xch.ErrOrderNotOpen)
		require.Equal(t, assetInfo{Free: 900}, *wallet.assets["USDT"])
	})

	t.Run("unknown order", func(t *testing.T) {
		require.ErrorIs(t, newWallet().Cancel(model.Order{ExchangeID: 99}), xch.ErrOrderNotFound)
	})

	t.Run("one OCO leg cancels both", func(t *testing.T) {
		wallet := newWallet()
		legs, err := wallet.CreateOrderOCO(model.SideTypeSell, "BTCUSDT", 1, 120, 80, 80)
		require.NoError(t, err)
		require.NoError(t, wallet.Cancel(legs[0]))

		wallet.OnCandle(flat(80))
		for _, leg := range legs {
			order, err := wallet.Order("BTCUSDT", leg.ExchangeID)
			require.NoError(t, err)
			require.Equal(t, model.OrderStatusTypeCanceled, order.Status)
		}
		requireWallet(t, wallet, 1, 1000, 1080)
	})
}

func TestPaperWallet_BuyFills(t *testing.T) {
	newWallet := func() *PaperWallet {
		wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("USDT", 1000))
		wallet.OnCandle(flat(100))
		return wallet
	}

	t.Run("limit fills when the low reaches it", func(t *testing.T) {
		wallet := newWallet()
		order, err := wallet.CreateOrderLimit(model.SideTypeBuy, "BTCUSDT", 1, 90)
		require.NoError(t, err)

		wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Open: 100, High: 100, Low: 91, Close: 95})
		order, err = wallet.Order("BTCUSDT", order.ExchangeID)
		require.NoError(t, err)
		require.Equal(t, model.OrderStatusTypeNew, order.Status)

		wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Open: 95, High: 100, Low: 85, Close: 95, Complete: true})
		requireWallet(t, wallet, 1, 910, 1005)
	})

	t.Run("OCO stop above the market", func(t *testing.T) {
		wallet := newWallet()
		_, err := wallet.CreateOrderOCO(model.SideTypeBuy, "BTCUSDT", 1, 90, 120, 120)
		require.NoError(t, err)
		require.Equal(t, assetInfo{Free: 880, Lock: 120}, *wallet.assets["USDT"])

		wallet.OnCandle(flat(100))
		require.False(t, wallet.orders[0].Status == model.OrderStatusTypeFilled)
		wallet.OnCandle(flat(125))
		requireWallet(t, wallet, 1, 880, 1005)
	})
}

func TestPaperWallet_StopRecordsExecutedPrice(t *testing.T) {
	wallet := NewPaperWallet(context.Background(), "USDT", WithPaperAsset("BTC", 1))
	wallet.OnCandle(flat(100))
	legs, err := wallet.CreateOrderOCO(model.SideTypeSell, "BTCUSDT", 1, 120, 90, 88)
	require.NoError(t, err)

	wallet.OnCandle(flat(85))
	order, err := wallet.Order("BTCUSDT", legs[1].ExchangeID)
	require.NoError(t, err)
	require.Equal(t, model.OrderStatusTypeFilled, order.Status)
	require.Equal(t, 90.0, order.Price)
}
