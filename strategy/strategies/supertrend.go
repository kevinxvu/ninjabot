package strategies

import (
	"github.com/rodrigo-brito/ninjabot/indicator"
	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/service"
	"github.com/rodrigo-brito/ninjabot/strategy"
)

const (
	supertrendATRPeriod = 10
	supertrendFactor    = 3.0
	// supertrendWarmup lets the band state, which depends on its own past,
	// forget the candles before the first ATR value.
	supertrendWarmup = 100
)

// Supertrend follows the Supertrend (10, 3) line: it buys when the close flips
// above the line and sells when it falls below. The line trails the price by 3
// ATRs, so the exit widens in volatile markets and tightens in calm ones.
type Supertrend struct {
	timeframe string
}

// NewSupertrend returns a Supertrend strategy; the timeframe defaults to 4h.
func NewSupertrend(timeframe string) *Supertrend {
	if timeframe == "" {
		timeframe = "4h"
	}
	return &Supertrend{timeframe: timeframe}
}

func (s *Supertrend) Timeframe() string {
	return s.timeframe
}

func (s *Supertrend) WarmupPeriod() int {
	return supertrendWarmup
}

func (s *Supertrend) Indicators(df *model.Dataframe) []strategy.ChartIndicator {
	line := indicator.SuperTrend(df.High, df.Low, df.Close, supertrendATRPeriod, supertrendFactor)
	df.Metadata["supertrend"] = line

	// Two colors on the chart; zero values leave a gap.
	up := make(model.Series[float64], len(line))
	down := make(model.Series[float64], len(line))
	for i, value := range line {
		if df.Close[i] > value {
			up[i] = value
		} else {
			down[i] = value
		}
	}

	return []strategy.ChartIndicator{{
		Overlay:   true,
		GroupName: "Supertrend",
		Time:      df.Time,
		Warmup:    supertrendATRPeriod,
		Metrics: []strategy.IndicatorMetric{
			{Name: "up", Color: "#16a34a", Style: strategy.StyleLine, Values: up},
			{Name: "down", Color: "#ef4444", Style: strategy.StyleLine, Values: down},
		},
	}}
}

func (s *Supertrend) OnCandle(df *model.Dataframe, broker service.Broker) {
	line := df.Metadata["supertrend"]
	tradeLong(df, broker, df.Close.Crossover(line), df.Close.Last(0) < line.Last(0))
}
