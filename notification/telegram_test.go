package notification

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	tb "gopkg.in/tucnak/telebot.v2"

	"github.com/rodrigo-brito/ninjabot/exchange/paperwallet"
	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/order"
	"github.com/rodrigo-brito/ninjabot/storage/buntdb"
)

func TestTelegram_ManualOrdersWhileStopped(t *testing.T) {
	var (
		mu   sync.Mutex
		sent []string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		sent = append(sent, string(body))
		mu.Unlock()
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1,"chat":{"id":1}}}`)
	}))
	defer server.Close()

	client, err := tb.NewBot(tb.Settings{URL: server.URL, Token: "test", Offline: true})
	require.NoError(t, err)

	db, err := buntdb.FromMemory()
	require.NoError(t, err)
	wallet := paperwallet.NewPaperWallet(context.Background(), "USDT", paperwallet.WithPaperAsset("USDT", 1000))
	wallet.OnCandle(model.Candle{Pair: "BTCUSDT", Close: 100})
	controller := order.NewController(context.Background(), wallet, db, order.NewOrderFeed())
	bot := telegram{orderController: controller, client: client, defaultMenu: &tb.ReplyMarkup{}}
	controller.Start()

	user := &tb.User{ID: 1}
	bot.StopHandle(&tb.Message{Sender: user, Text: "/stop"})
	bot.BuyHandle(&tb.Message{Sender: user, Text: "/buy BTCUSDT 100"})

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, sent, 2)
	require.Contains(t, sent[0], "New orders are rejected until /start")
	require.Contains(t, sent[1], "no order was created")
	_, quote, err := wallet.Position("BTCUSDT")
	require.NoError(t, err)
	require.Equal(t, 1000.0, quote)
}
