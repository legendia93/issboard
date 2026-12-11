import type * as React from 'react'
import { cn } from '@/lib/format'

export function Alert({
  tone = 'muted',
  className,
  ...props
}: React.ComponentProps<'div'> & { tone?: 'muted' | 'warn' | 'crit' }) {
  return (
    <div
      role={tone === 'muted' ? undefined : 'alert'}
      className={cn(
        'rounded-lg border px-4 py-3 text-sm',
        tone === 'muted' && 'bg-muted/50 text-muted-foreground',
        tone === 'warn' && 'border-warn/40 bg-warn-soft text-foreground',
        tone === 'crit' && 'border-crit/40 bg-crit-soft text-foreground',
        className,
      )}
      {...props}
    />
  )
}
