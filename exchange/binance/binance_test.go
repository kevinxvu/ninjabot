package binance

import (
	"fmt"
	"testing"

	gobinance "github.com/adshao/go-binance/v2"
	"github.com/adshao/go-binance/v2/futures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rodrigo-brito/ninjabot/model"
)

func TestFormatQuantity(t *testing.T) {
	b := Binance{assetsInfo: map[string]model.AssetInfo{
		"BTCUSDT": {
			StepSize:           0.00001000,
			TickSize:           0.00001000,
			BaseAssetPrecision: 5,
			QuotePrecision:     5,
		},
		"BATUSDT": {
			StepSize:           0.01,
			TickSize:           0.01,
			BaseAssetPrecision: 2,
			QuotePrecision:     2,
		},
	}}

	tt := []struct {
		pair     string
		quantity float64
		expected string
	}{
		{"BTCUSDT", 1.1, "1.1"},
		{"BTCUSDT", 11, "11"},
		{"BTCUSDT", 11, "11"},
		{"BTCUSDT", 1.1111111111, "1.11111"},
		{"BTCUSDT", 1.9999999999999, "1.99999"},
		{"BTCUSDT", 1111111.1111111111, "1111111.11111"},
		{"BATUSDT", 111.111, "111.11"},
		{"BATUSDT", 9.9999999999, "9.99"},
		{"BATUSDT", 9.9999999999, "9.99"},
		{"BATUSDT", 10, "10"},
		{"BATUSDT", 10.11111, "10.11"},
		{"BATUSDT", 0.01, "0.01"},
	}

	for _, tc := range tt {
		t.Run(fmt.Sprintf("given %f %s", tc.quantity, tc.pair), func(t *testing.T) {
			assert.Equal(t, tc.expected, b.formatQuantity(tc.pair, tc.quantity))
			assert.Equal(t, tc.expected, b.formatPrice(tc.pair, tc.quantity))
		})
	}
}

func TestNewOrder_KeepsStopAndGroup(t *testing.T) {
	order := newOrder(&gobinance.Order{OrderID: 1, Price: "90", OrigQuantity: "1", StopPrice: "95.5", OrderListId: 7})
	require.NotNil(t, order.Stop)
	require.Equal(t, 95.5, *order.Stop)
	require.NotNil(t, order.GroupID)
	require.Equal(t, int64(7), *order.GroupID)

	order = newOrder(&gobinance.Order{OrderID: 2, Price: "90", OrigQuantity: "1", StopPrice: "0.0", OrderListId: -1})
	require.Nil(t, order.Stop)
	require.Nil(t, order.GroupID)

	future := newFutureOrder(&futures.Order{OrderID: 3, Price: "0", OrigQuantity: "1", StopPrice: "80"})
	require.NotNil(t, future.Stop)
	require.Equal(t, 80.0, *future.Stop)
}
