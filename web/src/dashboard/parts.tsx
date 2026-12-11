import { createContext, useContext } from 'react'
import { cn, pastelFor } from '@/lib/format'
import type { History, Level } from '@/lib/types'
import { type Range, SPARK_H, type SparkSpec, sparkData } from './spark'

export const SparkCtx = createContext<{ hist: History | null; range: Range }>({ hist: null, range: 'fine' })

/* Satu kotak sparkline. Tingginya tetap, jadi mengisinya tidak menggeser
   kartu mana pun. Kosong = kotak bergaris putus, bukan garis nol yang mengarang. */
export function Spark({ spec, className }: { spec: SparkSpec; className?: string }) {
  const { hist, range } = useContext(SparkCtx)
  const { path, title } = sparkData(hist, range, spec)
  return (
    <div
      className={cn('mt-3 h-[34px] w-full', !path && 'rounded-md border border-dashed', className)}
      style={pastelFor(spec.name || spec.k)}
      title={title}
    >
      {path ? (
        <svg viewBox={`0 0 100 ${SPARK_H}`} preserveAspectRatio="none" className="h-full w-full" role="img" aria-label={title}>
          <path
            d={path}
            fill="none"
            stroke="var(--line)"
            strokeWidth={1.5}
            strokeLinecap="round"
            strokeLinejoin="round"
            vectorEffect="non-scaling-stroke"
          />
        </svg>
      ) : (
        <span className="sr-only">{title}</span>
      )}
    </div>
  )
}

/* Bar pemakaian. Sehat = pastel identitas; bermasalah = warna status pekat. */
export function Meter({ value, level = 'ok', identity }: { value: number; level?: Level; identity: string }) {
  const w = Math.max(0, Math.min(100, value))
  return (
    <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-muted" style={pastelFor(identity)}>
      <div
        className={cn('h-full rounded-full', level === 'warn' && 'bg-warn', level === 'crit' && 'bg-crit')}
        style={{ width: `${w}%`, background: level === 'ok' ? 'var(--fill)' : undefined }}
      />
    </div>
  )
}

/* Angka besar: sans semibold berangka tabular, satuan kecil. BUKAN font
   dot-matrix: di font itu 52 terbaca 92 dan 35 terbaca 39 (README §Tampilan). */
export function BigStat({ value, unit, className, unitClass }: { value: React.ReactNode; unit?: string; className?: string; unitClass?: string }) {
  return (
    <div className={cn('flex items-baseline gap-1 sm:gap-1.5', className)}>
      <span className="text-xl font-semibold leading-none tracking-tight tabular-nums sm:text-[28px]">{value}</span>
      {unit ? <span className={cn('text-xs text-muted-foreground sm:text-sm', unitClass)}>{unit}</span> : null}
    </div>
  )
}

export function SectionTitle({ children, note }: { children: React.ReactNode; note?: React.ReactNode }) {
  return (
    <div className="mb-3">
      <h2 className="text-lg font-semibold tracking-tight">{children}</h2>
      {note ? <p className="mt-1 text-sm text-muted-foreground">{note}</p> : null}
    </div>
  )
}

export function Empty({ children }: { children: React.ReactNode }) {
  return <p className="rounded-xl border border-dashed px-5 py-6 text-sm text-muted-foreground">{children}</p>
}

/* Ubin grid dashboard: kartu dengan judul kecil di kiri atas dan catatan/aksi
   di kanan. Tinggi mengikuti baris grid (h-full), jadi ubin sebaris rata. */
export function Tile({
  title,
  aside,
  className,
  bodyClassName,
  children,
  label,
}: {
  title: React.ReactNode
  aside?: React.ReactNode
  className?: string
  bodyClassName?: string
  children: React.ReactNode
  label?: string
}) {
  return (
    <section aria-label={label} className={cn('flex h-full min-w-0 flex-col rounded-xl border bg-card shadow-xs', className)}>
      <header className="flex min-h-10 items-center justify-between gap-2 border-b px-4 py-1.5 sm:min-h-11 sm:py-2">
        <h2 className="text-sm font-semibold">{title}</h2>
        {aside ? <div className="flex min-w-0 items-center gap-2 text-xs text-muted-foreground">{aside}</div> : null}
      </header>
      <div className={cn('min-h-0 flex-1', bodyClassName)}>{children}</div>
    </section>
  )
}
