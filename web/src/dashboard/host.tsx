import { ChevronDown } from 'lucide-react'
import { useState } from 'react'
import { Card } from '@/components/ui/card'
import { StatusDot } from '@/components/StatusDot'
import { bytes, cn, pct } from '@/lib/format'
import type { Finding, Host, Level, Status, System } from '@/lib/types'
import { BigStat, Meter, Spark } from './parts'
import type { SparkSpec } from './spark'

/* ---------- vonis ----------
   Kartu ini SELALU gelap di kedua tema. Angka dibuat besar, kata-katanya
   kecil, supaya angkanya yang tertangkap lebih dulu. Font dot-matrix (aksen
   Nothing OS) hanya untuk KATA "Sehat" — angka di font itu salah terbaca. */
export function Verdict({ d }: { d: Status | null }) {
  const v = d?.verdict || { level: 'ok' as Level, warn: 0, crit: 0 }
  return (
    <section aria-label="Status host" className="rounded-xl bg-hero p-5 text-hero-foreground shadow-xs">
      <p className="text-sm font-medium text-hero-muted">Status host</p>
      {!d ? (
        <p className="mt-3 text-sm text-hero-muted">Memuat…</p>
      ) : v.level === 'ok' ? (
        <div className="mt-2">
          <p className="font-dot text-5xl leading-none text-hero-ok">Sehat</p>
          <p className="mt-2 text-sm text-hero-muted">Tidak ada yang perlu diurus.</p>
        </div>
      ) : (
        <div className="mt-3 grid gap-3">
          {v.crit ? <VRow n={v.crit} text="perlu ditangani sekarang" cls="text-hero-crit" /> : null}
          {v.warn ? <VRow n={v.warn} text="perlu diperiksa" cls="text-hero-warn" /> : null}
        </div>
      )}
    </section>
  )
}

function VRow({ n, text, cls }: { n: number; text: string; cls: string }) {
  return (
    <div className="flex items-baseline gap-3">
      <span className={cn('text-5xl font-semibold leading-none tabular-nums', cls)}>{n}</span>
      <span className="text-sm text-hero-foreground">{text}</span>
    </div>
  )
}

/* ---------- yang perlu diurus ----------
   Jawaban atas angka di kartu vonis. Bisa dilipat (diingat per browser);
   jumlahnya tetap tertulis di ringkasan, jadi melipat tidak menyembunyikan kabarnya. */
const FINDINGS_MAX = 8

export function Findings({ list }: { list: Finding[] }) {
  const [open, setOpen] = useState(() => localStorage.getItem('issboard-findings') !== 'tutup')
  if (!list.length) return null
  const sorted = [...list].sort((a, b) => rank(b.level) - rank(a.level))
  return (
    <Card className="overflow-hidden">
      <details
        open={open}
        onToggle={(e) => {
          const o = (e.currentTarget as HTMLDetailsElement).open
          setOpen(o)
          localStorage.setItem('issboard-findings', o ? 'buka' : 'tutup')
        }}
      >
        <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between gap-2 px-5 py-3 text-sm font-semibold [&::-webkit-details-marker]:hidden">
          <span>
            Yang perlu diurus <span className="font-normal text-muted-foreground">({list.length})</span>
          </span>
          <ChevronDown className={cn('size-4 text-muted-foreground transition-transform', open && 'rotate-180')} aria-hidden />
        </summary>
        <ul className="divide-y border-t">
          {sorted.slice(0, FINDINGS_MAX).map((f) => (
            <li key={f.key + (f.subject || '')} className="flex gap-3 px-5 py-3">
              <StatusDot level={f.level} className="mt-1.5" />
              <div className="min-w-0">
                <p className="text-sm font-medium">{f.title}</p>
                <p className="break-words text-sm text-muted-foreground">{f.detail}</p>
              </div>
            </li>
          ))}
          {list.length > FINDINGS_MAX ? (
            <li className="px-5 py-3 text-sm text-muted-foreground">
              + {list.length - FINDINGS_MAX} temuan lagi — ada di kartunya masing-masing.
            </li>
          ) : null}
        </ul>
      </details>
    </Card>
  )
}

const rank = (l: Level) => (l === 'crit' ? 2 : l === 'warn' ? 1 : 0)

