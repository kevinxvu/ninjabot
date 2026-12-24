import { Activity, Calendar, Clock, DollarSign, Percent, ShieldCheck, SlidersHorizontal } from 'lucide-react';
import type { SignalSession } from '@/api/types';
import { getStrategy } from '@/components/strategy/strategies';
import { formatNumber } from '@/lib/format';
import { formatClientDateTime } from '@/lib/time';

/** Session config as entered in the setup form (strategy, params, timeframe, capital) plus wallet balances. */
export function SessionMeta({ session }: { session: SignalSession }) {
  const items = [
    {
      icon: <Activity className="text-primary" />,
      content: (
        <>
          Strategy: <strong>{getStrategy(session.strategy)?.label ?? session.strategy}</strong>
        </>
      ),
    },
    ...(session.strategy === 'emacross' && session.fast_period && session.slow_period
      ? [
          {
            icon: <SlidersHorizontal className="text-primary" />,
            content: (
              <>
                Fast EMA: <strong>{session.fast_period}</strong> · Slow SMA:{' '}
                <strong>{session.slow_period}</strong>
              </>
            ),
          },
        ]
      : []),
    ...(session.strategy === 'fibonacci'
      ? [
          {
            icon: <SlidersHorizontal className="text-primary" />,
            content: (
              <>
                Pivot: <strong>{session.fib_pivot}</strong> · Entry level:{' '}
                <strong>{session.fib_level}</strong>
              </>
            ),
          },
        ]
      : []),
    {
      icon: <Clock className="text-warning" />,
      content: (
        <>
          Timeframe: <strong>{session.timeframe}</strong>
        </>
      ),
    },
    {
      icon: <DollarSign className="text-success" />,
      content: (
        <>
          Initial: <strong>{`${session.initial_amount} ${session.initial_asset}`}</strong>
        </>
      ),
    },
    {
      icon: <Percent className="text-primary" />,
      content: (
        <>
          Fee: <strong>{session.fee_pct ?? 0}%</strong>
        </>
      ),
    },
    ...(session.stop_loss_pct || session.take_profit_pct
      ? [
          {
            icon: <ShieldCheck className="text-success" />,
            content: (
              <>
                Stop-loss: <strong>{session.stop_loss_pct ? `${session.stop_loss_pct}%` : 'off'}</strong> ·
                Take-profit:{' '}
                <strong>{session.take_profit_pct ? `${session.take_profit_pct}%` : 'off'}</strong>
              </>
            ),
          },
        ]
      : []),
    {
      icon: <Calendar className="text-blue-500" />,
      content: (
        <>
          Started: <strong>{formatClientDateTime(session.created_at)}</strong>
        </>
      ),
    },
  ];

  return (
    <>
      <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-sm text-muted-foreground [&_strong]:font-medium [&_strong]:text-foreground">
        {items.map((item, index) => (
          <span key={index} className="flex items-center gap-1.5 [&_svg]:size-3.5">
            {item.icon}
            {item.content}
          </span>
        ))}
      </div>

      {!!session.balances?.length && (
        <div className="mt-3 inline-flex flex-wrap gap-2 rounded-lg border bg-muted p-2">
          <span className="self-center label-style">Wallet:</span>
          {session.balances.map((balance) => (
            <span
              key={balance.asset}
              className="rounded bg-card px-2 py-1 text-xs font-medium tabular-nums shadow-sm"
            >
              {formatNumber(balance.free + balance.lock, 6)}{' '}
              <span className="text-muted-foreground">{balance.asset}</span>
            </span>
          ))}
        </div>
      )}
    </>
  );
}
