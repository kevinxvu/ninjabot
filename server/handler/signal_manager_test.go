package handler

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/rodrigo-brito/ninjabot"
	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/storage"
	"github.com/rodrigo-brito/ninjabot/strategy/strategies"
	"github.com/stretchr/testify/require"
)

func TestRealtimeChartCandleLimitUsesStrategyWarmup(t *testing.T) {
	strategy := strategies.NewCrossEMA("1h", 8, 21)

	require.Equal(t, ninjabot.PreloadLimit(strategy.WarmupPeriod()), realtimeChartCandleLimit(strategy))
}

func TestRealtimeChartStartTimeIncludesStrategyWarmup(t *testing.T) {
	createdAt := time.Date(2026, 5, 18, 23, 0, 0, 0, time.UTC)
	session := &model.Session{
		Timeframe: "1h",
		CreatedAt: createdAt,
	}
	strategy := strategies.NewCrossEMA("1h", 8, 21)

	start := realtimeChartStartTime(session, strategy, createdAt.Add(time.Hour))

	require.Equal(t, createdAt.Add(-5*22*time.Hour), start)
}

func TestRealtimeChartStartTimeCapsLongSessions(t *testing.T) {
	createdAt := time.Date(2026, 5, 19, 1, 57, 0, 0, time.UTC)
	end := time.Date(2026, 10, 22, 10, 53, 0, 0, time.UTC)
	session := &model.Session{
		Timeframe: "1m",
		CreatedAt: createdAt,
	}
	strategy := strategies.NewCrossEMA("1m", 8, 21)

	start := realtimeChartStartTime(session, strategy, end)

	require.Equal(t, end.Add(-maxRealtimeChartCandles*time.Minute), start)
}

func TestRealtimeChartEndTimeUsesNowForStoppedSession(t *testing.T) {
	createdAt := time.Date(2026, 5, 18, 18, 14, 32, 0, time.UTC)
	updatedAt := time.Date(2026, 5, 18, 18, 14, 40, 0, time.UTC)
	now := time.Date(2026, 5, 18, 23, 35, 0, 0, time.UTC)
	session := &model.Session{
		Timeframe: "1m",
		Status:    "stopped",
		CreatedAt: createdAt,
		UpdatedAt: updatedAt,
	}

	end := realtimeChartEndTime(session, now)

	require.Equal(t, now.Add(time.Minute), end)
}

func TestBuildSessionStrategyUsesStoredPeriods(t *testing.T) {
	session := &model.Session{Strategy: "emacross", Timeframe: "1h", FastPeriod: 5, SlowPeriod: 50}

	s, ok := buildSessionStrategy(session).(*strategies.CrossEMA)

	require.True(t, ok)
	require.Equal(t, 5, s.FastPeriod)
	require.Equal(t, 50, s.SlowPeriod)
}

func TestFillStrategyParams(t *testing.T) {
	tt := []struct {
		name       string
		session    model.Session
		fast, slow int
	}{
		{"stored periods", model.Session{Strategy: "emacross", Timeframe: "1m", FastPeriod: 5, SlowPeriod: 13}, 5, 13},
		{"older session uses defaults", model.Session{Strategy: "emacross", Timeframe: "1m"}, 8, 21},
		{"other strategy untouched", model.Session{Strategy: "turtle", Timeframe: "4h"}, 0, 0},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			fillStrategyParams(&tc.session)

			require.Equal(t, tc.fast, tc.session.FastPeriod)
			require.Equal(t, tc.slow, tc.session.SlowPeriod)
		})
	}
}

