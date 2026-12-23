import { useState, type FormEvent } from 'react';
import { useNavigate, useSearchParams } from 'react-router-dom';
import { Activity, Play, Settings2 } from 'lucide-react';
import { backtestApi } from '@/api/backtest';
import { getErrorMessage } from '@/api/client';
import { marketApi } from '@/api/market';
import type { BacktestRequest } from '@/api/types';
import { ErrorAlert } from '@/components/common/ErrorAlert';
import { FormField } from '@/components/common/FormField';
import { FormSection } from '@/components/common/FormSection';
import { MoneyInput } from '@/components/common/MoneyInput';
import { Spinner } from '@/components/common/Spinner';
import { PageHeader } from '@/components/layout/PageHeader';
import { PairSelect } from '@/components/market/PairSelect';
import { TimeframeSelect } from '@/components/market/TimeframeSelect';
import { maxHistoryDays } from '@/components/market/timeframes';
import { StrategyFields, type StrategyValues } from '@/components/strategy/StrategyFields';
import { getStrategy } from '@/components/strategy/strategies';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { useAsync } from '@/hooks/useAsync';
import { parsePairList, splitPair } from '@/lib/pairs';
import { readJsonStorage, writeStorage } from '@/lib/storage';

const CONFIG_STORAGE_KEY = 'ninjabot_backtest_config';

const DEFAULT_CONFIG: BacktestRequest = {
  pairs: 'BTCUSDT',
  timeframe: '4h',
  days: 180,
  initial_capital: 10000,
  fee_pct: 0.1,
  strategy: 'emacross',
  fast_period: 8,
  slow_period: 21,
  dca_interval: 7,
  dca_buy_amount: 100,
  fib_pivot: 5,
  fib_level: 0.618,
};

/** Restores the last submitted configuration; `strategy` (from the guide's links) overrides the saved one. */
function loadConfig(strategy: string | null): BacktestRequest {
  const config = { ...DEFAULT_CONFIG, ...readJsonStorage<Partial<BacktestRequest>>(CONFIG_STORAGE_KEY) };
  const requested = strategy ? getStrategy(strategy) : undefined;
  if (!requested) return config;
  return { ...config, strategy: requested.value, ...strategyDefaults(requested.value, config.days) };
}

/** Fields that follow the strategy: its fixed or recommended timeframe, and at least its recommended history. */
function strategyDefaults(value: string, days: number): Partial<BacktestRequest> {
  const strategy = getStrategy(value);
  if (!strategy) return {};
  const timeframe = strategy.fixedTimeframe ?? strategy.recommendedTimeframe;
  return {
    ...(timeframe ? { timeframe } : {}),
    days: Math.max(days, strategy.recommendedDays),
  };
}

