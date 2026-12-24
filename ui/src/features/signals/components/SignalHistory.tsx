import type { ReactNode } from 'react';
import type { Order, SessionEvent } from '@/api/types';
import { formatNumber, formatPercent, formatPrice, pnlTextClass } from '@/lib/format';
import { splitPair } from '@/lib/pairs';
import { formatClientDateTime, toEpochMs } from '@/lib/time';
import { cn } from '@/lib/utils';

type HistoryItem =
  | { kind: 'event'; time: SessionEvent['created_at']; event: SessionEvent }
  | { kind: 'order'; time: Order['created_at']; order: Order };

const EVENT_TONES: Record<string, keyof typeof TONE_CLASS> = { STOP: 'warning', ERROR: 'destructive' };

const REASON_LABELS: Record<string, string> = { stop_loss: 'Stop-loss', take_profit: 'Take-profit' };

const EVENT_DESCRIPTIONS: Record<string, string> = {
  STOP: 'Paused realtime tracking',
  RESUME: 'Resumed realtime tracking',
  START: 'Started realtime tracking',
  ERROR: 'The bot stopped with an error',
};

/** Session lifecycle events and orders merged into one timeline, newest first. */
export function SignalHistory({ events, orders }: { events: SessionEvent[]; orders: Order[] }) {
  const items: HistoryItem[] = [
    ...events.map((event): HistoryItem => ({ kind: 'event', time: event.created_at, event })),
    // The canceled leg of an OCO says nothing the filled one does not.
    ...orders
      .filter((order) => order.status !== 'CANCELED')
      .map((order): HistoryItem => ({
        kind: 'order',
        time: order.signal_at || order.created_at || order.updated_at,
        order,
      })),
  ].sort((a, b) => toEpochMs(b.time) - toEpochMs(a.time));

  if (items.length === 0) {
    return <p className="py-4 text-center text-sm text-muted-foreground">No signals yet...</p>;
  }

  return (
    <ul className="space-y-3">
      {items.map((item, index) =>
        item.kind === 'event' ? (
          <HistoryEntry
            key={`event-${item.event.id ?? index}`}
            tone={EVENT_TONES[item.event.type] ?? 'success'}
            title={item.event.type}
            aside="Session"
            detail={item.event.message || (EVENT_DESCRIPTIONS[item.event.type] ?? item.event.type)}
            time={item.event.created_at}
          />
        ) : (
          <HistoryEntry
            key={`order-${item.order.id ?? index}`}
            tone={
              item.order.status !== 'FILLED' ? 'muted' : item.order.side === 'BUY' ? 'success' : 'destructive'
            }
            title={item.order.status === 'FILLED' ? item.order.side : `${item.order.side} pending`}
            aside={<OrderPrice order={item.order} />}
            detail={<OrderDetail order={item.order} />}
            time={item.time}
          />
        ),
      )}
    </ul>
  );
}

function OrderPrice({ order }: { order: Order }) {
  const { quote } = splitPair(order.pair ?? '');
  return (
    <>
      {formatPrice(order.price)} <span className="text-xs font-medium">{quote}</span>
    </>
  );
}

function OrderDetail({ order }: { order: Order }) {
  const { asset } = splitPair(order.pair ?? '');
  return (
    <>
      Qty: {formatNumber(order.quantity, 6)} {asset}
      {!!order.reason && <span className="ml-2">{REASON_LABELS[order.reason] ?? order.reason}</span>}
      {!!order.profit && (
        <span className={cn('ml-2 font-medium', pnlTextClass(order.profit))}>
          {formatPercent(order.profit)}
        </span>
      )}
    </>
  );
}

const TONE_CLASS = {
  success: { box: 'border-success/30 bg-success-soft', title: 'text-success' },
  warning: { box: 'border-warning/30 bg-warning-soft', title: 'text-warning' },
  muted: { box: 'border-border bg-muted', title: 'text-muted-foreground' },
  destructive: { box: 'border-destructive/30 bg-destructive-soft', title: 'text-destructive' },
};

function HistoryEntry({
  tone,
  title,
  aside,
  detail,
  time,
}: {
  tone: keyof typeof TONE_CLASS;
  title: string;
  aside: ReactNode;
  detail: ReactNode;
  time: Order['created_at'];
}) {
  return (
    <li className={cn('rounded-md border p-3 text-sm', TONE_CLASS[tone].box)}>
      <div className="mb-1 flex justify-between font-bold">
        <span className={TONE_CLASS[tone].title}>{title}</span>
        <span className="text-muted-foreground tabular-nums">{aside}</span>
      </div>
      <div className="flex flex-wrap justify-between gap-x-3 gap-y-1 text-xs text-muted-foreground tabular-nums">
        <span className="min-w-0 break-words">{detail}</span>
        <span className="shrink-0">{formatClientDateTime(time)}</span>
      </div>
    </li>
  );
}
