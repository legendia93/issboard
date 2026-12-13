import { Check, Loader2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { getJSON, usePoll } from '@/lib/api'
import { cn } from '@/lib/format'
import { tr } from '@/lib/i18n'

/* Bagian bersama halaman "lewat tombol": kartu langkah bernomor dan log job
   yang berjalan di helper (systemd-run, log dari journal). */

export interface Job {
  state: 'none' | 'running' | 'ok' | 'failed'
  log: string
}

/* Kartu satu langkah: nomor (✓ bila sudah), judul, satu kalimat, lalu isi. */
export function StepCard({ n, title, hint, done, children }: { n: number; title: string; hint: React.ReactNode; done?: boolean; children?: React.ReactNode }) {
  return (
    <Card className="grid gap-4 p-4 md:p-5">
      <div className="flex items-start gap-3">
        <span
          className={cn(
            'flex size-7 shrink-0 items-center justify-center rounded-full border text-xs font-semibold tabular-nums',
            done && 'border-transparent bg-primary text-primary-foreground',
          )}
          aria-label={done ? tr(`langkah ${n}, sudah`, `step ${n}, done`) : tr(`langkah ${n}`, `step ${n}`)}
        >
          {done ? <Check className="size-3.5" aria-hidden /> : n}
        </span>
        <div className="grid min-w-0 gap-0.5">
          <h2 className="text-base font-semibold tracking-tight">{title}</h2>
          <p className="text-sm text-muted-foreground">{hint}</p>
        </div>
      </div>
      {children ? <div className="grid min-w-0 gap-3">{children}</div> : null}
    </Card>
  )
}

/* Keadaan satu job; polling cepat hanya selama berjalan. onDone dipanggil
   sekali saat job yang tadinya berjalan selesai (sukses atau gagal). */
export function useJob(name: string, onDone?: () => void) {
  const [job, setJob] = useState<Job | null>(null)
  const prev = useRef<Job['state'] | ''>('')
  const load = async () => {
    try {
      const j = await getJSON<Job>('api/v1/jobs?name=' + name)
      if (prev.current === 'running' && j.state !== 'running') onDone?.()
      prev.current = j.state
      setJob(j)
    } catch {
      /* helper mati: tombol tetap ada; alasannya di banner atas */
    }
  }
  usePoll(load, job?.state === 'running' ? 2000 : 30000)
  return { job, reload: load }
}

export function JobLog({ job, title }: { job: Job; title: string }) {
  const ref = useRef<HTMLPreElement>(null)
  useEffect(() => {
    const el = ref.current
    if (el) el.scrollTop = el.scrollHeight
  }, [job.log])
  const label = { running: tr('sedang berjalan', 'running'), ok: tr('selesai', 'finished'), failed: tr('gagal', 'failed'), none: '' }[job.state]
  return (
    <div className="grid gap-2">
      <p className="flex items-center gap-2 text-sm font-medium">
        {job.state === 'running' ? <Loader2 className="size-4 animate-spin" aria-hidden /> : null}
        {title} {label}
        {job.state === 'failed' ? <Badge variant="crit">{tr('baca baris terakhir', 'read the last lines')}</Badge> : null}
      </p>
      {job.log ? (
        <pre ref={ref} className="max-h-72 overflow-auto rounded-md border bg-muted/60 px-3 py-2.5 font-mono text-xs leading-relaxed text-foreground">
          {job.log}
        </pre>
      ) : null}
    </div>
  )
}
