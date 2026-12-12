import { ChevronDown, ChevronRight, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { bytes, cn, pct } from '@/lib/format'
import { RANK, sectionOf } from '@/lib/sections'
import type { Comp, Container, Finding, Host, Level, Status, System } from '@/lib/types'
import { BigStat, Meter, Spark } from './parts'
import type { SparkSpec } from './spark'

/* ---------- status host ----------
   Gelap di kedua tema (aksen Nothing OS). Sehat = kata "Sehat" dot-matrix
   pastel; bermasalah = angka pekat + daftar temuan.
   - ≥1024px: ubin di sudut kanan atas grid; daftar digulung di dalam ubin.
   - <1024px: tombol mengambang di kanan bawah; diketuk → lembar popup.
     Ubin penuh di HP memakan sepertiga layar, padahal temuan jarang berubah. */
/* Dua nada: 'hero' = ubin gelap tetap (layar lebar, tombol mengambang);
   'card' = popup HP, ikut tema terang/gelap yang aktif. */
type Tone = 'hero' | 'card'
const T = {
  hero: {
    muted: 'text-hero-muted',
    warn: 'text-hero-warn',
    crit: 'text-hero-crit',
    ok: 'text-hero-ok',
    dotWarn: 'bg-hero-warn',
    dotCrit: 'bg-hero-crit',
    line: 'divide-white/10 border-white/10',
    hover: 'hover:bg-white/5',
  },
  card: {
    muted: 'text-muted-foreground',
    warn: 'text-warn',
    crit: 'text-crit',
    ok: 'text-foreground',
    dotWarn: 'bg-warn',
    dotCrit: 'bg-crit',
    line: 'divide-border border-border',
    hover: 'hover:bg-accent',
  },
} as const

function useFindings(d: Status | null) {
  const v = d?.verdict || { level: 'ok' as Level, warn: 0, crit: 0 }
  const list = [...(d?.findings || [])].sort((a, b) => RANK[b.level] - RANK[a.level])
  const errs = d?.errors || []
  return { v, list, errs, n: list.length + errs.length }
}

function Verdict({ d, tone = 'hero' }: { d: Status | null; tone?: Tone }) {
  const t = T[tone]
  const { v } = useFindings(d)
  if (!d) return <p className={cn('mt-3 text-sm', t.muted)}>Memuat…</p>
  if (v.level === 'ok')
    return (
      <div className="mt-2">
        <p className={cn('font-dot text-5xl leading-none lg:text-4xl', t.ok)}>Sehat</p>
        <p className={cn('mt-2 text-sm', t.muted)}>Tidak ada yang perlu diurus.</p>
      </div>
    )
  return (
    <div className="mt-2 flex flex-wrap items-baseline gap-x-5 gap-y-1">
      {v.crit ? <VNum n={v.crit} text="ditangani" cls={t.crit} muted={t.muted} /> : null}
      {v.warn ? <VNum n={v.warn} text="diperiksa" cls={t.warn} muted={t.muted} /> : null}
    </div>
  )
}

function FindingList({ d, tone = 'hero', className }: { d: Status | null; tone?: Tone; className?: string }) {
  const t = T[tone]
  const { list, errs, n } = useFindings(d)
  if (!n) return null
  return (
    <ul className={cn('divide-y overflow-y-auto border-t pb-1', t.line, className)}>
      {list.map((f) => (
        <FindingRow key={f.key} f={f} tone={tone} />
      ))}
      {/* Kegagalan pengumpulan tidak disembunyikan: layar yang terlihat sehat
          karena buta lebih berbahaya daripada layar yang mengaku tidak tahu. */}
      {errs.map((e) => (
        <li key={e} className="flex gap-3 px-5 py-2.5">
          <Dot level="warn" tone={tone} />
          <div className="min-w-0 text-sm">
            <p className="font-medium">Data tidak lengkap</p>
            <p className={cn('break-words', t.muted)}>{e}</p>
          </div>
        </li>
      ))}
    </ul>
  )
}

export function StatusTile({ d, className }: { d: Status | null; className?: string }) {
  return (
    <section
      aria-label="Status host"
      className={cn('flex min-h-0 min-w-0 flex-col rounded-xl bg-hero text-hero-foreground shadow-xs', className)}
    >
      <div className="px-5 pb-3 pt-4 lg:pb-2.5 lg:pt-3">
        <p className="text-sm font-medium text-hero-muted">Status host</p>
        <Verdict d={d} />
      </div>
      <FindingList d={d} className="min-h-0 flex-1" />
    </section>
  )
}

export function StatusFab({ d, updated, failed, className }: { d: Status | null; updated?: string; failed?: boolean; className?: string }) {
  const ref = useRef<HTMLDialogElement>(null)
  const { v, n } = useFindings(d)
  // Gagal memuat = data di layar basi: tombol ikut berteriak, bukan diam "Sehat".
  const label = !d
    ? 'Status host: memuat'
    : v.level === 'ok' && !n
      ? 'Status host: sehat'
      : `Status host: ${v.crit ? `${v.crit} perlu ditangani, ` : ''}${v.warn ? `${v.warn} perlu diperiksa` : ''}${n ? ` (${n} temuan)` : ''}`
  return (
    <>
      <button
        type="button"
        aria-label={label}
        aria-haspopup="dialog"
        onClick={() => ref.current?.showModal()}
        className={cn(
          'fixed bottom-[calc(1rem+env(safe-area-inset-bottom))] right-4 z-30 flex h-12 items-center gap-2 rounded-full bg-hero px-4 text-hero-foreground shadow-lg ring-1 ring-white/10',
          v.level === 'crit' && 'ring-2 ring-hero-crit',
          v.level === 'warn' && 'ring-2 ring-hero-warn',
          failed && 'ring-2 ring-hero-crit',
          className,
        )}
      >
        {failed ? <span className="text-sm font-semibold text-hero-crit">Gagal memuat</span> : null}
        {failed ? null : !d ? (
          <span className="text-sm text-hero-muted">…</span>
        ) : v.level === 'ok' && !n ? (
          <span className="font-dot text-xl leading-none text-hero-ok">Sehat</span>
        ) : (
          <>
            {v.crit ? <span className="text-xl font-semibold tabular-nums text-hero-crit">{v.crit}</span> : null}
            {v.warn ? <span className="text-xl font-semibold tabular-nums text-hero-warn">{v.warn}</span> : null}
            {!v.crit && !v.warn ? <span className="text-xl font-semibold tabular-nums text-hero-warn">{n}</span> : null}
            <span className="text-sm text-hero-muted">temuan</span>
          </>
        )}
      </button>

      {/* Lembar popup: <dialog> bawaan (fokus terkurung, Esc menutup). */}
      <dialog
        ref={ref}
        aria-label="Status host"
        className="mb-0 mt-auto max-h-[80svh] w-full max-w-none flex-col rounded-t-2xl border bg-card p-0 pb-[env(safe-area-inset-bottom)] text-card-foreground open:flex md:mb-auto md:max-w-lg md:rounded-2xl"
        onClick={(e) => {
          if (e.target === e.currentTarget) ref.current?.close()
        }}
      >
        <div className="flex items-start gap-3 px-5 pb-3 pt-4">
          <div className="min-w-0 flex-1">
            <p className="text-sm font-medium text-muted-foreground">
              Status host{updated ? ` · ${updated.replace(/^Diperbarui /, '')}` : ''}
            </p>
            <Verdict d={d} tone="card" />
          </div>
          <button
            type="button"
            aria-label="Tutup"
            onClick={() => ref.current?.close()}
            className="-mr-2 inline-flex size-11 items-center justify-center rounded-md hover:bg-accent"
          >
            <X className="size-5" aria-hidden />
          </button>
        </div>
        <FindingList d={d} tone="card" className="min-h-0 flex-1" />
      </dialog>
    </>
  )
}

function VNum({ n, text, cls, muted }: { n: number; text: string; cls: string; muted: string }) {
  return (
    <span className="flex items-baseline gap-2">
      <span className={cn('text-5xl font-semibold leading-none tabular-nums lg:text-3xl', cls)}>{n}</span>
      <span className={cn('text-sm', muted)}>
        <span className="lg:hidden">perlu </span>
        {text}
      </span>
    </span>
  )
}

// Di atas latar gelap pakai warna hero (token warn/crit tema terang terlalu
// redup di atas hitam); di popup pakai token tema.
function Dot({ level, tone }: { level: Level; tone: Tone }) {
  const t = T[tone]
  return (
    <span
      role="img"
      aria-label={level === 'crit' ? 'perlu ditangani' : 'perlu diperiksa'}
      className={cn('mt-1.5 inline-block size-2.5 shrink-0 rounded-full', level === 'crit' ? t.dotCrit : t.dotWarn)}
    />
  )
}

function FindingRow({ f, tone }: { f: Finding; tone: Tone }) {
  const t = T[tone]
  const sec = sectionOf(f)
  const body = (
    <>
      <Dot level={f.level} tone={tone} />
      <div className="min-w-0 flex-1 text-sm">
        <p className="font-medium">
          {f.subject ? <span className="font-mono">{f.subject}</span> : null}
          {f.subject ? <span className={t.muted}> · </span> : null}
          {f.title}
        </p>
        <p className={cn('line-clamp-2 break-words', t.muted)} title={f.detail}>
          {f.detail}
        </p>
      </div>
      {sec ? <ChevronRight className={cn('mt-1 size-4 shrink-0', t.muted)} aria-hidden /> : null}
    </>
  )
  return (
    <li>
      {/* Tautan ke bagian kelola yang menanganinya (di balik login). */}
      {sec ? (
        <a href={`admin.html#${sec}`} className={cn('flex gap-3 px-5 py-2.5', t.hover)}>
          {body}
        </a>
      ) : (
        <div className="flex gap-3 px-5 py-2.5">{body}</div>
      )}
    </li>
  )
}

/* ---------- ubin KPI ----------
   Lima metrik host + rekap container, ukuran sama. Label bisa diketuk untuk
   penjelasan (sengaja bukan tooltip hover: tidak ada di layar sentuh). */
const HELP: Record<string, string> = {
  CPU: 'Persen waktu CPU yang benar-benar bekerja, dihitung dari selisih dua pembacaan /proc/stat — bukan rata-rata sejak boot. Waktu menunggu disk (iowait) dihitung menganggur.',
  Memori:
    'RAM terpakai = MemTotal − MemAvailable dari /proc/meminfo. MemAvailable sudah memperhitungkan cache yang bisa dilepas, jadi lebih jujur daripada "free". ARC ZFS tidak dihitung sebagai memori bebas walau bisa dilepas.',
  'ARC ZFS':
    'Cache baca ZFS di RAM. "Dari batas" = dibanding c_max; "hit" = persen pembacaan yang terlayani dari RAM (di atas 90% sehat). ARC hampir penuh itu NORMAL — ZFS memakai RAM yang menganggur dan melepasnya saat aplikasi butuh. Karena itu bar ini tidak pernah berwarna peringatan.',
  Swap: 'Bagian RAM yang dipindahkan ke disk karena RAM penuh. Swap terpakai banyak sementara RAM terlihat lega = mesin pernah kehabisan memori, dan disk jauh lebih lambat daripada RAM.',
  Load: 'Load average BUKAN persen: rata-rata proses yang jalan atau menunggu giliran selama 1, 5, dan 15 menit. Bandingkan dengan jumlah core — 4,0 di mesin 8 core = setengah beban. 1m jauh di atas 15m berarti beban baru naik.',
  Container:
    'Rekap container Docker. Rinciannya (image, port, network, tombol start/stop) ada di Kelola → Container. Container yang bermasalah muncul di ubin Status host.',
}

interface KpiProps {
  label: string
  value: React.ReactNode
  unit?: string
  unitClass?: string
  sub?: React.ReactNode
  meter?: { value: number; level: Level; identity: string }
  spark?: SparkSpec
  level?: Level
  children?: React.ReactNode
}

function Kpi({ label, value, unit, unitClass, sub, meter, spark, level, open, setOpen, children }: KpiProps & { open: string; setOpen: (s: string) => void }) {
  return (
    <div
      className={cn(
        'flex min-w-0 flex-col rounded-xl border bg-card px-2.5 py-2 shadow-xs sm:p-4 lg:px-4 lg:py-3',
        level === 'warn' && 'border-warn',
        level === 'crit' && 'border-crit',
      )}
    >
      <button
        type="button"
        aria-expanded={open === label}
        aria-controls="kpi-help"
        onClick={() => setOpen(open === label ? '' : label)}
        className="-mx-1 self-start truncate rounded px-1 text-xs font-medium text-muted-foreground underline decoration-dotted underline-offset-4 hover:text-foreground sm:text-sm"
      >
        {label}
      </button>
      {/* ≥1024px: grafik kecil di samping angka, bukan di bawahnya — ubin jadi
          sepertiga lebih pendek. HP dan tablet tidak berubah. */}
      <div className="flex items-end gap-2">
        <BigStat value={value} unit={unit} unitClass={unitClass} className="mt-1 sm:mt-1.5 lg:[&>span:first-child]:text-2xl" />
        {spark ? <Spark spec={spark} className="ml-auto mt-0 hidden h-6 w-20 shrink-0 lg:block xl:w-24" /> : null}
      </div>
      {meter ? <Meter {...meter} /> : null}
      {/* HP: cukup angka + bar; keterangan dan grafik mulai dari 640px. */}
      {/* ≥1024px: keterangan dan tautan (mis. "4 bermasalah") sebaris. */}
      <div className="flex flex-1 flex-col lg:mt-1.5 lg:flex-none lg:flex-row lg:items-baseline lg:gap-2">
        {sub ? <p className="mt-1.5 min-w-0 truncate text-xs text-muted-foreground max-sm:hidden lg:mt-0">{sub}</p> : null}
        {children}
      </div>
      {spark ? <Spark spec={spark} className="mt-auto h-7 pt-2 max-sm:hidden lg:hidden" /> : null}
    </div>
  )
}

export function KpiTiles({
  h,
  sys,
  cs,
  ctrIssues,
  comp,
}: {
  h?: Host
  sys?: System
  cs: Container[]
  ctrIssues: number
  comp?: { zfs: Comp; docker: Comp }
}) {
  const [open, setOpen] = useState('')
  if (!h) return null
  const memUsed = h.mem_total_bytes - h.mem_available_bytes
  const memPct = pct(memUsed, h.mem_total_bytes)
  const arcPct = pct(h.arc_size_bytes, h.arc_max_bytes)
  const swapUsed = h.swap_total_bytes - h.swap_free_bytes
  const swapPct = pct(swapUsed, h.swap_total_bytes)
  const cores = sys?.cpu_cores
  const m = { open, setOpen }
  const running = cs.filter((c) => (c.state || '').toLowerCase() === 'running').length
  const stopped = cs.length - running

  return (
    <>
      {h.cpu_percent < 0 ? (
        <Kpi {...m} label="CPU" value="—" sub="Butuh dua pembacaan" spark={{ k: 'cpu' }} />
      ) : (
        <Kpi
          {...m}
          label="CPU"
          value={Math.round(h.cpu_percent)}
          unit="%"
          sub={cores ? `${cores} core` : undefined}
          meter={{ value: h.cpu_percent, level: h.cpu_percent >= 90 ? 'crit' : 'ok', identity: 'cpu' }}
          spark={{ k: 'cpu' }}
        />
      )}
      <Kpi
        {...m}
        label="Memori"
        value={memPct}
        unit="%"
        sub={`${bytes(memUsed)} dari ${bytes(h.mem_total_bytes)}`}
        meter={{ value: memPct, level: memPct >= 90 ? 'crit' : memPct >= 80 ? 'warn' : 'ok', identity: 'mem' }}
        spark={{ k: 'mem' }}
      />
      <Kpi
        {...m}
        label="ARC ZFS"
        value={bytes(h.arc_size_bytes)}
        sub={comp && comp.zfs !== 'on' ? compText(comp.zfs, 'ZFS') : `${arcPct}% dari batas · hit ${h.arc_hit_ratio.toFixed(1)}%`}
        meter={{ value: arcPct, level: 'ok', identity: 'arc' }}
        spark={{ k: 'arc' }}
      />
      {/* Load BUKAN persen, jadi tanpa bar: bar menyiratkan skala 0–100 yang keliru. */}
      <Kpi
        {...m}
        label="Load"
        value={h.load1.toFixed(2)}
        sub={`5m ${h.load5.toFixed(2)} · 15m ${h.load15.toFixed(2)}${cores ? ` · ${cores} core` : ''}`}
        spark={{ k: 'load1' }}
      />
      {h.swap_total_bytes > 0 ? (
        <Kpi
          {...m}
          label="Swap"
          value={bytes(swapUsed)}
          sub={`dari ${bytes(h.swap_total_bytes)}`}
          meter={{ value: swapPct, level: swapPct >= 50 ? 'warn' : 'ok', identity: 'swap' }}
          spark={{ k: 'swap' }}
        />
      ) : (
        <Kpi {...m} label="Swap" value="—" sub="Tidak ada swap" />
      )}
      <Kpi
        {...m}
        label="Container"
        value={cs.length ? `${running}/${cs.length}` : '—'}
        unit={cs.length ? 'jalan' : undefined}
        level={ctrIssues ? 'warn' : undefined}
        sub={
          comp && comp.docker !== 'on'
            ? compText(comp.docker, 'Docker')
            : !cs.length
              ? 'Socket Docker tidak terjangkau?'
              : stopped
                ? `${stopped} berhenti`
                : 'semua jalan'
        }
        unitClass="max-sm:hidden"
      >
        <a
          href="admin.html#container"
          className={cn(
            'mt-auto inline-flex shrink-0 items-center gap-1 self-start pt-1 text-xs font-medium hover:underline sm:pt-2 lg:ml-auto lg:mt-0 lg:pt-0',
            ctrIssues ? 'text-warn' : 'text-muted-foreground',
          )}
        >
          {ctrIssues ? (
            <>
              {ctrIssues}
              <span className="max-sm:hidden"> bermasalah</span>
              <span className="sm:hidden"> masalah</span>
            </>
          ) : (
            'Kelola'
          )}
          <ChevronRight className="size-3.5" aria-hidden />
        </a>
      </Kpi>
      {/* Satu pita penjelasan selebar grid KPI: ubin terlalu sempit untuk paragraf. */}
      {open ? (
        <div id="kpi-help" className="col-span-full rounded-xl bg-muted px-4 py-3">
          <p className="text-sm font-semibold">{open}</p>
          <p className="mt-1 text-sm text-muted-foreground">{HELP[open]}</p>
        </div>
      ) : null}
    </>
  )
}

function uptime(sec: number) {
  const d = Math.floor(sec / 86400)
  if (d > 0) return `${d} hari`
  const h = Math.floor(sec / 3600)
  if (h > 0) return `${h} jam`
  return `${Math.floor(sec / 60)} menit`
}

// "Debian GNU/Linux 13 (trixie)" → "Debian 13": cukup untuk baris ringkas.
const shortDistro = (d?: string) => (d || '').replace(/ GNU\/Linux/, '').replace(/\s*\(.*\)\s*$/, '')

/* Identitas mesin, di bawah nama app di header: satu baris kecil ringkas
   (distro · uptime ▾); diketuk → panel lengkap. Jarang berubah, tapi distro
   dan kernel adalah pertanyaan pertama saat sesuatu berperilaku aneh. */
export function SystemInfo({ sys, h }: { sys?: System; h?: Host }) {
  const ref = useRef<HTMLDetailsElement>(null)
  // <details> tidak menutup sendiri saat mengetuk di luar.
  useEffect(() => {
    const on = (e: Event) => {
      const el = ref.current
      if (el?.open && !el.contains(e.target as Node)) el.open = false
    }
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && ref.current?.open) ref.current.open = false
    }
    document.addEventListener('pointerdown', on)
    document.addEventListener('keydown', key)
    return () => {
      document.removeEventListener('pointerdown', on)
      document.removeEventListener('keydown', key)
    }
  }, [])
  if (!h) return null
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
  const distro = shortDistro(sys?.distro)
  return (
    <details ref={ref} className="group relative">
      <summary className="inline-flex cursor-pointer list-none items-center gap-0.5 rounded text-xs text-muted-foreground hover:text-foreground [&::-webkit-details-marker]:hidden">
        <span className="truncate">
          {distro ? `${distro} · ` : ''}menyala {uptime(h.uptime_seconds)}
        </span>
        <ChevronDown className="size-3.5 shrink-0 transition-transform group-open:rotate-180" aria-hidden />
        <span className="sr-only">— informasi sistem</span>
      </summary>
      <div className="absolute left-0 top-full z-40 mt-2 w-[min(24rem,calc(100vw-1.5rem))] rounded-xl border bg-card p-4 text-card-foreground shadow-lg">
        <p className="mb-3 text-sm font-semibold">Informasi sistem</p>
        <dl className="grid grid-cols-[minmax(0,8rem)_1fr] gap-x-4 gap-y-1.5 text-sm">
          {rows.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-muted-foreground">{k}</dt>
              <dd className="min-w-0 break-words">{v || '—'}</dd>
            </div>
          ))}
        </dl>
      </div>
    </details>
  )
}

function compText(c: Comp, name: string) {
  return c === 'off' ? `${name} tidak dipakai` : `${name} belum terpasang`
}