export function BacktestSetupPage() {
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const [form, setForm] = useState(() => loadConfig(searchParams.get('strategy')));
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // One pair per backtest; older saved configs may still hold a comma-separated list.
  const pair = parsePairList(form.pairs)[0] ?? '';
  // Prefer the server's quote asset; fall back to suffix matching while it loads.
  const pairInfo = useAsync(pair ? `pair-info:${pair}` : null, () =>
    marketApi.getPairsInfo([pair]).then((info) => info[pair] ?? null),
  );
  const quote = pairInfo.data?.quote ?? splitPair(pair).quote;
  const selectedStrategy = getStrategy(form.strategy);
  const fixedTimeframe = selectedStrategy?.fixedTimeframe;
  const recommendedTimeframe = selectedStrategy?.recommendedTimeframe;

  const maxDays = maxHistoryDays(form.timeframe);

  const update = (patch: Partial<BacktestRequest>) => setForm((prev) => ({ ...prev, ...patch }));

  const handleStrategyChange = (patch: Partial<StrategyValues>) => {
    update({ ...patch, ...(patch.strategy ? strategyDefaults(patch.strategy, form.days) : {}) });
  };

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    if (!pair) {
      setError('Please select a trading pair.');
      return;
    }

    setSubmitting(true);
    setError(null);
    try {
      const payload = { ...form, pairs: pair };
      await backtestApi.run(payload);
      writeStorage(CONFIG_STORAGE_KEY, JSON.stringify(payload));
      navigate(`/backtesting/dashboard?pair=${encodeURIComponent(pair)}`);
    } catch (err) {
      setError(getErrorMessage(err, 'Backtest failed'));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="mx-auto max-w-xl sm:py-6">
      <Card className="shadow-card">
        <CardContent className="px-4 pt-2 pb-4 sm:p-8 sm:pt-2">
          <PageHeader
            icon={<Activity />}
            title="New Backtest"
            description="Configure parameters for historical simulation"
            className="mb-8"
          />

          <form onSubmit={handleSubmit} className="space-y-8">
            <FormSection icon={<Settings2 />} title="Environment">
              <FormField label="Trading Pair" htmlFor="pairs">
                <PairSelect id="pairs" value={pair} onChange={(next) => update({ pairs: next })} />
              </FormField>

              <div className="grid grid-cols-1 gap-5 sm:grid-cols-2">
                <FormField
                  label="Timeframe"
                  htmlFor="timeframe"
                  hint={
                    fixedTimeframe
                      ? 'Fixed by the selected strategy.'
                      : recommendedTimeframe &&
                        form.timeframe !== recommendedTimeframe &&
                        `${recommendedTimeframe} recommended for ${selectedStrategy?.label}.`
                  }
                >
                  <TimeframeSelect
                    id="timeframe"
                    value={form.timeframe}
                    disabled={Boolean(fixedTimeframe)}
                    onChange={(timeframe) =>
                      update({ timeframe, days: Math.min(form.days, maxHistoryDays(timeframe)) })
                    }
                  />
                </FormField>
                <FormField
                  label="History (days)"
                  htmlFor="days"
                  hint={
                    selectedStrategy && form.days < selectedStrategy.recommendedDays
                      ? `${selectedStrategy.recommendedDays}+ days recommended for ${selectedStrategy.label}.`
                      : `Up to ${maxDays} days on this timeframe.`
                  }
                >
                  <Input
                    id="days"
                    type="number"
                    min={7}
                    max={maxDays}
                    required
                    value={form.days}
                    onChange={(event) => update({ days: Number(event.target.value) })}
                  />
                </FormField>
              </div>

              <div className="grid grid-cols-1 gap-5 sm:grid-cols-2">
                <FormField label={`Initial Capital (${quote})`} htmlFor="initial_capital">
                  <MoneyInput
                    id="initial_capital"
                    currency={quote}
                    min={10}
                    step="any"
                    required
                    value={form.initial_capital}
                    onChange={(event) => update({ initial_capital: Number(event.target.value) })}
                  />
                </FormField>
                <FormField
                  label="Trading Fee (%)"
                  htmlFor="fee_pct"
                  hint="Charged on every buy and sell. Binance spot: 0.1%."
                >
                  <Input
                    id="fee_pct"
                    type="number"
                    min={0}
                    max={5}
                    step="any"
                    required
                    value={form.fee_pct}
                    onChange={(event) => update({ fee_pct: Number(event.target.value) })}
                  />
                </FormField>
              </div>
            </FormSection>

            <StrategyFields values={form} quote={quote} onChange={handleStrategyChange} />

            <div className="space-y-4 pt-2">
              {error && <ErrorAlert message={error} />}

              {submitting && !error && (
                <div className="flex flex-col items-center gap-3 rounded-lg border bg-muted p-4 text-center text-sm font-medium text-muted-foreground">
                  <Spinner />
                  Analyzing historical data & executing strategy...
                </div>
              )}

              <Button type="submit" size="lg" className="h-12 w-full text-base" disabled={submitting}>
                {!submitting && <Play className="fill-current" />}
                {submitting ? 'Processing...' : 'Run Simulation'}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
