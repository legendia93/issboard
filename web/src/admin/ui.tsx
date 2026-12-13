import { ChevronDown, Loader2 } from 'lucide-react'
import { Card } from '@/components/ui/card'
import { StatusDot } from '@/components/StatusDot'
import { cn } from '@/lib/format'
import type { Level } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { useAdmin } from './ctx'
import { ftitle } from '@/lib/findings'
import { tr } from '@/lib/i18n'

/* Tombol aksi. root = lewat issboard-helper, jadi ikut mati kalau helper
   tidak ada. Alasan mati ditulis sebagai title DAN teks pembaca layar. */
export function ActBtn({
  label,
  k,
  onClick,
  danger,
  root,
  variant,
}: {
  label: string
  k: string
  onClick: () => void
  danger?: boolean
  root?: boolean
  variant?: 'outline' | 'default'
}) {
  const { busy, why } = useAdmin()
  const w = why(root)
  const running = busy.has(k)
  return (
    <Button
      size="sm"
      variant={danger ? 'destructive-outline' : variant || 'outline'}
      disabled={!!w || running}
      title={w || undefined}
      onClick={onClick}
    >
      {running ? <Loader2 className="animate-spin" aria-hidden /> : null}
      {label}
      {w ? <span className="sr-only"> ({tr('tidak tersedia', 'unavailable')}: {w})</span> : null}
    </Button>
  )
}

/* Tombol kirim form: TIDAK pernah dimatikan (klik selalu memberi jawaban).
   Alasan aksi belum tersedia ditulis di bawahnya, bukan disembunyikan. */
export function SubmitBtn({ label, k, root = true }: { label: string; k: string; root?: boolean }) {
  const { busy, why } = useAdmin()
  const w = why(root)
  return (
    <div className="grid gap-2">
      <div>
        <Button type="submit" aria-busy={busy.has(k) || undefined}>
          {busy.has(k) ? <Loader2 className="animate-spin" aria-hidden /> : null}
          {label}
        </Button>
      </div>
      {w ? <p className="text-sm text-muted-foreground">{tr('Belum bisa dijalankan', "Can't run yet")}: {w}.</p> : null}
    </div>
  )
}

export function SectionHead({ title, children }: { title: string; children?: React.ReactNode }) {
  return (
    <header className="mb-5">
      {/* Di HP judul bagian sudah ada di bar atas — h1 tetap ada untuk pembaca layar. */}
      <h1 className="sr-only md:not-sr-only md:text-2xl md:font-semibold md:tracking-tight">{title}</h1>
      {children ? <p className="max-w-[70ch] text-sm text-muted-foreground md:mt-1">{children}</p> : null}
    </header>
  )
}

export function KV({ rows }: { rows: [string, React.ReactNode][] }) {
  return (
    <dl className="grid grid-cols-[minmax(0,6.5rem)_1fr] gap-x-3 gap-y-2 text-sm sm:grid-cols-[minmax(0,8.5rem)_1fr] sm:gap-x-4">
      {rows.map(([k, v]) => (
        <div key={k} className="contents">
          <dt className="text-muted-foreground">{k}</dt>
          <dd className="min-w-0 break-words">{v}</dd>
        </div>
      ))}
    </dl>
  )
}

export function Note({ children }: { children: React.ReactNode }) {
  return <p className="text-sm text-muted-foreground">{children}</p>
}

export function BtnRow({ children }: { children: React.ReactNode }) {
  return <div className="flex flex-wrap gap-2">{children}</div>
}

/* Kartu yang bisa dibuka-tutup — satu pola untuk semua daftar di halaman
   kelola (stack container, pool, disk, container Postgres, form jarang dipakai).
   Ringkasannya satu baris; yang bermasalah dibuka sejak awal oleh pemanggil.
   <details> bawaan: tanpa state, bisa dipakai keyboard, dibaca pembaca layar. */
export function Fold({
  level,
  title,
  mono,
  aside,
  sub,
  open,
  children,
}: {
  level?: Level | 'off'
  title: React.ReactNode
  mono?: boolean
  aside?: React.ReactNode
  /** baris kedua di ringkasan (mis. judul temuan) — terlihat walau tertutup */
  sub?: React.ReactNode
  open?: boolean
  children: React.ReactNode
}) {
  return (
    <Card className="overflow-hidden">
      <details className="group/fold" open={open || undefined}>
        <summary className="flex min-h-12 cursor-pointer list-none items-center gap-3 px-4 py-2.5 hover:bg-accent/50 md:px-5 [&::-webkit-details-marker]:hidden">
          {level ? <StatusDot level={level} /> : null}
          <span className="grid min-w-0 flex-1 gap-0.5">
            <span className={cn('truncate font-semibold', mono ? 'font-mono text-sm' : 'text-sm')}>{title}</span>
            {sub}
          </span>
          {aside ? <span className="flex shrink-0 items-center gap-2">{aside}</span> : null}
          <ChevronDown className="size-4 shrink-0 text-muted-foreground transition-transform group-open/fold:rotate-180" aria-hidden />
        </summary>
        <div className="border-t">{children}</div>
      </details>
    </Card>
  )
}

/* Isi Fold dengan padding standar. */
export function FoldBody({ children, className }: { children: React.ReactNode; className?: string }) {
  return <div className={cn('grid grid-cols-[minmax(0,1fr)] gap-4 p-4 md:p-5', className)}>{children}</div>
}

/* Judul temuan di bawah nama (dipakai sebagai `sub` Fold atau baris daftar). */
export function FindingLines({ found }: { found: { key: string; level: Level; title: string; title_en?: string }[] }) {
  return (
    <>
      {found.map((f) => (
        <span key={f.key} className={cn('text-sm font-medium', f.level === 'crit' ? 'text-crit' : 'text-warn')}>
          {ftitle(f)}
        </span>
      ))}
    </>
  )
}

/* Lipatan kecil di dalam kartu ("Properti (9)", "Riwayat 7 malam") — chevron
   yang sama dengan Fold, bukan segitiga bawaan peramban. */
export function InlineFold({ label, children, className }: { label: React.ReactNode; children: React.ReactNode; className?: string }) {
  return (
    <details className={className}>
      <summary className="flex w-fit cursor-pointer list-none items-center gap-1.5 py-1 text-sm font-medium [&::-webkit-details-marker]:hidden">
        {label}
        {/* Bukan group-open: lipatan di dalam lipatan lain ikut berputar bila induknya terbuka. */}
        <ChevronDown className="size-4 text-muted-foreground transition-transform [details[open]>summary>&]:rotate-180" aria-hidden />
      </summary>
      <div className="mt-2">{children}</div>
    </details>
  )
}
