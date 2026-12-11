import { Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useAdmin } from './ctx'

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
      {w ? <span className="sr-only"> (tidak tersedia: {w})</span> : null}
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
      {w ? <p className="text-sm text-muted-foreground">Belum bisa dijalankan: {w}.</p> : null}
    </div>
  )
}

export function SectionHead({ title, children }: { title: string; children?: React.ReactNode }) {
  return (
    <header className="mb-5">
      <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
      {children ? <p className="mt-1 max-w-[70ch] text-sm text-muted-foreground">{children}</p> : null}
    </header>
  )
}

export function KV({ rows }: { rows: [string, React.ReactNode][] }) {
  return (
    <dl className="grid grid-cols-[minmax(0,8.5rem)_1fr] gap-x-4 gap-y-2 text-sm">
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