func TestNormalizeStartRequest(t *testing.T) {
	valid := StartSignalRequest{Pair: " btcusdt ", Timeframe: "1h", Strategy: "emacross", InitialAsset: "usdt", InitialAmount: 100}

	tt := []struct {
		name    string
		modify  func(r *StartSignalRequest)
		wantErr string
		check   func(t *testing.T, r StartSignalRequest)
	}{
		{
			name:   "fills defaults and normalises",
			modify: func(*StartSignalRequest) {},
			check: func(t *testing.T, r StartSignalRequest) {
				require.Equal(t, "BTCUSDT", r.Pair)
				require.Equal(t, "USDT", r.InitialAsset)
				require.Equal(t, 8, r.FastPeriod)
				require.Equal(t, 21, r.SlowPeriod)
			},
		},
		{name: "missing amount", modify: func(r *StartSignalRequest) { r.InitialAmount = 0 }, wantErr: "missing required fields"},
		{name: "unknown pair", modify: func(r *StartSignalRequest) { r.Pair = "FOOBAR" }, wantErr: "unsupported pair"},
		{name: "asset outside the pair", modify: func(r *StartSignalRequest) { r.InitialAsset = "ETH" }, wantErr: "initial_asset must be BTC or USDT"},
		{name: "amount below the minimum order", modify: func(r *StartSignalRequest) { r.InitialAmount = 9 }, wantErr: "at least 10 USDT"},
		{
			name: "small amount in BTC",
			modify: func(r *StartSignalRequest) {
				r.Pair, r.InitialAsset, r.InitialAmount = "ETHBTC", "BTC", 0.05
			},
			check: func(t *testing.T, r StartSignalRequest) { require.Equal(t, 0.05, r.InitialAmount) },
		},
		{
			name:   "default fee",
			modify: func(*StartSignalRequest) {},
			check:  func(t *testing.T, r StartSignalRequest) { require.Equal(t, defaultFeePct, *r.FeePct) },
		},
		{
			name:   "zero fee is kept",
			modify: func(r *StartSignalRequest) { r.FeePct = new(float64) },
			check:  func(t *testing.T, r StartSignalRequest) { require.Zero(t, *r.FeePct) },
		},
		{
			name:   "fixed timeframe and fibonacci defaults",
			modify: func(r *StartSignalRequest) { r.Strategy = "fibonacci" },
			check: func(t *testing.T, r StartSignalRequest) {
				require.Equal(t, "4h", r.Timeframe)
				require.Equal(t, 5, r.FibPivot)
				require.Equal(t, 0.618, r.FibLevel)
			},
		},
		{name: "stop-loss too large", modify: func(r *StartSignalRequest) { r.StopLossPct = 100 }, wantErr: "stop_loss_pct"},
		{name: "second exit on an OCO strategy", modify: func(r *StartSignalRequest) { r.Strategy, r.StopLossPct = "ocosell", 5 }, wantErr: "sets its own stop-loss"},
		{name: "not available in realtime", modify: func(r *StartSignalRequest) { r.Strategy = "dca" }, wantErr: "unknown strategy"},
		{name: "bad timeframe", modify: func(r *StartSignalRequest) { r.Timeframe = "abc" }, wantErr: "invalid timeframe"},
		{name: "unknown strategy", modify: func(r *StartSignalRequest) { r.Strategy = "nope" }, wantErr: "unknown strategy"},
		{
			name:    "fast not below slow",
			modify:  func(r *StartSignalRequest) { r.FastPeriod, r.SlowPeriod = 30, 20 },
			wantErr: "fast_period must be less than slow_period",
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			req := valid
			tc.modify(&req)
			err := normalizeStartRequest(&req)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			tc.check(t, req)
		})
	}
}

func TestStopSessionWaitsForBotExit(t *testing.T) {
	h := newSignalTestHandler(t)
	m := h.signalMgr
	require.NoError(t, h.db.CreateSession(&model.Session{
		ID: "s1", Type: "REALTIME_SIGNAL", Status: "running", Pair: "BTCUSDT",
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}))

	// The fake bot needs a moment to finish its candle after cancellation.
	var exited atomic.Bool
	instance := &botInstance{done: make(chan struct{})}
	instance.Cancel = func() {
		go func() {
			time.Sleep(50 * time.Millisecond)
			exited.Store(true)
			close(instance.done)
		}()
	}
	m.bots["s1"] = instance

	require.NoError(t, m.StopSession("s1"))
	require.True(t, exited.Load(), "StopSession returned before the bot exited")
	require.False(t, m.IsRunning("s1"))

	session, err := h.db.GetSessionByID("s1")
	require.NoError(t, err)
	require.Equal(t, "stopped", session.Status)
}

