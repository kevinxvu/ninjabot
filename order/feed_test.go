package order

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/rodrigo-brito/ninjabot/model"
)

func TestFeed_NewOrderFeed(t *testing.T) {
	feed := NewOrderFeed()
	require.NotEmpty(t, feed)
}

func TestFeed_Subscribe(t *testing.T) {
	feed, pair := NewOrderFeed(), "blaus"
	called := make(chan bool, 1)

	feed.Subscribe(pair, func(_ model.Order) {
		called <- true
	}, false)

	feed.Start()
	feed.Publish(model.Order{Pair: pair}, false)
	require.True(t, <-called)
}

func TestFeed_KeepsOrderAndDrainsOnClose(t *testing.T) {
	const n = 1000
	feed, pair := NewOrderFeed(), "blaus"
	var got []int64
	feed.Subscribe(pair, func(o model.Order) { got = append(got, o.ID) }, false)

	// Publishing never waits for consumers, not even before Start.
	for i := range int64(n) {
		if i == n/2 {
			feed.Start()
		}
		feed.Publish(model.Order{ID: i, Pair: pair}, false)
	}
	feed.Close()

	require.Len(t, got, n)
	require.IsIncreasing(t, got)
}
