import type * as React from 'react'
import { cn } from '@/lib/format'

const control =
  'w-full min-w-0 rounded-md border border-input bg-card px-3 text-base text-foreground shadow-xs outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/30 aria-invalid:border-crit disabled:cursor-not-allowed disabled:opacity-50 md:text-sm'

export function Input({ className, ...props }: React.ComponentProps<'input'>) {
  return <input className={cn(control, 'h-11 md:h-9', className)} {...props} />
}

export function Textarea({ className, ...props }: React.ComponentProps<'textarea'>) {
  return <textarea className={cn(control, 'min-h-24 py-2 font-mono', className)} {...props} />
}

// <select> asli: di HP membuka pemilih sistem, dan tidak butuh JavaScript.
export function Select({ className, ...props }: React.ComponentProps<'select'>) {
  return <select className={cn(control, 'h-11 pr-8 md:h-9', className)} {...props} />
}

export function Label({ className, ...props }: React.ComponentProps<'label'>) {
  return <label className={cn('text-sm font-medium leading-none', className)} {...props} />
}

/* Satu kolom form: label di atas, kontrol, lalu bantuan di bawah. */
export function Field({
  label,
  htmlFor,
  help,
  children,
  className,
}: {
  label: React.ReactNode
  htmlFor: string
  help?: React.ReactNode
  children: React.ReactNode
  className?: string
}) {
  return (
    <div className={cn('grid gap-2', className)}>
      <Label htmlFor={htmlFor}>{label}</Label>
      {children}
      {help ? <p className="text-sm text-muted-foreground">{help}</p> : null}
    </div>
  )
}

export function Check({
  label,
  className,
  ...props
}: Omit<React.ComponentProps<'input'>, 'type'> & { label: React.ReactNode }) {
  return (
    <label className={cn('flex min-h-11 cursor-pointer items-center gap-3 text-sm md:min-h-8', props.disabled && 'cursor-not-allowed opacity-60', className)}>
      <input type="checkbox" className="size-4 shrink-0 accent-[var(--primary)]" {...props} />
      <span>{label}</span>
    </label>
  )
}