func TestRecoverStaleSessions(t *testing.T) {
	h := newSignalTestHandler(t)
	created := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	at := func(hours int) time.Time { return created.Add(time.Duration(hours) * time.Hour) }
	heartbeat := at(9)

	tt := []struct {
		name       string
		lastActive *time.Time
		events     []model.SessionEvent
		orders     []model.Order
		wantEvents []model.SessionEventType
		stoppedAt  time.Time
	}{
		{
			name:       "resumed run gets its own stop",
			events:     []model.SessionEvent{{Type: "START", CreatedAt: at(0)}, {Type: "STOP", CreatedAt: at(1)}, {Type: "RESUME", CreatedAt: at(2)}},
			wantEvents: []model.SessionEventType{"START", "STOP", "RESUME", "STOP"},
			stoppedAt:  at(2),
		},
		{
			name:       "stop is not before the last order",
			events:     []model.SessionEvent{{Type: "START", CreatedAt: at(0)}},
			orders:     []model.Order{{Pair: "BTCUSDT", CreatedAt: at(5), UpdatedAt: at(5)}},
			wantEvents: []model.SessionEventType{"START", "STOP"},
			stoppedAt:  at(6), // the 1h candle opened at 5h closed at 6h
		},
		{
			name:       "heartbeat",
			lastActive: &heartbeat,
			events:     []model.SessionEvent{{Type: "START", CreatedAt: at(0)}},
			wantEvents: []model.SessionEventType{"START", "STOP"},
			stoppedAt:  heartbeat,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, h.db.CreateSession(&model.Session{
				ID: tc.name, Type: "REALTIME_SIGNAL", Status: "running", Pair: "BTCUSDT", Timeframe: "1h",
				CreatedAt: created, UpdatedAt: created, LastActiveAt: tc.lastActive, Events: tc.events, Orders: tc.orders,
			}))

			h.signalMgr.RecoverStaleSessions()

			session, err := h.db.GetSessionByID(tc.name)
			require.NoError(t, err)
			require.Equal(t, "stopped", session.Status)
			require.NotNil(t, session.StoppedAt)
			require.True(t, tc.stoppedAt.Equal(*session.StoppedAt), "stopped at %s", session.StoppedAt)
			var types []model.SessionEventType
			for _, event := range session.Events {
				types = append(types, event.Type)
			}
			require.Equal(t, tc.wantEvents, types)
			require.True(t, tc.stoppedAt.Equal(session.Events[len(types)-1].CreatedAt))
		})
	}
}

func TestSetTelegramAlertsKeepsUpdatedAt(t *testing.T) {
	h := newSignalTestHandler(t)
	updated := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, h.db.CreateSession(&model.Session{ID: "s", Status: "stopped", UpdatedAt: updated}))

	session, err := h.signalMgr.SetTelegramAlerts("s", true)

	require.NoError(t, err)
	require.True(t, session.TelegramAlerts)
	require.True(t, updated.Equal(session.UpdatedAt))
	_, err = h.signalMgr.SetTelegramAlerts("missing", true)
	require.ErrorIs(t, err, storage.ErrNotFound)
}

func TestOrderSignalTime(t *testing.T) {
	open := time.Date(2026, 5, 1, 8, 0, 0, 0, time.UTC)
	order := model.Order{CreatedAt: open, UpdatedAt: open}

	require.Equal(t, open.Add(4*time.Hour), orderSignalTime(order, "4h", open.Add(24*time.Hour)))
	inside := open.Add(90 * time.Minute)
	require.Equal(t, inside, orderSignalTime(order, "4h", inside), "never in the future")
	require.Equal(t, open, orderSignalTime(order, "?", inside), "unknown timeframe")
}
