package feed

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/StudioSol/set"
	"github.com/xhit/go-str2duration/v2"

	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/service"
	"github.com/rodrigo-brito/ninjabot/tools/log"
)

type DataFeed struct {
	Data chan model.Candle
	Err  chan error
}

type DataFeedSubscription struct {
	exchange                service.Exchange
	Feeds                   *set.LinkedHashSetString
	DataFeeds               map[string]*DataFeed
	SubscriptionsByDataFeed map[string][]Subscription

	backfill bool
	// lastClosed is the open time of the last closed candle of each feed.
	lastClosed map[string]time.Time
}

type Subscription struct {
	onCandleClose bool
	consumer      DataFeedConsumer
}

type DataFeedConsumer func(model.Candle)

func NewDataFeed(exchange service.Exchange) *DataFeedSubscription {
	return &DataFeedSubscription{
		exchange:                exchange,
		Feeds:                   set.NewLinkedHashSetString(),
		DataFeeds:               make(map[string]*DataFeed),
		SubscriptionsByDataFeed: make(map[string][]Subscription),
		lastClosed:              make(map[string]time.Time),
	}
}

// EnableBackfill makes live feeds download the candles that closed while the
// stream was down (or between Preload and the first connection) and deliver
// them, in order, before the next live candle. Call it before Start.
func (d *DataFeedSubscription) EnableBackfill() {
	d.backfill = true
}

func (d *DataFeedSubscription) feedKey(pair, timeframe string) string {
	return fmt.Sprintf("%s--%s", pair, timeframe)
}

func (d *DataFeedSubscription) pairTimeframeFromKey(key string) (pair, timeframe string) {
	parts := strings.Split(key, "--")
	return parts[0], parts[1]
}

func (d *DataFeedSubscription) Subscribe(pair, timeframe string, consumer DataFeedConsumer, onCandleClose bool) {
	key := d.feedKey(pair, timeframe)
	d.Feeds.Add(key)
	d.SubscriptionsByDataFeed[key] = append(d.SubscriptionsByDataFeed[key], Subscription{
		onCandleClose: onCandleClose,
		consumer:      consumer,
	})
}

func (d *DataFeedSubscription) Preload(pair, timeframe string, candles []model.Candle) {
	log.Infof("[SETUP] preloading %d candles for %s-%s", len(candles), pair, timeframe)
	key := d.feedKey(pair, timeframe)
	for _, candle := range candles {
		if !candle.Complete {
			continue
		}

		for _, subscription := range d.SubscriptionsByDataFeed[key] {
			subscription.consumer(candle)
		}
		d.lastClosed[key] = candle.Time
	}
}

const (
	backfillAttempts = 3
	// backfillCooldown spaces the attempts made on open candles, which arrive
	// every second.
	backfillCooldown = 30 * time.Second
)

// backfillRetryDelay is a variable so tests do not wait.
var backfillRetryDelay = time.Second

// gapFiller delivers the closed candles a live feed missed.
type gapFiller struct {
	exchange        service.Exchange
	pair, timeframe string
	interval        time.Duration
	lastClosed      time.Time
	retryAt         time.Time
}

// newGapFiller returns nil when the timeframe has no fixed length ("1M").
func newGapFiller(exchange service.Exchange, pair, timeframe string, lastClosed time.Time) *gapFiller {
	interval, err := str2duration.ParseDuration(timeframe)
	if err != nil || interval <= 0 {
		return nil
	}
	return &gapFiller{
		exchange: exchange, pair: pair, timeframe: timeframe, interval: interval, lastClosed: lastClosed,
	}
}

