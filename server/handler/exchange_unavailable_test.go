package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/rodrigo-brito/ninjabot/model"
)

// A server that started without Binance must answer 503. A nil exchange used
// to panic, and in the ticker goroutines that killed the whole process.
func TestExchangeUnavailable(t *testing.T) {
	h := newSignalTestHandler(t)
	require.NoError(t, h.db.CreateSession(&model.Session{
		ID: "s1", Type: "REALTIME_SIGNAL", Status: "stopped",
		Pair: "BTCUSDT", Timeframe: "1h", Strategy: "emacross",
	}))

	tt := []struct {
		name, method, path, body string
		handle                   http.HandlerFunc
	}{
		{"tickers", http.MethodGet, "/api/market/tickers", "", h.HandleMarketTickers},
		{"candles", http.MethodGet, "/api/market/candles", "", h.HandleMarketCandles},
		{"portfolio", http.MethodGet, "/api/market/portfolio", "", h.HandleMarketPortfolio},
		{"start", http.MethodPost, "/api/realtime-signals/start",
			`{"pair":"BTCUSDT","timeframe":"1h","strategy":"emacross","initial_asset":"USDT","initial_amount":1000}`,
			h.HandleStartRealtimeSignal},
		{"resume", http.MethodPost, "/api/realtime-signals/s1/resume", "", h.HandleRealtimeSignal},
		{"chart", http.MethodGet, "/api/realtime-signals/s1/chart", "", h.HandleRealtimeSignal},
	}
	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			tc.handle(rec, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
			require.Equal(t, http.StatusServiceUnavailable, rec.Code)
			require.Contains(t, rec.Body.String(), "binance is unavailable")
		})
	}

	// Rejected requests must leave no session behind nor mark one as running.
	sessions, err := h.db.GetSessionsByType("REALTIME_SIGNAL")
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.Equal(t, "stopped", sessions[0].Status)
	require.False(t, h.signalMgr.IsRunning("s1"))
}
