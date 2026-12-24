package ws

import (
	"context"
	"log"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	gobinance "github.com/adshao/go-binance/v2"
	"github.com/gorilla/websocket"
	"github.com/jpillora/backoff"
	exbinance "github.com/rodrigo-brito/ninjabot/exchange/binance"
	"github.com/rodrigo-brito/ninjabot/model"
)

// WSMessage is the envelope for every /ws/market message in both directions.
type WSMessage struct {
	Type string `json:"type"`
	Pair string `json:"pair,omitempty"`
	// Price is only set on TICKER messages; a pointer keeps a 0 price.
	Price     *float64    `json:"price,omitempty"`
	Data      interface{} `json:"data,omitempty"`
	Action    string      `json:"action,omitempty"`
	Timeframe string      `json:"timeframe,omitempty"`
	SessionID string      `json:"session_id,omitempty"`
}

const (
	// clientBufferSize is how many messages may queue for a client before it
	// is considered too slow and dropped.
	clientBufferSize = 256
	writeTimeout     = 10 * time.Second
)

// client owns a connection's write side: only its writer goroutine writes to
// conn, so a slow client never blocks Broadcast or other clients.
type client struct {
	conn *websocket.Conn
	send chan WSMessage
}

func (c *client) writeLoop() {
	for msg := range c.send {
		_ = c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
		if err := c.conn.WriteJSON(msg); err != nil {
			log.Printf("websocket write error: %v", err)
			// Closing the connection makes the read loop exit and call
			// RemoveClient, which closes send and ends this loop.
			c.conn.Close()
			for range c.send {
			}
			return
		}
	}
	c.conn.Close()
}

// streamConnector opens one Binance stream. It calls onEvent for each event and
// returns go-binance's done channel (closed when the connection ends) and stop
// channel (closing it shuts the connection down).
type streamConnector func(onEvent func()) (done, stop chan struct{}, err error)

// candleKey identifies a kline stream.
type candleKey struct {
	pair      string
	timeframe string
}

// candleStream is a kline stream shared by the clients watching it.
type candleStream struct {
	cancel  context.CancelFunc
	clients map[*websocket.Conn]bool
}

// MarketWebsocketManager relays Binance streams to the browser clients. Each
// client watches at most one pair and timeframe; clients watching the same one
// share its stream.
type MarketWebsocketManager struct {
	// clientsMu guards every field below.
	clientsMu    sync.Mutex
	clients      map[*websocket.Conn]*client
	candles      map[candleKey]*candleStream
	watching     map[*websocket.Conn]candleKey
	cancelTicker context.CancelFunc

	// connectCandles is replaced by tests.
	connectCandles func(key candleKey, onCandle func(model.Candle)) streamConnector
}

func NewMarketWebsocketManager() *MarketWebsocketManager {
	return &MarketWebsocketManager{
		clients:        make(map[*websocket.Conn]*client),
		candles:        make(map[candleKey]*candleStream),
		watching:       make(map[*websocket.Conn]candleKey),
		connectCandles: connectBinanceCandles,
	}
}

func (m *MarketWebsocketManager) AddClient(conn *websocket.Conn) {
	c := &client{conn: conn, send: make(chan WSMessage, clientBufferSize)}
	m.clientsMu.Lock()
	m.clients[conn] = c
	m.clientsMu.Unlock()
	go c.writeLoop()
}

// RemoveClient unregisters the connection; its writer closes it once the
// queued messages are flushed.
func (m *MarketWebsocketManager) RemoveClient(conn *websocket.Conn) {
	m.clientsMu.Lock()
	defer m.clientsMu.Unlock()
	m.removeLocked(conn)
}

func (m *MarketWebsocketManager) removeLocked(conn *websocket.Conn) {
	m.unwatchLocked(conn)
	if c, ok := m.clients[conn]; ok {
		delete(m.clients, conn)
		close(c.send)
	}
}

// Broadcast queues msg for every client without blocking. A client whose
// queue is full is dropped.
func (m *MarketWebsocketManager) Broadcast(msg WSMessage) {
	m.clientsMu.Lock()
	defer m.clientsMu.Unlock()

	for conn := range m.clients {
		m.sendLocked(conn, msg)
	}
}

