package model

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPopLockDeliversInOrder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const total = 500
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	q := NewPriorityQueue(nil)
	q.Push(Candle{Time: start}) // queued before anyone listens
	items := q.PopLock(ctx)
	go func() {
		for i := 1; i < total; i++ {
			q.Push(Candle{Time: start.Add(time.Duration(i) * time.Minute)})
		}
	}()

	for i := range total {
		select {
		case item := <-items:
			require.Equal(t, start.Add(time.Duration(i)*time.Minute), item.(Candle).Time)
		case <-time.After(5 * time.Second):
			t.Fatalf("item %d not delivered", i)
		}
	}
}

func TestPriorityQueueKeepsArrivalOrderOfEqualItems(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	q := NewPriorityQueue(nil)
	for i := range 20 {
		q.Push(Candle{Pair: "BTCUSDT", Time: at, Close: float64(i)})
	}
	for i := range 20 {
		require.Equal(t, float64(i), q.Pop().(Candle).Close)
	}
}
