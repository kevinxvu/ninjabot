package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	exbinance "github.com/rodrigo-brito/ninjabot/exchange/binance"
	"github.com/rodrigo-brito/ninjabot/plot"
	serverhandler "github.com/rodrigo-brito/ninjabot/server/handler"
	serverws "github.com/rodrigo-brito/ninjabot/server/ws"
	storagesqlite "github.com/rodrigo-brito/ninjabot/storage/sqlite"
	"gorm.io/gorm"
)

type Server struct {
	handler *serverhandler.Handler
}

func NewServer(chart *plot.Chart, cfg Config) (*Server, error) {
	connect := func() (*exbinance.Binance, error) {
		return exbinance.NewBinance(context.Background(), exbinance.WithBinanceCredentials(cfg.APIKey, cfg.APISecret))
	}
	exc, err := connect()
	if err != nil {
		// Keep serving: endpoints that need Binance answer 503 until the
		// background retry succeeds.
		fmt.Printf("Warning: Could not connect to Binance: %v\n", err)
	}
	wsManager := serverws.NewMarketWebsocketManager()

	defaultPairs := []string{"BTCUSDT", "ETHUSDT", "SOLUSDT", "BNBUSDT"}
	wsManager.StartTickerSubscription(defaultPairs)

	pairsData := make(map[string]serverhandler.PairInfo)
	fileData, err := os.ReadFile("exchange/pairs.json")
	if err == nil {
		if err := json.Unmarshal(fileData, &pairsData); err != nil {
			fmt.Printf("Warning: Could not parse pairs.json: %v\n", err)
		}
	} else {
		fmt.Printf("Warning: Could not load pairs.json: %v\n", err)
	}

	var isTrading func(string) bool
	if exc != nil {
		isTrading = exc.IsTrading
	}
	allPairs := pairsData
	pairsData = tradablePairs(allPairs, isTrading)

	dbStorage, err := storagesqlite.FromSQL(sqlite.Open(cfg.DBPath), &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("open SQLite database %s: %w", cfg.DBPath, err)
	}

	h := serverhandler.New(chart, exc, wsManager, pairsData, dbStorage)
	if exc == nil {
		go func() {
			exc := retryConnect(connect)
			h.SetExchange(exc, tradablePairs(allPairs, exc.IsTrading))
		}()
	}

	return &Server{handler: h}, nil
}

// retryConnect calls connect until it succeeds, e.g. when the machine booted
// before its network was up.
func retryConnect(connect func() (*exbinance.Binance, error)) *exbinance.Binance {
	const maxDelay = time.Minute
	for delay := 5 * time.Second; ; delay = min(delay*2, maxDelay) {
		time.Sleep(delay)
		exc, err := connect()
		if err == nil {
			fmt.Println("Connected to Binance")
			return exc
		}
		fmt.Printf("Warning: Still no connection to Binance: %v\n", err)
	}
}

func (s *Server) Start(ctx context.Context, port int) error {
	mux := SetupRouter(s.handler)

	httpServer := &http.Server{
		Addr:    fmt.Sprintf(":%d", port),
		Handler: mux,
	}

	go func() {
		<-ctx.Done()
		_ = httpServer.Shutdown(context.Background())
	}()

	fmt.Printf("UI → http://localhost:%d\n", port)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// tradablePairs drops pairs the web app cannot use: delivery futures
// contracts (e.g. "BTCUSDT_260327") and, when isTrading is known, every symbol
// that is not currently trading on Binance spot (delisted pairs, leveraged
// tokens, futures-only symbols such as "1000PEPEUSDT"). Backtests and realtime
// signals both read spot klines.
func tradablePairs(pairs map[string]serverhandler.PairInfo, isTrading func(string) bool) map[string]serverhandler.PairInfo {
	result := make(map[string]serverhandler.PairInfo, len(pairs))
	for pair, info := range pairs {
		if strings.Contains(pair, "_") {
			continue
		}
		if isTrading != nil && !isTrading(pair) {
			continue
		}
		result[pair] = info
	}
	return result
}