func (m *MarketWebsocketManager) sendLocked(conn *websocket.Conn, msg WSMessage) {
	c, ok := m.clients[conn]
	if !ok {
		return
	}
	select {
	case c.send <- msg:
	default:
		log.Printf("websocket client too slow, dropping connection")
		m.removeLocked(conn)
	}
}

// StartTickerSubscription broadcasts the last price of pairs to every client,
// replacing any previous ticker stream. It returns immediately and keeps the
// stream alive in the background.
func (m *MarketWebsocketManager) StartTickerSubscription(pairs []string) {
	ctx, cancel := context.WithCancel(context.Background())
	m.clientsMu.Lock()
	if m.cancelTicker != nil {
		m.cancelTicker()
	}
	m.cancelTicker = cancel
	m.clientsMu.Unlock()

	go keepStream(ctx, "ticker", func(onEvent func()) (chan struct{}, chan struct{}, error) {
		return gobinance.WsCombinedMarketStatServe(pairs, func(event *gobinance.WsMarketStatEvent) {
			onEvent()
			price, err := strconv.ParseFloat(event.LastPrice, 64)
			if err != nil {
				return
			}
			m.Broadcast(WSMessage{Type: "TICKER", Pair: event.Symbol, Price: &price})
		}, func(err error) {
			log.Printf("Binance ticker stream: %v", err)
		})
	})
}

// SubscribeCandles streams the candles of a pair and timeframe to conn,
// replacing what it watched before. Other clients are not affected.
func (m *MarketWebsocketManager) SubscribeCandles(conn *websocket.Conn, pair, timeframe string) {
	key := candleKey{pair: pair, timeframe: timeframe}

	m.clientsMu.Lock()
	defer m.clientsMu.Unlock()

	if _, ok := m.clients[conn]; !ok {
		return
	}
	if current, ok := m.watching[conn]; ok && current == key {
		return
	}
	m.unwatchLocked(conn)
	m.watching[conn] = key

	if stream, ok := m.candles[key]; ok {
		stream.clients[conn] = true
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	stream := &candleStream{cancel: cancel, clients: map[*websocket.Conn]bool{conn: true}}
	m.candles[key] = stream
	go keepStream(ctx, "candle "+pair+" "+timeframe, m.connectCandles(key, func(candle model.Candle) {
		m.sendCandle(stream, key, candle)
	}))
}

// unwatchLocked removes conn from its candle stream and closes the stream when
// nobody else watches it.
func (m *MarketWebsocketManager) unwatchLocked(conn *websocket.Conn) {
	key, ok := m.watching[conn]
	if !ok {
		return
	}
	delete(m.watching, conn)

	stream := m.candles[key]
	delete(stream.clients, conn)
	if len(stream.clients) == 0 {
		stream.cancel()
		delete(m.candles, key)
	}
}

func (m *MarketWebsocketManager) sendCandle(stream *candleStream, key candleKey, candle model.Candle) {
	m.clientsMu.Lock()
	defer m.clientsMu.Unlock()
	for conn := range stream.clients {
		m.sendLocked(conn, WSMessage{Type: "CANDLE", Pair: key.pair, Timeframe: key.timeframe, Data: candle})
	}
}

func connectBinanceCandles(key candleKey, onCandle func(model.Candle)) streamConnector {
	return func(onEvent func()) (chan struct{}, chan struct{}, error) {
		return gobinance.WsKlineServe(key.pair, key.timeframe, func(event *gobinance.WsKlineEvent) {
			onEvent()
			onCandle(exbinance.CandleFromWsKline(key.pair, event.Kline))
		}, func(err error) {
			log.Printf("Binance candle stream %s %s: %v", key.pair, key.timeframe, err)
		})
	}
}

// keepStream reconnects a stream until ctx is cancelled. Binance closes every
// connection after 24 hours at the latest.
func keepStream(ctx context.Context, name string, connect streamConnector) {
	// go-binance calls onEvent from its read loop, so the reset is only a flag.
	var received atomic.Bool
	ba := &backoff.Backoff{Min: 500 * time.Millisecond, Max: 30 * time.Second}

	for ctx.Err() == nil {
		done, stop, err := connect(func() { received.Store(true) })
		if err != nil {
			log.Printf("Binance %s stream: connect: %v", name, err)
		} else {
			select {
			case <-ctx.Done():
				close(stop)
				return
			case <-done:
			}
		}

		if received.Swap(false) {
			ba.Reset()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(ba.Duration()):
		}
	}
}
