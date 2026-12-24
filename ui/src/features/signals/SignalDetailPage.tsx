import { useCallback, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { ArrowLeft, Download, Play, Square, Trash2 } from 'lucide-react';
import { getErrorMessage } from '@/api/client';
import { signalsApi } from '@/api/signals';
import type { MarketCandle, MarketSocketMessage } from '@/api/types';
import { EquityChart } from '@/components/charts/EquityChart';
import { PriceChart } from '@/components/charts/PriceChart';
import { EmptyState } from '@/components/common/EmptyState';
import { ErrorAlert } from '@/components/common/ErrorAlert';
import { LoadingState } from '@/components/common/LoadingState';
import { SectionCard } from '@/components/common/SectionCard';
import { SessionStatusBadge } from '@/components/common/StatusBadge';
import { PageHeader } from '@/components/layout/PageHeader';
import { Button } from '@/components/ui/button';
import { useAsync } from '@/hooks/useAsync';
import { useMarketSocket } from '@/hooks/useMarketSocket';
import { SessionMeta } from './components/SessionMeta';
import { TelegramAlertToggle } from './components/TelegramAlertToggle';
import { SessionStatsGrid } from './components/SessionStatsGrid';
import { SignalHistory } from './components/SignalHistory';
import { canStop } from './sessionLabels';
import { liveSessionStats } from './sessionStats';
import { useSessionActions } from './useSessionActions';

export function SignalDetailPage() {
  const { id = '' } = useParams();
  const navigate = useNavigate();

  const session = useAsync(`signal:${id}`, () => signalsApi.get(id));
  const chart = useAsync(session.data ? `signal-chart:${id}` : null, () => signalsApi.getChart(id));
  const [currentPrice, setCurrentPrice] = useState(0);
  const [realtimeCandle, setRealtimeCandle] = useState<MarketCandle | null>(null);
  const [alertError, setAlertError] = useState<string | null>(null);

  const { reload: reloadSession, mutate: mutateSession } = session;
  const { reload: reloadChart } = chart;
  const refresh = useCallback(() => {
    reloadSession();
    reloadChart();
  }, [reloadSession, reloadChart]);

  const actions = useSessionActions((action) =>
    action === 'delete' ? navigate('/realtime-signals') : refresh(),
  );

  const pair = session.data?.pair;
  const timeframe = session.data?.timeframe;
  const running = session.data?.status === 'running';

  const handleSocketMessage = useCallback(
    (message: MarketSocketMessage) => {
      if (message.type === 'TICKER' && message.pair === pair) {
        setCurrentPrice(message.price);
      } else if (message.type === 'CANDLE' && message.pair === pair && message.timeframe === timeframe) {
        setRealtimeCandle(message.data);
        // Tickers only cover the main pairs; the open candle's close is the last price of any pair.
        setCurrentPrice(message.data.Close);
        // Refetch the chart only when a candle closes so backend indicators stay authoritative;
        // the session itself only changes when an order arrives.
        if (message.data.Complete) reloadChart();
      } else if (message.type === 'ORDER' && message.session_id === id) {
        mutateSession(
          (prev) =>
            prev && {
              ...prev,
              orders: [message.data, ...(prev.orders ?? []).filter((order) => order.id !== message.data.id)],
            },
        );
        refresh();
      }
    },
    [pair, timeframe, id, refresh, reloadChart, mutateSession],
  );

  // Stopped sessions don't need realtime price updates.
  useMarketSocket({
    pair,
    timeframe,
    enabled: running,
    onMessage: handleSocketMessage,
    onReconnect: refresh,
  });

  if (session.loading) return <LoadingState />;
  if (!session.data) {
    return (
      <EmptyState
        title="Session not found"
        action={
          <Button asChild variant="link">
            <Link to="/realtime-signals">Back to list</Link>
          </Button>
        }
      />
    );
  }

  const data = session.data;
  const pending = actions.isPending(data.id);
  const stats = running ? liveSessionStats(data, currentPrice) : data.stats;

  return (
    <>
      <PageHeader
        title={
          <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
            {data.pair}
            <SessionStatusBadge status={data.status} />
          </span>
        }
        actions={
          <>
            <TelegramAlertToggle
              sessionId={data.id}
              enabled={!!data.telegram_alerts}
              onChange={(telegram_alerts) => mutateSession((prev) => prev && { ...prev, telegram_alerts })}
              onError={setAlertError}
            />
            {canStop(data) ? (
              <Button
                variant="outline"
                className="text-warning hover:text-warning"
                disabled={pending}
                onClick={() => actions.stop(data.id)}
              >
                <Square /> Stop Bot
              </Button>
            ) : (
              <Button
                variant="outline"
                className="text-success hover:text-success"
                disabled={pending}
                onClick={() => actions.resume(data.id)}
              >
                <Play /> Resume Bot
              </Button>
            )}
            <Button
              variant="outline"
              size="icon"
              className="text-destructive hover:text-destructive"
              aria-label="Delete session"
              disabled={pending}
              onClick={() => actions.requestDelete(data.id)}
            >
              <Trash2 />
            </Button>
            <Button asChild variant="secondary">
              <Link to="/realtime-signals">
                <ArrowLeft /> Back to List
              </Link>
            </Button>
          </>
        }
      >
        <SessionMeta session={data} />
      </PageHeader>

      {data.error && (
        <ErrorAlert
          title={data.auto_resume ? 'Bot is down, retrying automatically' : 'Bot failed'}
          message={data.error}
          className="mb-6"
        />
      )}
      {actions.error && <ErrorAlert message={actions.error} className="mb-6" />}
      {alertError && <ErrorAlert message={alertError} className="mb-6" />}

      {stats && (
        <div className="mb-4 sm:mb-6">
          <SessionStatsGrid stats={stats} />
        </div>
      )}

      <div className="grid grid-cols-1 gap-4 sm:gap-6 xl:grid-cols-4">
        <div className="flex min-w-0 flex-col gap-4 sm:gap-6 lg:min-h-[500px] xl:col-span-3">
          {!!chart.error && (
            <ErrorAlert
              title="Chart unavailable"
              message={getErrorMessage(chart.error, 'Failed to load chart')}
            />
          )}
          {chart.loading ? (
            <LoadingState label="Loading chart..." />
          ) : (
            <PriceChart
              data={chart.data}
              currentPrice={running ? currentPrice : 0}
              realtimeCandle={running ? realtimeCandle : null}
              timeframe={data.timeframe}
            />
          )}

          {!!chart.data?.equity_values?.length && (
            <SectionCard title="Portfolio Equity">
              <EquityChart data={chart.data} />
            </SectionCard>
          )}
        </div>

        <SectionCard
          title="Signal History"
          className="max-h-[480px] overflow-hidden sm:max-h-[600px]"
          contentClassName="overflow-y-auto"
          action={
            !!data.orders?.length && (
              <Button asChild variant="outline" size="sm">
                <a href={signalsApi.historyCsvUrl(data.id)} download>
                  <Download /> CSV
                </a>
              </Button>
            )
          }
        >
          <SignalHistory events={data.events ?? []} orders={data.orders ?? []} />
        </SectionCard>
      </div>

      {actions.confirmDialog}
    </>
  );
}
