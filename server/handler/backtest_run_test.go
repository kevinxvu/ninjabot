package handler

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	gobinance "github.com/adshao/go-binance/v2"
	"github.com/stretchr/testify/require"

	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/plot"
)

// fakeBinance serves the endpoints a backtest uses with an oscillating price.
func fakeBinance(t *testing.T) {
	t.Helper()
	price := func(ts int64) float64 {
		days := float64(ts) / 86400
		return 100 * (1 + 0.25*math.Sin(days/9) + 0.08*math.Sin(days/1.7))
	}
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', 8, 64) }

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/ping"):
			fmt.Fprint(w, "{}")
		case strings.HasSuffix(r.URL.Path, "/exchangeInfo"):
			fmt.Fprint(w, `{"symbols":[
				{"symbol":"BTCUSDT","status":"TRADING","quotePrecision":8,"filters":[]},
				{"symbol":"ETHBTC","status":"TRADING","quotePrecision":8,"filters":[]}]}`)
		default:
			q := r.URL.Query()
			interval, _ := timeframeDuration(q.Get("interval"))
			step := int64(interval.Seconds())
			start, _ := strconv.ParseInt(q.Get("startTime"), 10, 64)
			end, _ := strconv.ParseInt(q.Get("endTime"), 10, 64)
			klines := [][]any{}
			for ts := (start/1000 + step - 1) / step * step; ts <= end/1000 && len(klines) < 1000; ts += step {
				o, c := price(ts), price(ts+step)
				klines = append(klines, []any{ts * 1000, num(o), num(max(o, c) * 1.004), num(min(o, c) * 0.996), num(c),
					"10", (ts+step)*1000 - 1, "1", 1, "1", "1", "0"})
			}
			_ = json.NewEncoder(w).Encode(klines)
		}
	}))
	original := gobinance.BaseAPIMainURL
	gobinance.BaseAPIMainURL = srv.URL
	t.Cleanup(func() {
		gobinance.BaseAPIMainURL = original
		srv.Close()
	})
}

func runTestBacktest(t *testing.T, body string) (*Handler, summaryStat) {
	t.Helper()
	chart, err := plot.NewChart()
	require.NoError(t, err)
	h := &Handler{chart: chart}
	rec := httptest.NewRecorder()
	h.HandleBacktest(rec, httptest.NewRequest(http.MethodPost, "/api/backtest", strings.NewReader(body)))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var summary summaryStat
	require.NoError(t, json.Unmarshal(h.summaryJSON, &summary))
	return h, summary
}

func TestBacktestFees(t *testing.T) {
	fakeBinance(t)
	body := `{"pairs":"BTCUSDT","timeframe":"1h","days":45,"initial_capital":1000%s}`

	_, free := runTestBacktest(t, fmt.Sprintf(body, `,"fee_pct":0`))
	_, paid := runTestBacktest(t, fmt.Sprintf(body, ""))

	require.NotZero(t, free.TotalTrades)
	require.Zero(t, free.TotalFees)
	require.Equal(t, free.TotalTrades, paid.TotalTrades, "fees do not change the signals")
	require.InDelta(t, paid.TotalVolume*defaultFeePct/100, paid.TotalFees, 1e-6)
	require.Less(t, paid.FinalPortfolio, free.FinalPortfolio)
}

func TestBacktestNonUSDTQuote(t *testing.T) {
	fakeBinance(t)
	_, summary := runTestBacktest(t, `{"pairs":"ETHBTC","timeframe":"1h","days":45,"initial_capital":10}`)

	require.Equal(t, "BTC", summary.BaseCoin)
	require.NotZero(t, summary.TotalTrades)
	require.NotEqual(t, 10.0, summary.FinalPortfolio)
}

// Every OCO that is over must show its final status on the chart, in every run.
func TestBacktestOCOOrdersReachChart(t *testing.T) {
	fakeBinance(t)
	for range 2 {
		h, _ := runTestBacktest(t, `{"pairs":"BTCUSDT","days":600,"strategy":"ocosell"}`)

		filled := map[model.SideType]int{}
		pending := 0
		for _, candle := range h.chart.CandlesByPair("BTCUSDT") {
			for _, order := range candle.Orders {
				switch order.Status {
				case model.OrderStatusTypeFilled:
					filled[order.Side]++
				case model.OrderStatusTypeNew:
					pending++
				}
			}
		}
		require.NotZero(t, filled[model.SideTypeSell])
		// Each buy ends in one filled sell or is still protected by two legs.
		require.Equal(t, filled[model.SideTypeBuy], filled[model.SideTypeSell]+pending/2)
	}
}

func TestHandleBacktestValidation(t *testing.T) {
	tt := []struct{ name, body, wantErr string }{
		{"unknown pair", `{"pairs":"FOOBAR"}`, `unsupported pair "FOOBAR"`},
		{"mixed quotes", `{"pairs":"BTCUSDT,ETHBTC"}`, "same quote asset, got USDT and BTC"},
		{"capital below the smallest order", `{"pairs":"ETHBTC","initial_capital":1}`, "at least 10 BTC"},
		{"negative fee", `{"pairs":"BTCUSDT","fee_pct":-1}`, "fee_pct must be between 0 and 5"},
	}
	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			new(Handler).HandleBacktest(rec, httptest.NewRequest(http.MethodPost, "/api/backtest", strings.NewReader(tc.body)))
			require.Equal(t, http.StatusBadRequest, rec.Code)
			var resp backtestResponse
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
			require.Contains(t, resp.Error, tc.wantErr)
		})
	}
}
