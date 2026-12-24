package strategies

import (
	"fmt"

	"github.com/rodrigo-brito/ninjabot/indicator"
	"github.com/rodrigo-brito/ninjabot/model"
	"github.com/rodrigo-brito/ninjabot/service"
	"github.com/rodrigo-brito/ninjabot/strategy"
)

const (
	rsiPullbackPeriod = 14
	rsiPullbackTrend  = 200
	rsiPullbackEntry  = 40.0
	rsiPullbackExit   = 65.0
)

// RSIPullback buys dips of an up-trend: above the 200 EMA, it enters when RSI
// 14 recovers through 40 and leaves when RSI reaches 65. A close below the EMA
// means the trend is broken and exits at a loss.
type RSIPullback struct {
	timeframe string
}

// NewRSIPullback returns an RSIPullback strategy; the timeframe defaults to 4h.
func NewRSIPullback(timeframe string) *RSIPullback {
	if timeframe == "" {
		timeframe = "4h"
	}
	return &RSIPullback{timeframe: timeframe}
}

func (r *RSIPullback) Timeframe() string {
	return r.timeframe
}

// WarmupPeriod covers the 200 EMA, the longest indicator, plus one candle.
func (r *RSIPullback) WarmupPeriod() int {
	return rsiPullbackTrend + 1
}

func (r *RSIPullback) Indicators(df *model.Dataframe) []strategy.ChartIndicator {
	df.Metadata["rsi"] = indicator.RSI(df.Close, rsiPullbackPeriod)
	df.Metadata["ema_trend"] = indicator.EMA(df.Close, rsiPullbackTrend)

	return []strategy.ChartIndicator{{
		Overlay:   true,
		GroupName: fmt.Sprintf("EMA %d", rsiPullbackTrend),
		Time:      df.Time,
		Warmup:    rsiPullbackTrend - 1,
		Metrics: []strategy.IndicatorMetric{
			{Color: "#94a3b8", Style: strategy.StyleLine, Values: df.Metadata["ema_trend"]},
		},
	}}
}

func (r *RSIPullback) OnCandle(df *model.Dataframe, broker service.Broker) {
	rsi := df.Metadata["rsi"]
	uptrend := df.Close.Last(0) > df.Metadata["ema_trend"].Last(0)
	recovers := rsi.Last(1) <= rsiPullbackEntry && rsi.Last(0) > rsiPullbackEntry

	tradeLong(df, broker, uptrend && recovers, !uptrend || rsi.Last(0) >= rsiPullbackExit)
}
