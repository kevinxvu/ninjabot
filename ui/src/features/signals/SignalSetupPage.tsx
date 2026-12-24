import { useState, type FormEvent } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { Activity, Bell, Play, Settings2, ShieldCheck } from 'lucide-react';
import { getErrorMessage } from '@/api/client';
import { marketApi } from '@/api/market';
import { settingsApi } from '@/api/settings';
import { signalsApi } from '@/api/signals';
import type { StartSignalRequest } from '@/api/types';
import { ErrorAlert } from '@/components/common/ErrorAlert';
import { FormField } from '@/components/common/FormField';
import { FormSection } from '@/components/common/FormSection';
import { PageHeader } from '@/components/layout/PageHeader';
import { PairSelect } from '@/components/market/PairSelect';
import { TimeframeSelect } from '@/components/market/TimeframeSelect';
import { REALTIME_TIMEFRAME_OPTIONS } from '@/components/market/timeframes';
import { StrategyFields, type StrategyValues } from '@/components/strategy/StrategyFields';
import { REALTIME_STRATEGIES, getStrategy } from '@/components/strategy/strategies';
import { Button } from '@/components/ui/button';
import { Card, CardContent } from '@/components/ui/card';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { useAsync } from '@/hooks/useAsync';
import { minOrderValue, splitPair } from '@/lib/pairs';

const DEFAULT_FORM: StartSignalRequest = {
  pair: 'BTCUSDT',
  timeframe: '1h',
  strategy: 'emacross',
  initial_asset: 'USDT',
  initial_amount: 1000,
  fast_period: 8,
  slow_period: 21,
  fib_pivot: 5,
  fib_level: 0.618,
  fee_pct: 0.1,
  stop_loss_pct: 0,
  take_profit_pct: 0,
};

