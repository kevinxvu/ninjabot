package strategies

import (
	"github.com/rodrigo-brito/ninjabot/internal/registry"
	"github.com/rodrigo-brito/ninjabot/strategy"
)

// init registers the built-in strategies that realtime signal sessions can run
// into the global strategy registry. dca and trailingstop are left out: they keep
// their state in memory, so a resumed session would misbehave.
// Importing this package (or strategy/strategies) is enough to make these
// strategies available via registry.Build.
func init() {
	registry.Register("emacross", func(cfg registry.StrategyConfig) strategy.Strategy {
		return NewCrossEMA(cfg.Timeframe, cfg.FastPeriod, cfg.SlowPeriod)
	})

	registry.Register("turtle", func(cfg registry.StrategyConfig) strategy.Strategy {
		return &Turtle{}
	})

	registry.Register("supertrend", func(cfg registry.StrategyConfig) strategy.Strategy {
		return NewSupertrend(cfg.Timeframe)
	})

	registry.Register("rsipullback", func(cfg registry.StrategyConfig) strategy.Strategy {
		return NewRSIPullback(cfg.Timeframe)
	})

	registry.Register("squeeze", func(cfg registry.StrategyConfig) strategy.Strategy {
		return NewSqueeze(cfg.Timeframe)
	})

	registry.Register("fibonacci", func(cfg registry.StrategyConfig) strategy.Strategy {
		return NewFibonacci(cfg.FibPivot, cfg.FibLevel)
	})

	registry.Register("ocosell", func(cfg registry.StrategyConfig) strategy.Strategy {
		return &OCOSell{}
	})
}