/* ---------- host ----------
   Satu kartu, bukan lima: metrik host saling menjelaskan (CPU tinggi bersama
   swap terisi bercerita lain daripada CPU tinggi sendirian). Lima metrik;
   uptime pindah ke informasi sistem. */
const HELP: Record<string, string> = {
  CPU: 'Persen waktu CPU yang benar-benar bekerja, dihitung dari selisih dua pembacaan /proc/stat — bukan rata-rata sejak boot. Waktu menunggu disk (iowait) dihitung menganggur.',
  Memori:
    'RAM terpakai = MemTotal − MemAvailable dari /proc/meminfo. MemAvailable sudah memperhitungkan cache yang bisa dilepas, jadi lebih jujur daripada "free". ARC ZFS tidak dihitung sebagai memori bebas walau bisa dilepas.',
  'ARC ZFS':
    'Cache baca ZFS di RAM. "Dari batas" = dibanding c_max; "hit" = persen pembacaan yang terlayani dari RAM (di atas 90% sehat). ARC hampir penuh itu NORMAL — ZFS memakai RAM yang menganggur dan melepasnya saat aplikasi butuh. Karena itu bar ini tidak pernah berwarna peringatan.',
  Swap: 'Bagian RAM yang dipindahkan ke disk karena RAM penuh. Swap terpakai banyak sementara RAM terlihat lega = mesin pernah kehabisan memori, dan disk jauh lebih lambat daripada RAM.',
  'Load 1m':
    'Load average BUKAN persen: rata-rata proses yang jalan atau menunggu giliran selama 1, 5, dan 15 menit. Bandingkan dengan jumlah core — 4,0 di mesin 8 core = setengah beban. 1m jauh di atas 15m berarti beban baru naik.',
}

interface MetricProps {
  label: string
  value: React.ReactNode
  unit?: string
  sub?: React.ReactNode
  meter?: { value: number; level: Level; identity: string }
  spark?: SparkSpec
  open: string
  setOpen: (s: string) => void
}

function Metric({ label, value, unit, sub, meter, spark, open, setOpen }: MetricProps) {
  const id = 'help-' + label.replace(/\W+/g, '-')
  // Label bisa diketuk untuk penjelasan. Sengaja bukan tooltip hover: tidak
  // ada di layar sentuh, dan halaman ini paling sering dibuka dari HP.
  return (
    <div className="min-w-0">
      <button
        type="button"
        aria-expanded={open === label}
        aria-controls={id}
        onClick={() => setOpen(open === label ? '' : label)}
        className="-mx-1 rounded px-1 text-sm font-medium text-muted-foreground underline decoration-dotted underline-offset-4 hover:text-foreground"
      >
        {label}
      </button>
      <BigStat value={value} unit={unit} className="mt-1.5" />
      {meter ? <Meter {...meter} /> : null}
      {sub ? <p className="mt-1.5 text-sm text-muted-foreground">{sub}</p> : null}
      {spark ? <Spark spec={spark} /> : null}
    </div>
  )
}

