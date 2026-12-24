package handler

import (
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	gosqlite "github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	expaperwallet "github.com/rodrigo-brito/ninjabot/exchange/paperwallet"
	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/plot"
	serverws "github.com/rodrigo-brito/ninjabot/server/ws"
	"github.com/rodrigo-brito/ninjabot/service"
	"github.com/rodrigo-brito/ninjabot/storage/sqlite"
	"github.com/rodrigo-brito/ninjabot/strategy"
)

// fakeMarket serves flat hourly candles at 100 up to now and streams what the
// test sends to live.
type fakeMarket struct {
	mu   sync.Mutex
	err  error
	live chan model.Candle
}

func (f *fakeMarket) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeMarket) history(from, to time.Time) ([]model.Candle, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	var candles []model.Candle
	for at := from.Truncate(time.Hour); at.Add(time.Hour).Before(to); at = at.Add(time.Hour) {
		candles = append(candles, marketCandle(at, 100, true))
	}
	return candles, nil
}

func marketCandle(at time.Time, price float64, complete bool) model.Candle {
	return model.Candle{Pair: "BTCUSDT", Time: at, Open: price, High: price, Low: price, Close: price, Volume: 1, Complete: complete}
}

func (f *fakeMarket) AssetsInfo(string) model.AssetInfo { return model.AssetInfo{} }

func (f *fakeMarket) LastQuote(context.Context, string) (float64, error) { return 100, nil }

func (f *fakeMarket) CandlesByPeriod(_ context.Context, _, _ string, from, to time.Time) ([]model.Candle, error) {
	if now := time.Now(); to.After(now) {
		to = now
	}
	return f.history(from, to)
}

func (f *fakeMarket) CandlesByLimit(_ context.Context, _, _ string, limit int) ([]model.Candle, error) {
	now := time.Now()
	return f.history(now.Add(-time.Duration(limit)*time.Hour), now)
}

