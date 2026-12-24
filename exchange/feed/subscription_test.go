package feed

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/service"
)

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func hourCandle(hour int, complete bool) model.Candle {
	return model.Candle{Pair: "BTCUSDT", Time: start.Add(time.Duration(hour) * time.Hour), Complete: complete}
}

// historyExchange streams the given live candles and serves closed hourly
// candles, at most pageSize per request, after failing the first requests.
type historyExchange struct {
	service.Exchange
	live     []model.Candle
	pageSize int
	failures int

	mu       sync.Mutex
	requests int
}

func (e *historyExchange) CandlesSubscription(context.Context, string, string) (chan model.Candle, chan error) {
	candles, errs := make(chan model.Candle), make(chan error)
	go func() {
		defer close(errs)
		defer close(candles)
		for _, candle := range e.live {
			candles <- candle
		}
	}()
	return candles, errs
}

func (e *historyExchange) CandlesByPeriod(_ context.Context, _, _ string, from, to time.Time) ([]model.Candle, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.requests++
	if e.requests <= e.failures {
		return nil, errors.New("offline")
	}
	var candles []model.Candle
	for hour := 0; len(candles) < e.pageSize; hour++ {
		candle := hourCandle(hour, true)
		if candle.Time.After(to) {
			break
		}
		if !candle.Time.Before(from) {
			candles = append(candles, candle)
		}
	}
	return candles, nil
}

func TestBackfill(t *testing.T) {
	backfillRetryDelay = time.Millisecond

	tt := []struct {
		name     string
		live     []model.Candle
		failures int
		disabled bool
		want     []int
	}{
		{"no gap", []model.Candle{hourCandle(3, false), hourCandle(3, true), hourCandle(4, false)}, 0, false, []int{3}},
		{"closed between preload and connection", []model.Candle{hourCandle(4, false), hourCandle(4, true)}, 0, false, []int{3, 4}},
		{"long disconnect needs several pages", []model.Candle{hourCandle(3, true), hourCandle(9, false), hourCandle(9, true)}, 0, false, []int{3, 4, 5, 6, 7, 8, 9}},
		{"reconnects on a closed candle", []model.Candle{hourCandle(3, true), hourCandle(6, true)}, 0, false, []int{3, 4, 5, 6}},
		{"retries failed requests", []model.Candle{hourCandle(5, true)}, 2, false, []int{3, 4, 5}},
		{"keeps streaming when history is unavailable", []model.Candle{hourCandle(5, true), hourCandle(6, true)}, 3, false, []int{5, 6}},
		{"off by default", []model.Candle{hourCandle(5, true)}, 0, true, []int{5}},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			exchange := &historyExchange{live: tc.live, pageSize: 2, failures: tc.failures}
			feed := NewDataFeed(exchange)
			if !tc.disabled {
				feed.EnableBackfill()
			}
			feed.Preload("BTCUSDT", "1h", []model.Candle{hourCandle(1, true), hourCandle(2, true)})

			received := make(chan int, 20)
			feed.Subscribe("BTCUSDT", "1h", func(candle model.Candle) {
				received <- int(candle.Time.Sub(start) / time.Hour)
			}, true)
			feed.Start(context.Background(), false)

			for _, want := range tc.want {
				select {
				case got := <-received:
					require.Equal(t, want, got)
				case <-time.After(5 * time.Second):
					t.Fatalf("candle %d not delivered", want)
				}
			}
			time.Sleep(10 * time.Millisecond)
			require.Empty(t, received, "unexpected extra candles")
		})
	}
}
