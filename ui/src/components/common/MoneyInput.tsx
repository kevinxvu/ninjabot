import type { ComponentProps } from 'react';
import { Input } from '@/components/ui/input';
import { isDollarAsset } from '@/lib/pairs';
import { cn } from '@/lib/utils';

interface MoneyInputProps extends ComponentProps<typeof Input> {
  /** Asset the amount is in; only dollar-pegged ones get the "$" adornment. */
  currency?: string;
}

/** Number input for an amount of money. */
export function MoneyInput({ className, currency = 'USDT', ...props }: MoneyInputProps) {
  if (!isDollarAsset(currency)) return <Input type="number" className={className} {...props} />;

  return (
    <div className="relative">
      <span className="pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-sm font-medium text-muted-foreground">
        $
      </span>
      <Input type="number" className={cn('pl-7', className)} {...props} />
    </div>
  );
}