func (f *fakeMarket) CandlesSubscription(ctx context.Context, _, _ string) (chan model.Candle, chan error) {
	candles, errs := make(chan model.Candle), make(chan error)
	go func() {
		defer close(errs)
		defer close(candles)
		for {
			select {
			case <-ctx.Done():
				return
			case candle := <-f.live:
				select {
				case candles <- candle:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return candles, errs
}

func newMarketManager(t *testing.T) (*SignalManager, *fakeMarket, *fakeSender) {
	t.Helper()
	db, err := sqlite.FromSQL(gosqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
	require.NoError(t, err)
	market := &fakeMarket{live: make(chan model.Candle)}
	m := NewSignalManager(db, func() service.Feeder { return market }, serverws.NewMarketWebsocketManager())
	sender := &fakeSender{}
	m.alerter.sender = sender
	require.NoError(t, m.alerter.settings.SaveTelegramAlertSettings(&model.TelegramAlertSettings{
		Enabled: true, BotToken: testBotToken, ChatID: "42",
	}))
	t.Cleanup(func() {
		sessions, _ := db.GetSessionsByType("REALTIME_SIGNAL")
		for _, session := range sessions {
			_ = m.StopSession(session.ID)
		}
	})
	return m, market, sender
}

func createSession(t *testing.T, m *SignalManager, session model.Session) {
	t.Helper()
	session.Type, session.Pair, session.Timeframe = "REALTIME_SIGNAL", "BTCUSDT", "1h"
	if session.Strategy == "" {
		session.Strategy = "emacross"
	}
	session.InitialAsset, session.InitialAmount = "USDT", 1000
	session.TelegramAlerts = true
	if session.CreatedAt.IsZero() {
		session.CreatedAt = time.Now().Add(-5 * time.Hour)
	}
	require.NoError(t, m.db.CreateSession(&session))
}

func eventually(t *testing.T, condition func() bool, msg string) {
	t.Helper()
	require.Eventually(t, condition, 5*time.Second, 10*time.Millisecond, msg)
}

func TestInterruptedSessionsResume(t *testing.T) {
	m, _, _ := newMarketManager(t)
	createSession(t, m, model.Session{ID: "crashed", Status: "running"})
	createSession(t, m, model.Session{ID: "stopped", Status: "stopped"})

	m.RecoverStaleSessions()
	m.ResumeInterrupted()

	eventually(t, func() bool { return m.IsRunning("crashed") }, "not resumed")
	eventually(t, func() bool {
		session, err := m.db.GetSessionByID("crashed")
		return err == nil && len(session.Events) == 2 && session.Status == "running"
	}, "resume not recorded")
	session, err := m.db.GetSessionByID("crashed")
	require.NoError(t, err)
	require.Equal(t, "Resumed automatically", session.Events[1].Message)
	require.False(t, m.IsRunning("stopped"), "the user stopped it")

	// A user stop is final.
	require.NoError(t, m.StopSession("crashed"))
	m.ResumeInterrupted()
	time.Sleep(50 * time.Millisecond)
	require.False(t, m.IsRunning("crashed"))
}

func TestFailedResumeRetriesAndAlertsOnce(t *testing.T) {
	m, market, sender := newMarketManager(t)
	market.setErr(errors.New("binance <down>"))
	createSession(t, m, model.Session{ID: "s", Status: "stopped", AutoResume: true})
	sent := func() int {
		sender.mu.Lock()
		defer sender.mu.Unlock()
		return len(sender.messages)
	}

	m.autoResume(context.Background(), "s")
	m.autoResume(context.Background(), "s")

	eventually(t, func() bool { return sent() == 1 }, "no alert")
	time.Sleep(50 * time.Millisecond)
	require.Equal(t, 1, sent(), "one alert per outage")
	require.Contains(t, sender.messages[0].Text, "binance &lt;down&gt;")
	session, err := m.db.GetSessionByID("s")
	require.NoError(t, err)
	require.Equal(t, "error", session.Status)
	require.Contains(t, session.Error, "binance <down>")
	require.True(t, session.AutoResume)
	require.Len(t, session.Events, 1)
	require.Equal(t, model.SessionEventTypeError, session.Events[0].Type)

	market.setErr(nil)
	m.autoResume(context.Background(), "s")
	require.True(t, m.IsRunning("s"))
	session, err = m.db.GetSessionByID("s")
	require.NoError(t, err)
	require.Equal(t, "running", session.Status)
	require.Empty(t, session.Error)
}

func TestStopCancelsRetry(t *testing.T) {
	m, _, _ := newMarketManager(t)
	createSession(t, m, model.Session{ID: "s", Status: "error", Error: "x", AutoResume: true})
	m.scheduleResume("s", 30*time.Millisecond)

	require.NoError(t, m.StopSession("s"))
	time.Sleep(80 * time.Millisecond)

	require.False(t, m.IsRunning("s"))
	session, err := m.db.GetSessionByID("s")
	require.NoError(t, err)
	require.Equal(t, "stopped", session.Status)
	require.False(t, session.AutoResume)
}

func TestResumeDelay(t *testing.T) {
	require.Equal(t, 10*time.Second, resumeDelay(1))
	require.Equal(t, 40*time.Second, resumeDelay(3))
	require.Equal(t, 5*time.Minute, resumeDelay(50))
}

// A stop-loss set before a restart still protects the position after it, inside
// the candle, and the fees are part of the balances.
func TestStopLossAfterResume(t *testing.T) {
	m, market, _ := newMarketManager(t)
	hour := time.Now().Truncate(time.Hour)
	bought := hour.Add(-3 * time.Hour)
	createSession(t, m, model.Session{
		ID: "s", Status: "stopped", FeePct: 0.1, StopLossPct: 5,
		Orders: []model.Order{{
			ExchangeID: 1, Pair: "BTCUSDT", Side: model.SideTypeBuy, Type: model.OrderTypeMarket,
			Status: model.OrderStatusTypeFilled, Price: 100, Quantity: 10, Fee: 1, FeeInBase: true,
			CreatedAt: bought, UpdatedAt: bought,
		}},
	})
	_, err := m.ResumeSession(context.Background(), "s")
	require.NoError(t, err)

	orders := func() []model.Order {
		session, err := m.db.GetSessionByID("s")
		require.NoError(t, err)
		return session.Orders
	}
	market.live <- marketCandle(hour, 96, false)
	market.live <- marketCandle(hour, 94, false)
	market.live <- marketCandle(hour, 93, false)
	eventually(t, func() bool { return len(orders()) == 2 }, "stop-loss did not sell")
	time.Sleep(30 * time.Millisecond)
	require.Len(t, orders(), 2, "sells once")

	sell := orders()[1]
	require.Equal(t, model.SideTypeSell, sell.Side)
	require.Equal(t, model.OrderReasonStopLoss, sell.Reason)
	require.Equal(t, 94.0, sell.Price)
	require.InDelta(t, 9.99, sell.Quantity, 1e-9)
	require.WithinDuration(t, time.Now(), *sell.SignalAt, 5*time.Second)
	require.Less(t, sell.Profit, -0.06, "net of both fees")

	session, err := m.db.GetSessionByID("s")
	require.NoError(t, err)
	require.InDelta(t, 9.99*94*0.999, CalculateBalancesFromOrders(session)["USDT"], 1e-6)
}

// The OCO of a session survives a restart: candles before the entry do not fill
// it, those after it do, with the balances and other sessions left alone.
func TestPendingOCOAfterResume(t *testing.T) {
	m, market, _ := newMarketManager(t)
	hour := time.Now().Truncate(time.Hour)
	at := hour.Add(-2 * time.Hour)
	group, stop := int64(2), 90.0
	createSession(t, m, model.Session{
		ID: "s", Strategy: "ocosell", Status: "stopped",
		Orders: []model.Order{
			{ExchangeID: 1, Pair: "BTCUSDT", Side: model.SideTypeBuy, Type: model.OrderTypeMarket, Status: model.OrderStatusTypeFilled, Price: 95, Quantity: 10, CreatedAt: at, UpdatedAt: at},
			{ExchangeID: 3, GroupID: &group, Pair: "BTCUSDT", Side: model.SideTypeSell, Type: model.OrderTypeLimitMaker, Status: model.OrderStatusTypeNew, Price: 110, Quantity: 10, CreatedAt: at, UpdatedAt: at},
			{ExchangeID: 4, GroupID: &group, Pair: "BTCUSDT", Side: model.SideTypeSell, Type: model.OrderTypeStopLoss, Status: model.OrderStatusTypeNew, Price: 90, Stop: &stop, Quantity: 10, CreatedAt: at, UpdatedAt: at},
		},
	})
	createSession(t, m, model.Session{ID: "other", Status: "stopped", Orders: []model.Order{
		{ExchangeID: 3, Pair: "BTCUSDT", Side: model.SideTypeSell, Type: model.OrderTypeLimit, Status: model.OrderStatusTypeNew, Price: 500, Quantity: 1, CreatedAt: at, UpdatedAt: at},
	}})
	_, err := m.ResumeSession(context.Background(), "s")
	require.NoError(t, err)

	balances, err := m.GetSessionBalances("s")
	require.NoError(t, err)
	for _, balance := range balances {
		if balance.Asset == "BTC" {
			require.Equal(t, model.Balance{Asset: "BTC", Lock: 10}, balance)
		}
	}

	market.live <- marketCandle(hour, 111, false)
	eventually(t, func() bool {
		session, err := m.db.GetSessionByID("s")
		require.NoError(t, err)
		return session.Orders[1].Status == model.OrderStatusTypeFilled &&
			session.Orders[2].Status == model.OrderStatusTypeCanceled
	}, "OCO not settled")

	session, err := m.db.GetSessionByID("s")
	require.NoError(t, err)
	require.Equal(t, model.OrderReasonTakeProfit, session.Orders[1].Reason)
	require.InDelta(t, 110.0/95-1, session.Orders[1].Profit, 1e-9)
	other, err := m.db.GetSessionByID("other")
	require.NoError(t, err)
	require.Equal(t, model.OrderStatusTypeNew, other.Orders[0].Status)
}

func TestRestoredOrderIgnoresOlderCandles(t *testing.T) {
	at := time.Now().Truncate(time.Hour)
	stop := 90.0
	wallet := expaperwallet.NewPaperWallet(context.Background(), "USDT",
		expaperwallet.WithPaperAsset("BTC", 1),
		expaperwallet.WithRestoredOrders([]model.Order{{
			ExchangeID: 7, Pair: "BTCUSDT", Side: model.SideTypeSell, Type: model.OrderTypeStopLoss,
			Status: model.OrderStatusTypeNew, Price: 90, Stop: &stop, Quantity: 1, CreatedAt: at, UpdatedAt: at,
		}}))
	status := func() model.OrderStatusType {
		order, err := wallet.Order("BTCUSDT", 7)
		require.NoError(t, err)
		return order.Status
	}

	wallet.OnCandle(marketCandle(at.Add(-time.Hour), 80, true))
	wallet.OnCandle(marketCandle(at, 80, true))
	require.Equal(t, model.OrderStatusTypeNew, status())
	wallet.OnCandle(marketCandle(at.Add(time.Hour), 80, true))
	require.Equal(t, model.OrderStatusTypeFilled, status())

	next, err := wallet.CreateOrderMarket(model.SideTypeBuy, "BTCUSDT", 0.1)
	require.NoError(t, err)
	require.Equal(t, int64(8), next.ExchangeID, "IDs continue")
}

func TestPanicEndsOnlyTheSession(t *testing.T) {
	require.ErrorContains(t, runBot(context.Background(), nil), "panic")
}

func TestExitGuardTriggers(t *testing.T) {
	guard := &exitGuard{stopLossPct: 5, takeProfitPct: 10}
	for _, tc := range []struct {
		entry, price float64
		want         model.OrderReason
	}{
		{100, 95.1, ""}, {100, 95, model.OrderReasonStopLoss}, {100, 109.9, ""},
		{100, 110.01, model.OrderReasonTakeProfit}, {0, 50, ""},
	} {
		require.Equal(t, tc.want, guard.triggered(tc.entry, tc.price), "entry %v price %v", tc.entry, tc.price)
	}
	require.Equal(t, model.OrderReason(""), (&exitGuard{takeProfitPct: 10}).triggered(100, 1), "stop-loss off")
	var _ strategy.HighFrequencyStrategy = guard
}

func TestSessionEquityAcrossRuns(t *testing.T) {
	start := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return start.Add(time.Duration(h) * time.Hour) }
	session := &model.Session{
		Pair: "ETHBTC", Timeframe: "1h", InitialAsset: "BTC", InitialAmount: 1, CreatedAt: at(1),
		Orders: []model.Order{
			{Pair: "ETHBTC", Side: model.SideTypeBuy, Status: model.OrderStatusTypeFilled, Price: 0.05, Quantity: 20, Fee: 0.001, FeeInBase: true, UpdatedAt: at(2)},
			{Pair: "ETHBTC", Side: model.SideTypeSell, Status: model.OrderStatusTypeNew, Price: 1, Quantity: 20, UpdatedAt: at(2)},
		},
	}
	var candles []plot.Candle
	for i, price := range []float64{0.05, 0.05, 0.05, 0.06} {
		candles = append(candles, plot.Candle{Time: at(i), Close: price})
	}

	assets, equity := sessionEquity(session, candles)

	require.Len(t, equity, 4)
	require.InDelta(t, 1, equity[1].Value, 1e-9)
	require.InDelta(t, 0.999, equity[2].Value, 1e-9, "fee paid")
	require.InDelta(t, 19.98*0.06, equity[3].Value, 1e-9)
	require.InDelta(t, equity[3].Value, assets[3].Value, 1e-9)
}

func TestSessionHistoryCSV(t *testing.T) {
	h := newSignalTestHandler(t)
	at := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	require.NoError(t, h.db.CreateSession(&model.Session{
		ID: "0123456789", Pair: "BTCUSDT", Timeframe: "4h",
		Orders: []model.Order{{
			Pair: "BTCUSDT", Side: model.SideTypeSell, Type: model.OrderTypeMarket, Status: model.OrderStatusTypeFilled,
			Price: 100.5, Quantity: 2, Fee: 0.2, Profit: -0.05, ProfitValue: -10, Reason: model.OrderReasonStopLoss,
			CreatedAt: at, UpdatedAt: at,
		}},
	}))

	rec := httptest.NewRecorder()
	h.HandleRealtimeSignal(rec, httptest.NewRequest(http.MethodGet, "/api/realtime-signals/0123456789/history", nil))

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Disposition"), "signals_BTCUSDT_01234567.csv")
	rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, []string{"2026-05-01T12:00:00Z", "1", "BTCUSDT", "SELL", "MARKET", "FILLED", "stop_loss", "100.5", "2", "201", "0.2", "-5", "-10"}, rows[1])
}
