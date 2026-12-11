import { cva, type VariantProps } from 'class-variance-authority'
import type * as React from 'react'
import { cn } from '@/lib/format'

// Sehat = netral (tidak menarik mata). Hanya yang bermasalah yang pekat.
const badgeVariants = cva(
  'inline-flex max-w-full items-center gap-1 truncate rounded-md border px-2 py-0.5 text-xs font-medium',
  {
    variants: {
      variant: {
        outline: 'border-border bg-transparent text-muted-foreground',
        secondary: 'border-transparent bg-secondary text-secondary-foreground',
        warn: 'border-transparent bg-warn-soft text-warn',
        crit: 'border-transparent bg-crit text-white',
      },
    },
    defaultVariants: { variant: 'outline' },
  },
)

export function Badge({
  className,
  variant,
  ...props
}: React.ComponentProps<'span'> & VariantProps<typeof badgeVariants>) {
  return <span className={cn(badgeVariants({ variant }), className)} {...props} />
}