export function HostCard({ h, sys }: { h?: Host; sys?: System }) {
  const [open, setOpen] = useState('')
  if (!h) return null
  const memUsed = h.mem_total_bytes - h.mem_available_bytes
  const memPct = pct(memUsed, h.mem_total_bytes)
  const arcPct = pct(h.arc_size_bytes, h.arc_max_bytes)
  const swapUsed = h.swap_total_bytes - h.swap_free_bytes
  const swapPct = pct(swapUsed, h.swap_total_bytes)
  const cores = sys?.cpu_cores
  const m = { open, setOpen }

  return (
    <Card>
      <div className="grid grid-cols-2 gap-x-5 gap-y-6 p-5 sm:grid-cols-3 lg:grid-cols-5">
        {h.cpu_percent < 0 ? (
          <Metric {...m} label="CPU" value="—" sub="Butuh dua pembacaan untuk dihitung" spark={{ k: 'cpu' }} />
        ) : (
          <Metric
            {...m}
            label="CPU"
            value={Math.round(h.cpu_percent)}
            unit="%"
            sub={cores ? `${cores} core` : undefined}
            meter={{ value: h.cpu_percent, level: h.cpu_percent >= 90 ? 'crit' : 'ok', identity: 'cpu' }}
            spark={{ k: 'cpu' }}
          />
        )}
        <Metric
          {...m}
          label="Memori"
          value={memPct}
          unit="%"
          sub={`${bytes(memUsed)} dari ${bytes(h.mem_total_bytes)}`}
          meter={{ value: memPct, level: memPct >= 90 ? 'crit' : memPct >= 80 ? 'warn' : 'ok', identity: 'mem' }}
          spark={{ k: 'mem' }}
        />
        <Metric
          {...m}
          label="ARC ZFS"
          value={bytes(h.arc_size_bytes)}
          sub={`${arcPct}% dari batas · hit ${h.arc_hit_ratio.toFixed(1)}%`}
          meter={{ value: arcPct, level: 'ok', identity: 'arc' }}
          spark={{ k: 'arc' }}
        />
        {h.swap_total_bytes > 0 ? (
          <Metric
            {...m}
            label="Swap"
            value={bytes(swapUsed)}
            sub={`dari ${bytes(h.swap_total_bytes)}`}
            meter={{ value: swapPct, level: swapPct >= 50 ? 'warn' : 'ok', identity: 'swap' }}
            spark={{ k: 'swap' }}
          />
        ) : (
          <Metric {...m} label="Swap" value="—" sub="Tidak ada swap" />
        )}
        {/* Load BUKAN persen, jadi tanpa bar: bar menyiratkan skala 0–100 yang keliru. */}
        <Metric
          {...m}
          label="Load 1m"
          value={h.load1.toFixed(2)}
          sub={`5m ${h.load5.toFixed(2)} · 15m ${h.load15.toFixed(2)}${cores ? ` · ${cores} core` : ''}`}
          spark={{ k: 'load1' }}
        />
      </div>
      {/* Satu pita penjelasan selebar kartu: kolom metrik terlalu sempit untuk paragraf. */}
      {open ? (
        <div id={'help-' + open.replace(/\W+/g, '-')} className="mx-5 mb-5 rounded-lg bg-muted px-4 py-3">
          <p className="text-sm font-semibold">{open}</p>
          <p className="mt-1 text-sm text-muted-foreground">{HELP[open]}</p>
        </div>
      ) : null}
      <SystemInfo sys={sys} h={h} />
    </Card>
  )
}

function uptime(sec: number) {
  const d = Math.floor(sec / 86400)
  if (d > 0) return `${d} hari`
  const h = Math.floor(sec / 3600)
  if (h > 0) return `${h} jam`
  return `${Math.floor(sec / 60)} menit`
}

/* Identitas mesin, dilipat: jarang berubah, tapi distro dan kernel adalah
   pertanyaan pertama saat sesuatu berperilaku aneh. */
function SystemInfo({ sys, h }: { sys?: System; h: Host }) {
  const rows: [string, string][] = [
    ['Menyala sejak boot', uptime(h.uptime_seconds)],
    ['Hostname', h.hostname],
    ['Distro', sys?.distro || ''],
    ['Kernel', sys?.kernel || ''],
    ['Arsitektur', sys?.arch || ''],
    ['Prosesor', sys?.cpu_model || ''],
    ['Core', sys?.cpu_cores ? String(sys.cpu_cores) : ''],
    // 0 = sensor tidak terbaca (biasa di VM), bukan 0 °C.
    ['Suhu CPU', sys && sys.cpu_temp_c > 0 ? `${sys.cpu_temp_c.toFixed(1)} °C` : '— sensor tidak terbaca'],
    ['Runtime', sys?.go_version || ''],
  ]
  return (
    <details className="group border-t">
      <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between px-5 py-3 text-sm font-medium [&::-webkit-details-marker]:hidden">
        <span>
          Informasi sistem <span className="font-normal text-muted-foreground">· menyala {uptime(h.uptime_seconds)}</span>
        </span>
        <ChevronDown className="size-4 text-muted-foreground transition-transform group-open:rotate-180" aria-hidden />
      </summary>
      <dl className="grid grid-cols-[minmax(0,9rem)_1fr] gap-x-4 gap-y-2 px-5 pb-5 text-sm">
        {rows.map(([k, v]) => (
          <Row key={k} k={k} v={v} />
        ))}
      </dl>
    </details>
  )
}

function Row({ k, v }: { k: string; v: string }) {
  return (
    <>
      <dt className="text-muted-foreground">{k}</dt>
      <dd className="min-w-0 break-words">{v || '—'}</dd>
    </>
  )
}
