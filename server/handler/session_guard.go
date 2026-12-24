package handler

import (
	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/service"
	"github.com/rodrigo-brito/ninjabot/strategy"
	"github.com/rodrigo-brito/ninjabot/tools/log"
)

// exitGuard adds a stop-loss and a take-profit to a strategy. It watches the
// live price inside each candle and sells the whole position at market, so no
// order rests on the book and nothing has to be restored when a session resumes.
//
// Levels are measured from the average entry price of what the bot bought; an
// asset the session started with has no entry price and is left alone.
type exitGuard struct {
	strategy.Strategy
	stopLossPct   float64
	takeProfitPct float64
	// entryPrice returns the average entry price of a pair, 0 when unknown.
	entryPrice func(pair string) float64
	// setReason labels the orders created until it is called with "".
	setReason func(reason model.OrderReason)
}

// OnPartialCandle checks the exits on every price update.
func (g *exitGuard) OnPartialCandle(df *model.Dataframe, broker service.Broker) {
	g.exit(df, broker)
}

// OnCandle checks the exits at the close, then lets the strategy trade unless
// the position was just closed.
func (g *exitGuard) OnCandle(df *model.Dataframe, broker service.Broker) {
	if g.exit(df, broker) {
		return
	}
	g.Strategy.OnCandle(df, broker)
}

func (g *exitGuard) exit(df *model.Dataframe, broker service.Broker) bool {
	reason := g.triggered(g.entryPrice(df.Pair), df.Close.Last(0))
	if reason == "" {
		return false
	}
	asset, _, err := broker.Position(df.Pair)
	if err != nil {
		log.Errorf("%s: position of %s: %v", reason, df.Pair, err)
		return false
	}
	if asset <= 0 {
		return false
	}

	g.setReason(reason)
	defer g.setReason("")
	if _, err := broker.CreateOrderMarket(model.SideTypeSell, df.Pair, asset); err != nil {
		log.Errorf("%s: sell %s: %v", reason, df.Pair, err)
		return false
	}
	return true
}

// triggered returns which exit the price reached, or "".
func (g *exitGuard) triggered(entry, price float64) model.OrderReason {
	if entry <= 0 || price <= 0 {
		return ""
	}
	change := (price/entry - 1) * 100
	switch {
	case g.stopLossPct > 0 && change <= -g.stopLossPct:
		return model.OrderReasonStopLoss
	case g.takeProfitPct > 0 && change >= g.takeProfitPct:
		return model.OrderReasonTakeProfit
	}
	return ""
}