// missed returns the closed candles between the last one delivered and next,
// oldest first.
func (g *gapFiller) missed(ctx context.Context, next model.Candle) []model.Candle {
	defer func() {
		if next.Complete && next.Time.After(g.lastClosed) {
			g.lastClosed = next.Time
		}
	}()

	if g.lastClosed.IsZero() {
		if !next.Complete {
			g.lastClosed = next.Time.Add(-g.interval)
		}
		return nil
	}
	if !next.Time.After(g.lastClosed.Add(g.interval)) {
		return nil
	}
	// A closed candle ends the gap, so it is the last chance to fill it.
	if !next.Complete && time.Now().Before(g.retryAt) {
		return nil
	}

	candles, err := g.fetch(ctx, next.Time)
	if err != nil {
		g.retryAt = time.Now().Add(backfillCooldown)
		log.Errorf("backfill %s-%s after %s: %v", g.pair, g.timeframe, g.lastClosed.Format(time.RFC3339), err)
		return nil
	}

	missed := make([]model.Candle, 0, len(candles))
	for _, candle := range candles {
		if candle.Complete && candle.Time.After(g.lastClosed) && candle.Time.Before(next.Time) {
			missed = append(missed, candle)
			g.lastClosed = candle.Time
		}
	}
	// Candles the exchange does not have (e.g. trading halts) stay missing.
	g.lastClosed = next.Time.Add(-g.interval)
	log.Infof("backfill %s-%s: %d missed candles", g.pair, g.timeframe, len(missed))
	return missed
}

// fetch downloads the candles from the last closed one up to end. Exchanges
// cap the candles of a response, so it continues from the last one received.
func (g *gapFiller) fetch(ctx context.Context, end time.Time) ([]model.Candle, error) {
	var candles []model.Candle
	for start := g.lastClosed.Add(g.interval); start.Before(end); {
		chunk, err := g.fetchChunk(ctx, start, end.Add(-time.Millisecond))
		if err != nil {
			return nil, err
		}
		if len(chunk) == 0 {
			break
		}
		candles = append(candles, chunk...)
		next := chunk[len(chunk)-1].Time.Add(g.interval)
		if !next.After(start) {
			break
		}
		start = next
	}
	return candles, nil
}

func (g *gapFiller) fetchChunk(ctx context.Context, start, end time.Time) (candles []model.Candle, err error) {
	for attempt := 1; attempt <= backfillAttempts; attempt++ {
		candles, err = g.exchange.CandlesByPeriod(ctx, g.pair, g.timeframe, start, end)
		if err == nil || attempt == backfillAttempts {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(backfillRetryDelay):
		}
	}
	return candles, err
}

func (d *DataFeedSubscription) deliver(key string, candle model.Candle) {
	for _, subscription := range d.SubscriptionsByDataFeed[key] {
		if subscription.onCandleClose && !candle.Complete {
			continue
		}
		subscription.consumer(candle)
	}
}

// Connect opens one candle subscription per feed. The subscriptions end, and
// their channels close, when ctx is cancelled.
func (d *DataFeedSubscription) Connect(ctx context.Context) {
	log.Infof("Connecting to the exchange.")
	for feed := range d.Feeds.Iter() {
		pair, timeframe := d.pairTimeframeFromKey(feed)
		ccandle, cerr := d.exchange.CandlesSubscription(ctx, pair, timeframe)
		d.DataFeeds[feed] = &DataFeed{
			Data: ccandle,
			Err:  cerr,
		}
	}
}

// Start connects the feeds and forwards candles to the subscribers until ctx
// is cancelled. With loadSync it blocks until every feed is drained.
func (d *DataFeedSubscription) Start(ctx context.Context, loadSync bool) {
	d.Connect(ctx)
	wg := new(sync.WaitGroup)
	for key, feed := range d.DataFeeds {
		wg.Add(1)
		var gaps *gapFiller
		if d.backfill && !loadSync {
			pair, timeframe := d.pairTimeframeFromKey(key)
			gaps = newGapFiller(d.exchange, pair, timeframe, d.lastClosed[key])
		}
		go func(key string, feed *DataFeed) {
			errs := feed.Err
			for {
				select {
				case candle, ok := <-feed.Data:
					if !ok {
						wg.Done()
						return
					}
					if gaps != nil {
						for _, missed := range gaps.missed(ctx, candle) {
							d.deliver(key, missed)
						}
					}
					d.deliver(key, candle)
				case err, ok := <-errs:
					if !ok {
						errs = nil // closed: stop selecting on it
						continue
					}
					if err != nil {
						log.Error("dataFeedSubscription/start: ", err)
					}
				}
			}
		}(key, feed)
	}

	log.Infof("Data feed connected.")
	if loadSync {
		wg.Wait()
	}
}