export function SignalSetupPage() {
  const navigate = useNavigate();
  const [form, setForm] = useState(DEFAULT_FORM);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Prefer the server's asset/quote split; fall back to suffix matching while it loads.
  const pairInfo = useAsync(`pair-info:${form.pair}`, () =>
    marketApi.getPairsInfo([form.pair]).then((info) => info[form.pair] ?? null),
  );
  const fallback = splitPair(form.pair);
  const asset = pairInfo.data?.asset ?? fallback.asset;
  const quote = pairInfo.data?.quote ?? fallback.quote;
  // Default to the quote asset unless the user explicitly picked the base asset.
  const initialAsset = form.initial_asset === asset ? asset : quote;

  const telegram = useAsync('telegram-settings', settingsApi.getTelegram);
  const telegramReady = !!telegram.data?.enabled && telegram.data.has_token && !!telegram.data.chat_id;
  // Alerts default to on once Telegram is configured, until the user flips the switch.
  const telegramAlerts = form.telegram_alerts ?? telegramReady;

  const update = (patch: Partial<StartSignalRequest>) => setForm((prev) => ({ ...prev, ...patch }));

  const strategy = getStrategy(form.strategy);

  const handleStrategyChange = (patch: Partial<StrategyValues>) => {
    const next = patch.strategy ? getStrategy(patch.strategy) : undefined;
    const timeframe = next?.fixedTimeframe ?? next?.recommendedTimeframe;
    update({ ...patch, ...(timeframe ? { timeframe } : {}) });
  };

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      const session = await signalsApi.start({
        ...form,
        initial_asset: initialAsset,
        ...(strategy?.ownExits ? { stop_loss_pct: 0, take_profit_pct: 0 } : {}),
        telegram_alerts: telegramAlerts,
      });
      navigate(`/realtime-signals/${session.id}`);
    } catch (err) {
      setError(getErrorMessage(err, 'Failed to start signal'));
      setSubmitting(false);
    }
  };

  return (
    <div className="mx-auto max-w-2xl sm:py-6">
      <Card className="shadow-card">
        <CardContent className="px-4 pt-2 pb-4 sm:p-8 sm:pt-2">
          <PageHeader
            icon={<Activity />}
            title="New Realtime Signal"
            description="Run a strategy with real-time paper trading"
            className="mb-8"
          />

          <form onSubmit={handleSubmit} className="space-y-8">
            <FormSection icon={<Settings2 />} title="Environment">
              <div className="grid grid-cols-1 gap-5 sm:grid-cols-2">
                <FormField label="Trading Pair" htmlFor="pair">
                  <PairSelect
                    id="pair"
                    value={form.pair}
                    onChange={(pair) => update({ pair, initial_asset: '' })}
                  />
                </FormField>
                <FormField
                  label="Timeframe"
                  htmlFor="timeframe"
                  hint={strategy?.fixedTimeframe && 'Fixed by the selected strategy.'}
                >
                  <TimeframeSelect
                    id="timeframe"
                    value={form.timeframe}
                    options={REALTIME_TIMEFRAME_OPTIONS}
                    disabled={Boolean(strategy?.fixedTimeframe)}
                    onChange={(timeframe) => update({ timeframe })}
                  />
                </FormField>
              </div>

              <div className="grid grid-cols-1 gap-5 sm:grid-cols-2">
                <FormField label="Initial Asset" htmlFor="initial_asset">
                  <Select value={initialAsset} onValueChange={(value) => update({ initial_asset: value })}>
                    <SelectTrigger id="initial_asset" className="w-full bg-card">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value={asset}>{asset} (Base)</SelectItem>
                      <SelectItem value={quote}>{quote} (Quote)</SelectItem>
                    </SelectContent>
                  </Select>
                </FormField>
                <FormField label={`Initial Amount (${initialAsset})`} htmlFor="initial_amount">
                  <Input
                    id="initial_amount"
                    type="number"
                    min={initialAsset === quote ? minOrderValue(quote) : 0}
                    step="any"
                    required
                    value={form.initial_amount}
                    onChange={(event) => update({ initial_amount: Number(event.target.value) })}
                  />
                </FormField>
              </div>
            </FormSection>

            <StrategyFields values={form} strategies={REALTIME_STRATEGIES} onChange={handleStrategyChange} />

            <FormSection icon={<ShieldCheck />} title="Fees & Risk">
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
              {strategy?.ownExits ? (
                <p className="text-sm text-muted-foreground">
                  {strategy.label} sets its own stop-loss and take-profit on every trade.
                </p>
              ) : (
                <div className="grid grid-cols-1 gap-5 sm:grid-cols-2">
                  <FormField
                    label="Stop-Loss (%)"
                    htmlFor="stop_loss_pct"
                    hint="Sells when the price falls this far below the average entry. 0 = off."
                  >
                    <Input
                      id="stop_loss_pct"
                      type="number"
                      min={0}
                      max={99}
                      step="any"
                      required
                      value={form.stop_loss_pct}
                      onChange={(event) => update({ stop_loss_pct: Number(event.target.value) })}
                    />
                  </FormField>
                  <FormField
                    label="Take-Profit (%)"
                    htmlFor="take_profit_pct"
                    hint="Sells when the price rises this far above the average entry. 0 = off."
                  >
                    <Input
                      id="take_profit_pct"
                      type="number"
                      min={0}
                      max={1000}
                      step="any"
                      required
                      value={form.take_profit_pct}
                      onChange={(event) => update({ take_profit_pct: Number(event.target.value) })}
                    />
                  </FormField>
                </div>
              )}
            </FormSection>

            <FormSection icon={<Bell />} title="Notifications">
              <div className="flex items-center justify-between gap-4">
                <div className="space-y-0.5">
                  <Label htmlFor="telegram_alerts" className="text-sm font-medium">
                    Send Telegram alerts
                  </Label>
                  <p className="text-xs text-muted-foreground">
                    {telegramReady ? (
                      'Message your Telegram chat on each BUY/SELL signal. No real orders are placed.'
                    ) : (
                      <>
                        Telegram is not configured yet.{' '}
                        <Link to="/settings" className="font-medium text-primary hover:underline">
                          Set up the bot
                        </Link>{' '}
                        to receive the alerts.
                      </>
                    )}
                  </p>
                </div>
                <Switch
                  id="telegram_alerts"
                  checked={telegramAlerts}
                  onCheckedChange={(telegram_alerts) => update({ telegram_alerts })}
                />
              </div>
            </FormSection>

            <div className="space-y-4 pt-2">
              {error && <ErrorAlert message={error} />}
              <Button type="submit" size="lg" className="h-12 w-full text-base" disabled={submitting}>
                {!submitting && <Play className="fill-current" />}
                {submitting ? 'Starting...' : 'Start Realtime Session'}
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
