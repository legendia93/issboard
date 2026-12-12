import { BookOpen, Check, Circle, Copy } from 'lucide-react'
import { useState } from 'react'
import { Card } from '@/components/ui/card'
import { cn } from '@/lib/format'
import { InlineFold } from './ui'

/* Panduan di dalam bagian kelola — "harus diisi di mana, dengan apa".
   Satu kartu dengan langkah bernomor; tiap langkah bisa menunjukkan apakah
   host ini sudah memenuhinya (done), supaya panduan tidak cuma teori. */
export function Guide({ title, intro, children }: { title: string; intro?: React.ReactNode; children: React.ReactNode }) {
  return (
    <Card className="grid gap-4 p-4 md:p-5">
      <div className="flex items-start gap-3">
        <span className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted">
          <BookOpen className="size-4" aria-hidden />
        </span>
        <div className="grid min-w-0 gap-1">
          <h2 className="text-base font-semibold tracking-tight">{title}</h2>
          {intro ? <p className="text-sm text-muted-foreground">{intro}</p> : null}
        </div>
      </div>
      <ol className="grid gap-4">{children}</ol>
    </Card>
  )
}

/* done: true = sudah di host ini, false = belum, undefined = tidak bisa dinilai. */
export function Step({ n, title, done, children }: { n: number; title: React.ReactNode; done?: boolean; children?: React.ReactNode }) {
  return (
    <li className="grid grid-cols-[1.75rem_minmax(0,1fr)] gap-x-3">
      <span
        className={cn(
          'flex size-7 items-center justify-center rounded-full border text-xs font-semibold tabular-nums',
          done === true && 'border-transparent bg-primary text-primary-foreground',
        )}
        aria-label={done === true ? `langkah ${n}, sudah` : done === false ? `langkah ${n}, belum` : `langkah ${n}`}
      >
        {done === true ? <Check className="size-3.5" aria-hidden /> : n}
      </span>
      <div className="grid min-w-0 gap-2 pt-0.5">
        <p className="text-sm font-medium">{title}</p>
        {children ? <div className="grid min-w-0 gap-2 text-sm text-muted-foreground">{children}</div> : null}
      </div>
    </li>
  )
}

/* Blok perintah/berkas yang bisa disalin. Tanpa penyorot sintaks: CSP dan
   janji nol aset luar; monospace + pilih-semua sudah cukup untuk disalin. */
export function Code({ children, label }: { children: string; label?: string }) {
  const [ok, setOk] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(children)
      setOk(true)
      setTimeout(() => setOk(false), 1500)
    } catch {
      /* clipboard butuh konteks aman (https/localhost); teksnya tetap bisa dipilih manual */
    }
  }
  return (
    <div className="relative min-w-0 rounded-md border bg-muted/60">
      {label ? <p className="border-b px-3 py-1.5 font-mono text-xs text-muted-foreground">{label}</p> : null}
      <pre className="overflow-x-auto px-3 py-2.5 pr-10 font-mono text-xs leading-relaxed text-foreground">{children}</pre>
      <button
        type="button"
        onClick={copy}
        title={ok ? 'Tersalin' : 'Salin'}
        aria-label={ok ? 'Tersalin' : 'Salin'}
        className={cn('absolute right-1.5 flex size-7 items-center justify-center rounded-md text-muted-foreground hover:bg-accent hover:text-foreground', label ? 'top-9' : 'top-1.5')}
      >
        {ok ? <Check className="size-3.5" aria-hidden /> : <Copy className="size-3.5" aria-hidden />}
      </button>
    </div>
  )
}

/* Baris keadaan "di host ini": ✓ / ○ + teks. */
export function Have({ ok, children }: { ok: boolean; children: React.ReactNode }) {
  return (
    <p className={cn('flex items-start gap-2 text-sm', ok ? 'text-foreground' : 'text-muted-foreground')}>
      {ok ? <Check className="mt-0.5 size-4 shrink-0 text-primary" aria-hidden /> : <Circle className="mt-0.5 size-4 shrink-0" aria-hidden />}
      <span className="min-w-0">{children}</span>
    </p>
  )
}

export { InlineFold as More }
