export type StrategyParams = 'ema' | 'dca' | 'fib' | 'none';

export interface StrategyDefinition {
  value: string;
  label: string;
  params: StrategyParams;
  /** Strategies tuned for one timeframe force it in the setup form. */
  fixedTimeframe?: string;
  /** Preselected in the backtest form for strategies that accept any timeframe. */
  recommendedTimeframe?: string;
  /** Places its own stop-loss and take-profit, so realtime sessions cannot add another. */
  ownExits?: boolean;
  /** Short style label shown next to the name, e.g. "Trend following". */
  style: string;
  /** One-sentence explanation for tooltips and the setup form. */
  summary: string;
  /** Rules, mirroring strategy/strategies/*.go. Keep in sync with the Go code. */
  entry: string;
  exit: string;
  sizing: string;
  bestFor: string[];
  avoidWhen: string[];
  /** How to read this strategy's backtest results. */
  tip?: string;
  /** Whether realtime signal sessions can run it. */
  realtime: boolean;
  /** Backtest history that gives enough trades to judge the strategy. */
  recommendedDays: number;
}

export const STRATEGIES: StrategyDefinition[] = [
  {
    value: 'emacross',
    label: 'EMA Crossover',
    params: 'ema',
    recommendedTimeframe: '4h',
    style: 'Trend following',
    summary: 'Buys when a fast EMA crosses above a slow SMA and sells when it crosses back below.',
    entry: 'On a closed candle, the fast EMA crosses above the slow SMA while you hold at least 10 USDT.',
    exit: 'On a closed candle, the fast EMA crosses below the slow SMA. There is no stop-loss.',
    sizing: 'Buys with the whole quote balance and sells the whole position.',
    bestFor: [
      'Markets with clear, lasting up-trends',
      'A first strategy to test: two parameters, easy to read on the chart',
    ],
    avoidWhen: [
      'Sideways, choppy markets: frequent crosses cause many small losing trades',
      'You need protection against sudden crashes (no stop-loss)',
    ],
    tip: 'Shorter periods (e.g. 5/13) react faster but give more false signals; longer ones (e.g. 20/50) trade less and lag more.',
    realtime: true,
    recommendedDays: 180,
  },
  {
    value: 'dca',
    label: 'DCA (Dollar Cost Averaging)',
    params: 'dca',
    fixedTimeframe: '1d',
    style: 'Accumulation',
    summary: 'Buys a fixed USDT amount every N days, whatever the price, and never sells.',
    entry: 'On the first daily candle, then every time the chosen interval has passed since the last buy.',
    exit: 'None: it only accumulates.',
    sizing:
      'Spends the fixed amount per buy; the last buy uses what is left (at least 10 USDT), then it stops.',
    bestFor: [
      'Long-term accumulation of an asset you believe in',
      'Avoiding market timing: the average entry price smooths out volatility',
    ],
    avoidWhen: [
      'You want trades that take profit',
      'Long bear markets: the position stays at an unrealized loss',
    ],
    tip: 'DCA never closes a trade, so win rate and trade counts stay at 0. Judge it by final portfolio and gross profit.',
    realtime: false,
    recommendedDays: 365,
  },
  {
    value: 'ocosell',
    label: 'OCO Sell (Stochastic)',
    params: 'none',
    fixedTimeframe: '1d',
    ownExits: true,
    style: 'Swing / mean reversion',
    summary: 'Buys when the Stochastic turns up and immediately sets a +10% take-profit and a -5% stop-loss.',
    entry: 'On a daily close, Stochastic %K (8, 3, 3) crosses above %D.',
    exit: 'An OCO order: take profit at +10% or stop-loss at -5% from the entry price, whichever is hit first.',
    sizing:
      'Up to 4,000 of the quote asset (e.g. USDT) per signal, or the whole balance if less. A new signal can open another position.',
    bestFor: [
      'Markets swinging up and down in a range by 10% or more',
      'Fixed risk: every trade risks 5% to make 10% (2:1 reward/risk)',
    ],
    avoidWhen: [
      'Strong down-trends: the -5% stop is hit again and again',
      'Very calm markets: neither level is reached for a long time',
    ],
    tip: 'Each closed trade should show about +10% or -5%, minus the fees. Profit depends on win rate: above ~34% wins is profitable before fees.',
    realtime: true,
    recommendedDays: 365,
  },
  {
    value: 'trailingstop',
    label: 'Trailing Stop',
    params: 'none',
    fixedTimeframe: '4h',
    style: 'Trend following with stop',
    summary: 'Enters on an EMA 8 / SMA 21 cross and exits with a stop that follows the price up.',
    entry: 'On a closed 4h candle, EMA 8 crosses above SMA 21 while there is no open position.',
    exit: 'The stop starts at the entry candle low and rises only when the price makes a new high (never down). It sells when the price touches it, checked inside the candle.',
    sizing: 'Buys with the whole quote balance and sells the whole position.',
    bestFor: [
      'Strong trends: lets winners run while locking in gains',
      'Limiting the loss of a failed entry',
    ],
    avoidWhen: [
      'Choppy markets: normal pullbacks hit the stop early',
      'Very volatile coins where the entry candle low is far from the price',
    ],
    tip: 'Backtests feed hourly candles so the stop reacts inside each 4h candle, like it would live.',
    realtime: false,
    recommendedDays: 180,
  },
  {
    value: 'turtle',
    label: 'Turtle Trading',
    params: 'none',
    fixedTimeframe: '4h',
    style: 'Breakout',
    summary: 'Buys a breakout to a new 40-candle high and sells on a new 20-candle low.',
    entry: 'With no open position, the 4h close is the highest close of the last 40 candles.',
    exit: 'The 4h close is the lowest close of the last 20 candles.',
    sizing: 'Buys with half of the quote balance, keeping the rest in USDT.',
    bestFor: [
      'Markets breaking out of a range into a long trend',
      'Riding big moves for weeks with few trades',
    ],
    avoidWhen: [
      'Range-bound markets: false breakouts buy the top of the range',
      'You want quick exits: waiting for a 20-candle low gives back part of the gain',
    ],
    tip: 'Expect a low win rate with a few large winners; payoff and profit factor matter more than win rate.',
    realtime: true,
    recommendedDays: 180,
  },
  {
    value: 'fibonacci',
    label: 'Fibonacci Pullback',
    params: 'fib',
    fixedTimeframe: '4h',
    ownExits: true,
    style: 'Pullback in a trend',
    summary:
      'Buys a pullback to the 0.5 or 0.618 Fibonacci retracement of the latest up-leg, with a target at the swing high and a stop at 0.786.',
    entry:
      'The up-leg starts at a confirmed swing low (the lowest low of the pivot length on each side) and ends at the highest high since; it must span at least 3 ATR(14). On a closed 4h candle above the 200 EMA, within 20 candles of the swing high, this or the previous candle reached the entry level without breaking 0.786, and the candle closed green above it.',
    exit: 'An OCO order: take profit at the swing high or stop-loss at the 0.786 retracement, whichever is hit first.',
    sizing: 'Buys with the whole quote balance; one trade at a time per pair and one trade per up-leg.',
    bestFor: [
      'Up-trends that move in waves with clear pullbacks',
      'Defined risk: the stop and target come from the chart before entering',
    ],
    avoidWhen: [
      'Down-trends or long ranges below the 200 EMA: it stays out',
      'Sharp V-shaped moves that never pull back to the entry level',
    ],
    tip: 'The chart draws the levels of the leg known at each candle: they stay flat while the leg holds, step up on a new high and disappear when the swing low breaks. Entries are strict: expect few trades and compare 0.5 with 0.618.',
    realtime: true,
    recommendedDays: 180,
  },
  {
    value: 'supertrend',
    label: 'Supertrend',
    params: 'none',
    recommendedTimeframe: '4h',
    style: 'Trend following',
    summary:
      'Buys when the price closes above the Supertrend line and sells when it closes below. The line trails the price by 3 ATR, so it adapts to volatility.',
    entry: 'On a closed candle, the close crosses above the Supertrend (10, 3) line with no open position.',
    exit: 'A candle closes below the Supertrend line, which only moves up while the trend lasts.',
    sizing: 'Buys with the whole quote balance and sells the whole position.',
    bestFor: [
      'Long trends with normal pullbacks: small dips do not trigger the exit',
      'Coins whose volatility changes over time: the stop distance follows the ATR',
    ],
    avoidWhen: [
      'Sideways markets: each flip buys high and sells low',
      'You want a small fixed loss: 3 ATR can be far from the entry',
    ],
    tip: 'Works on any timeframe; start with 4h. The line is green while the strategy wants to hold and red while it stays out.',
    realtime: true,
    recommendedDays: 365,
  },
  {
    value: 'rsipullback',
    label: 'RSI Pullback',
    params: 'none',
    recommendedTimeframe: '4h',
    style: 'Buy the dip in an up-trend',
    summary: 'In an up-trend (above the 200 EMA), buys when RSI recovers from a dip and sells into strength.',
    entry: 'On a closed candle above the 200 EMA, RSI 14 crosses back above 40, with no open position.',
    exit: 'RSI 14 reaches 65 (dip recovered) or a candle closes below the 200 EMA (trend broken).',
    sizing: 'Buys with the whole quote balance and sells the whole position.',
    bestFor: [
      'Steady up-trends with regular, shallow dips',
      'Shorter trades than trend following: it does not wait for the trend to end',
    ],
    avoidWhen: [
      'Down-trends: it stays out while the price is below the 200 EMA',
      'Explosive rallies: RSI 65 is reached early and the rest of the move is missed',
    ],
    tip: 'Needs 201 candles before the first trade: about 34 days on 4h, 7 months on 1d. Closes below the EMA cause many small losses, so judge it by profit factor, not win rate.',
    realtime: true,
    recommendedDays: 365,
  },
  {
    value: 'squeeze',
    label: 'Bollinger Squeeze',
    params: 'none',
    recommendedTimeframe: '4h',
    style: 'Volatility breakout',
    summary:
      'Waits for the Bollinger Bands to get unusually narrow, then buys the breakout above the upper band.',
    entry:
      'The Bollinger Bands (20, 2) were at their narrowest of the last 120 candles within the 10 candles before, and a candle closes above the upper band, with no open position.',
    exit: 'A candle closes below the middle band (SMA 20).',
    sizing: 'Buys with the whole quote balance and sells the whole position.',
    bestFor: [
      'Quiet consolidations that end in a strong move',
      'Trading rarely: it stays in cash until volatility dries up',
    ],
    avoidWhen: [
      'Markets that are always volatile: a squeeze seldom forms',
      'Weak breakouts that fall straight back into the range',
    ],
    tip: 'Expect few trades. Use a long history (or a shorter timeframe) before judging the result.',
    realtime: true,
    recommendedDays: 365,
  },
];

/** Strategies the realtime signal engine can run. */
export const REALTIME_STRATEGIES = STRATEGIES.filter((strategy) => strategy.realtime);

export function getStrategy(value: string) {
  return STRATEGIES.find((strategy) => strategy.value === value);
}

/** Which strategy fits which market, for the guide's quick pick table. */
export const STRATEGY_PICKS: { situation: string; strategy: string }[] = [
  { situation: 'Clear up-trend, you want simple signals', strategy: 'emacross' },
  { situation: 'Strong trend, you want to protect profits', strategy: 'trailingstop' },
  { situation: 'Range that may break out into a big move', strategy: 'turtle' },
  { situation: 'Price swinging up and down in a range', strategy: 'ocosell' },
  { situation: 'Up-trend with regular pullbacks', strategy: 'fibonacci' },
  { situation: 'Long trend with changing volatility', strategy: 'supertrend' },
  { situation: 'Steady up-trend with shallow dips', strategy: 'rsipullback' },
  { situation: 'Quiet market that may explode upwards', strategy: 'squeeze' },
  { situation: 'Long-term buying, no market timing', strategy: 'dca' },
];
