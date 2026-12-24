import { OrderSideBadge } from '@/components/common/StatusBadge';
import { Badge } from '@/components/ui/badge';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { formatNumber, formatPercent, formatPrice } from '@/lib/format';
import { quoteDecimals } from '@/lib/pairs';
import { formatClientDateTime } from '@/lib/time';
import type { TradeRecord } from '../stats';

/** Most recent filled orders, newest first. */
export function TradesTable({
  trades,
  quote,
  limit = 50,
}: {
  trades: TradeRecord[];
  quote: string;
  limit?: number;
}) {
  const decimals = quoteDecimals(quote);
  const recent = trades.slice(-limit).reverse();

  return (
    <Table>
      <TableHeader className="bg-muted/60">
        <TableRow>
          {[
            'Time',
            'Side',
            'Type',
            `Price (${quote})`,
            'Quantity',
            `Value (${quote})`,
            `Fee (${quote})`,
            'Profit',
          ].map((column) => (
            <TableHead key={column} className="label-style">
              {column}
            </TableHead>
          ))}
        </TableRow>
      </TableHeader>
      <TableBody className="tabular-nums">
        {recent.map((trade, index) => (
          <TableRow key={`${trade.id}-${index}`}>
            <TableCell className="font-medium text-muted-foreground">
              {formatClientDateTime(trade.time)}
            </TableCell>
            <TableCell>
              <OrderSideBadge side={trade.side} />
            </TableCell>
            <TableCell className="font-medium">{trade.type}</TableCell>
            <TableCell>{formatPrice(trade.price)}</TableCell>
            <TableCell>{formatNumber(trade.quantity, 6)}</TableCell>
            <TableCell className="font-medium">
              {formatNumber(trade.price * trade.quantity, decimals)}
            </TableCell>
            <TableCell>{formatNumber(trade.fee ?? 0, decimals)}</TableCell>
            <TableCell>
              {trade.profit ? (
                <Badge variant={trade.profit >= 0 ? 'success' : 'danger'} className="font-bold">
                  {formatPercent(trade.profit)}
                </Badge>
              ) : (
                <span className="text-muted-foreground">-</span>
              )}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
