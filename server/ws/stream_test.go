package ws

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"

	"github.com/rodrigo-brito/ninjabot/model"
)

func TestKeepStreamReconnects(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	dials := 0
	stopped := make(chan struct{})
	connected := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		keepStream(ctx, "test", func(onEvent func()) (chan struct{}, chan struct{}, error) {
			dials++
			done, stop := make(chan struct{}), make(chan struct{})
			switch dials {
			case 1:
				return nil, nil, errors.New("dial failed")
			case 2: // dropped by the server
				onEvent()
				close(done)
			default:
				go func() { <-stop; close(stopped) }()
				close(connected)
			}
			return done, stop, nil
		})
	}()

	select {
	case <-connected:
	case <-time.After(10 * time.Second):
		t.Fatal("not reconnected")
	}
	cancel()
	for _, ch := range []chan struct{}{stopped, finished} {
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("stream still open after cancel")
		}
	}
	require.Equal(t, 3, dials)
}

// Two tabs on the same pair but different timeframes only get their own candles.
func TestSubscribeCandlesPerClient(t *testing.T) {
	var mu sync.Mutex
	emit := map[candleKey]func(model.Candle){}
	open := map[candleKey]int{}

	manager := NewMarketWebsocketManager()
	manager.connectCandles = func(key candleKey, onCandle func(model.Candle)) streamConnector {
		return func(func()) (chan struct{}, chan struct{}, error) {
			mu.Lock()
			defer mu.Unlock()
			emit[key] = onCandle
			open[key]++
			stop := make(chan struct{})
			go func() {
				<-stop
				mu.Lock()
				defer mu.Unlock()
				open[key]--
			}()
			return make(chan struct{}), stop, nil
		}
	}
	isOpen := func(key candleKey, want int) {
		t.Helper()
		require.Eventually(t, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return open[key] == want
		}, 5*time.Second, 5*time.Millisecond)
	}

	a, b, c := &websocket.Conn{}, &websocket.Conn{}, &websocket.Conn{}
	queues := map[*websocket.Conn]*client{}
	for _, conn := range []*websocket.Conn{a, b, c} {
		queues[conn] = &client{send: make(chan WSMessage, 10)}
		manager.clients[conn] = queues[conn]
	}
	hour, minute := candleKey{"BTCUSDT", "1h"}, candleKey{"BTCUSDT", "1m"}
	manager.SubscribeCandles(a, "BTCUSDT", "1h")
	manager.SubscribeCandles(b, "BTCUSDT", "1m")
	manager.SubscribeCandles(c, "BTCUSDT", "1h")
	isOpen(hour, 1) // shared by a and c
	isOpen(minute, 1)

	emit[hour](model.Candle{Close: 1})
	require.Len(t, queues[a].send, 1)
	require.Len(t, queues[c].send, 1)
	require.Empty(t, queues[b].send)
	require.Equal(t, "1h", (<-queues[a].send).Timeframe)

	// Switching away closes a stream only once nobody watches it.
	manager.SubscribeCandles(b, "BTCUSDT", "1h")
	isOpen(minute, 0)
	manager.clientsMu.Lock()
	manager.unwatchLocked(a)
	manager.unwatchLocked(b)
	manager.clientsMu.Unlock()
	isOpen(hour, 1)
	manager.clientsMu.Lock()
	manager.unwatchLocked(c)
	manager.clientsMu.Unlock()
	isOpen(hour, 0)
}
