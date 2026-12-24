import { Play, Square, Trash2 } from 'lucide-react';
import { useNavigate } from 'react-router-dom';
import type { SignalSession } from '@/api/types';
import { KeyValueList } from '@/components/common/KeyValueList';
import { SessionStatusBadge } from '@/components/common/StatusBadge';
import { Button } from '@/components/ui/button';
import { formatSignedPct, pnlTextClass } from '@/lib/format';
import { formatClientDateTime } from '@/lib/time';
import { canStop, sessionStrategyLabel, shortSessionId } from '../sessionLabels';

interface SessionCardProps {
  session: SignalSession;
  pending: boolean;
  onStop: () => void;
  onResume: () => void;
  onDelete: () => void;
}

export function SessionCard({ session, pending, onStop, onResume, onDelete }: SessionCardProps) {
  const navigate = useNavigate();
  const running = session.status === 'running';
  const stoppable = canStop(session);

  return (
    <div
      role="link"
      tabIndex={0}
      onClick={() => navigate(`/realtime-signals/${session.id}`)}
      onKeyDown={(event) => event.key === 'Enter' && navigate(`/realtime-signals/${session.id}`)}
      className="cursor-pointer rounded-xl border bg-card p-4 shadow-card transition-shadow outline-none hover:shadow-md focus-visible:ring-[3px] focus-visible:ring-ring/50 sm:p-5"
    >
      <div className="mb-4 flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="text-lg font-bold">{session.pair}</div>
          <div className="font-mono text-xs text-muted-foreground" title={session.id}>
            {shortSessionId(session)}
          </div>
        </div>
        <SessionStatusBadge status={session.status} />
      </div>

      <KeyValueList
        className="mb-4 divide-y-0"
        items={[
          { label: 'Strategy', value: `${sessionStrategyLabel(session)} · ${session.timeframe}` },
          { label: 'Initial Capital', value: `${session.initial_amount} ${session.initial_asset}` },
          {
            label: 'PnL',
            value: formatSignedPct(session.stats?.pnl_pct),
            valueClassName: pnlTextClass(session.stats?.pnl_pct),
          },
          { label: 'Started', value: formatClientDateTime(session.created_at) },
          ...(running
            ? []
            : [{ label: 'Stopped', value: formatClientDateTime(session.stopped_at ?? session.updated_at) }]),
        ]}
      />

      {session.error && (
        <p className="mb-4 line-clamp-2 text-xs break-words text-destructive" title={session.error}>
          {session.error}
        </p>
      )}

      {/* Buttons must not trigger the card navigation. */}
      <div className="flex items-center gap-2 border-t pt-4" onClick={(event) => event.stopPropagation()}>
        {stoppable ? (
          <Button
            variant="outline"
            className="flex-1 text-warning hover:text-warning"
            disabled={pending}
            onClick={onStop}
          >
            <Square /> Stop
          </Button>
        ) : (
          <Button
            variant="outline"
            className="flex-1 text-success hover:text-success"
            disabled={pending}
            onClick={onResume}
          >
            <Play /> Resume
          </Button>
        )}
        <Button
          variant="outline"
          size={stoppable ? 'icon' : 'default'}
          className={
            stoppable
              ? 'text-destructive hover:text-destructive'
              : 'flex-1 text-destructive hover:text-destructive'
          }
          aria-label="Delete session"
          disabled={pending}
          onClick={onDelete}
        >
          <Trash2 /> {!stoppable && 'Delete'}
        </Button>
      </div>
    </div>
  );
}
