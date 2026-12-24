package strategies

import (
	"github.com/markcheno/go-talib"

	"github.com/rodrigo-brito/ninjabot/indicator"
	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/service"
	"github.com/rodrigo-brito/ninjabot/strategy"
)

const (
	squeezePeriod    = 20
	squeezeDeviation = 2.0
	// squeezeLookback is the window whose narrowest bands define a squeeze.
	squeezeLookback = 120
	// squeezeRecent is how many candles a squeeze stays valid for a breakout.
	squeezeRecent = 10
)

// Squeeze buys volatility breakouts. The Bollinger Bands (20, 2) must have been
// at their narrowest of 120 candles within the 10 candles before the breakout;
// it then enters on a close above the upper band and leaves on a close below
// the middle band.
type Squeeze struct {
	timeframe string
}

// NewSqueeze returns a Squeeze strategy; the timeframe defaults to 4h.
func NewSqueeze(timeframe string) *Squeeze {
	if timeframe == "" {
		timeframe = "4h"
	}
	return &Squeeze{timeframe: timeframe}
}

func (s *Squeeze) Timeframe() string {
	return s.timeframe
}

// WarmupPeriod covers the band width lookback on the previous candle.
func (s *Squeeze) WarmupPeriod() int {
	return squeezePeriod + squeezeLookback
}

func (s *Squeeze) Indicators(df *model.Dataframe) []strategy.ChartIndicator {
	upper, middle, lower := indicator.BB(df.Close, squeezePeriod, squeezeDeviation, talib.SMA)
	width := make([]float64, len(middle))
	for i := range width {
		if middle[i] > 0 {
			width[i] = (upper[i] - lower[i]) / middle[i]
		}
	}
	df.Metadata["bb_upper"], df.Metadata["bb_middle"] = upper, middle
	df.Metadata["width_min"] = indicator.Min(width, squeezeLookback)
	df.Metadata["width_recent"] = indicator.Min(width, squeezeRecent)

	return []strategy.ChartIndicator{{
		Overlay:   true,
		GroupName: "Bollinger",
		Time:      df.Time,
		Warmup:    squeezePeriod - 1,
		Metrics: []strategy.IndicatorMetric{
			{Name: "upper", Color: "#0ea5e9", Style: strategy.StyleLine, Values: upper},
			{Name: "middle", Color: "#94a3b8", Style: strategy.StyleLine, Values: middle},
			{Name: "lower", Color: "#0ea5e9", Style: strategy.StyleLine, Values: lower},
		},
	}}
}

func (s *Squeeze) OnCandle(df *model.Dataframe, broker service.Broker) {
	// The previous candle, because the breakout itself widens the bands.
	squeezed := df.Metadata["width_recent"].Last(1) <= df.Metadata["width_min"].Last(1)
	breakout := df.Close.Crossover(df.Metadata["bb_upper"])

	tradeLong(df, broker, squeezed && breakout, df.Close.Last(0) < df.Metadata["bb_middle"].Last(0))
}
