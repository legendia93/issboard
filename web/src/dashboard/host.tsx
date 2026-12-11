import { ChevronDown, ChevronRight, X } from 'lucide-react'
import { useRef, useState } from 'react'
import { bytes, cn, pct } from '@/lib/format'
import { RANK, sectionOf } from '@/lib/sections'
import type { Container, Finding, Host, Level, Status, System } from '@/lib/types'
import { BigStat, Meter, Spark } from './parts'
import type { SparkSpec } from './spark'

/* ---------- status host ----------
   Gelap di kedua tema (aksen Nothing OS). Sehat = kata "Sehat" dot-matrix
   pastel; bermasalah = angka pekat + daftar temuan.
   - ≥1024px: ubin di sudut kanan atas grid; daftar digulung di dalam ubin.
   - <1024px: tombol mengambang di kanan bawah; diketuk → lembar popup.
     Ubin penuh di HP memakan sepertiga layar, padahal temuan jarang berubah. */
function useFindings(d: Status | null) {
  const v = d?.verdict || { level: 'ok' as Level, warn: 0, crit: 0 }
  const list = [...(d?.findings || [])].sort((a, b) => RANK[b.level] - RANK[a.level])
  const errs = d?.errors || []
  return { v, list, errs, n: list.length + errs.length }
}

function Verdict({ d }: { d: Status | null }) {
  const { v } = useFindings(d)
  if (!d) return <p className="mt-3 text-sm text-hero-muted">Memuat…</p>
  if (v.level === 'ok')
    return (
      <div className="mt-2">
        <p className="font-dot text-5xl leading-none text-hero-ok">Sehat</p>
        <p className="mt-2 text-sm text-hero-muted">Tidak ada yang perlu diurus.</p>
      </div>
    )
  return (
    <div className="mt-2 flex flex-wrap items-baseline gap-x-5 gap-y-1">
      {v.crit ? <VNum n={v.crit} text="ditangani" cls="text-hero-crit" /> : null}
      {v.warn ? <VNum n={v.warn} text="diperiksa" cls="text-hero-warn" /> : null}
    </div>
  )
}

function FindingList({ d, className }: { d: Status | null; className?: string }) {
  const { list, errs, n } = useFindings(d)
  if (!n) return null
  return (
    <ul className={cn('divide-y divide-white/10 overflow-y-auto border-t border-white/10 pb-1', className)}>
      {list.map((f) => (
        <FindingRow key={f.key} f={f} />
      ))}
      {/* Kegagalan pengumpulan tidak disembunyikan: layar yang terlihat sehat
          karena buta lebih berbahaya daripada layar yang mengaku tidak tahu. */}
      {errs.map((e) => (
        <li key={e} className="flex gap-3 px-5 py-2.5">
          <HeroDot level="warn" />
          <div className="min-w-0 text-sm">
            <p className="font-medium">Data tidak lengkap</p>
            <p className="break-words text-hero-muted">{e}</p>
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
      <div className="px-5 pb-3 pt-4">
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
        className="mb-0 mt-auto max-h-[80svh] w-full max-w-none flex-col rounded-t-2xl bg-hero p-0 pb-[env(safe-area-inset-bottom)] text-hero-foreground open:flex md:mb-auto md:max-w-lg md:rounded-2xl"
        onClick={(e) => {
          if (e.target === e.currentTarget) ref.current?.close()
        }}
      >
        <div className="flex items-start gap-3 px-5 pb-3 pt-4">
          <div className="min-w-0 flex-1">
            <p className="text-sm font-medium text-hero-muted">
              Status host{updated ? ` · ${updated.replace(/^Diperbarui /, '')}` : ''}
            </p>
            <Verdict d={d} />
          </div>
          <button
            type="button"
            aria-label="Tutup"
            onClick={() => ref.current?.close()}
            className="-mr-2 inline-flex size-11 items-center justify-center rounded-md hover:bg-white/10"
          >
            <X className="size-5" aria-hidden />
          </button>
        </div>
        <FindingList d={d} className="min-h-0 flex-1" />
      </dialog>
    </>
  )
}

function VNum({ n, text, cls }: { n: number; text: string; cls: string }) {
  return (
    <span className="flex items-baseline gap-2">
      <span className={cn('text-5xl font-semibold leading-none tabular-nums', cls)}>{n}</span>
      <span className="text-sm text-hero-muted">perlu {text}</span>
    </span>
  )
}

// Titik di atas latar gelap: pakai warna hero (token warn/crit tema terang
// terlalu redup di atas hitam).
function HeroDot({ level }: { level: Level }) {
  return (
    <span
      role="img"
      aria-label={level === 'crit' ? 'perlu ditangani' : 'perlu diperiksa'}
      className={cn('mt-1.5 inline-block size-2.5 shrink-0 rounded-full', level === 'crit' ? 'bg-hero-crit' : 'bg-hero-warn')}
    />
  )
}

function FindingRow({ f }: { f: Finding }) {
  const sec = sectionOf(f)
  const body = (
    <>
      <HeroDot level={f.level} />
      <div className="min-w-0 flex-1 text-sm">
        <p className="font-medium">
          {f.subject ? <span className="font-mono">{f.subject}</span> : null}
          {f.subject ? <span className="text-hero-muted"> · </span> : null}
          {f.title}
        </p>
        <p className="line-clamp-2 break-words text-hero-muted" title={f.detail}>
          {f.detail}
        </p>
      </div>
      {sec ? <ChevronRight className="mt-1 size-4 shrink-0 text-hero-muted" aria-hidden /> : null}
    </>
  )
  return (
    <li>
      {/* Tautan ke bagian kelola yang menanganinya (di balik login). */}
      {sec ? (
        <a href={`admin.html#${sec}`} className="flex gap-3 px-5 py-2.5 hover:bg-white/5">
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
        'flex min-w-0 flex-col rounded-xl border bg-card px-2.5 py-2 shadow-xs sm:p-4',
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
      <BigStat value={value} unit={unit} unitClass={unitClass} className="mt-1 sm:mt-1.5" />
      {meter ? <Meter {...meter} /> : null}
      {/* HP: cukup angka + bar; keterangan dan grafik mulai dari 640px. */}
      {sub ? <p className="mt-1.5 truncate text-xs text-muted-foreground max-sm:hidden">{sub}</p> : null}
      {children}
      {spark ? <Spark spec={spark} className="mt-auto h-7 pt-2 max-sm:hidden" /> : null}
    </div>
  )
}

export function KpiTiles({ h, sys, cs, ctrIssues }: { h?: Host; sys?: System; cs: Container[]; ctrIssues: number }) {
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
        sub={`${arcPct}% dari batas · hit ${h.arc_hit_ratio.toFixed(1)}%`}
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
        sub={!cs.length ? 'Socket Docker tidak terjangkau?' : stopped ? `${stopped} berhenti` : 'semua jalan'}
        unitClass="max-sm:hidden"
      >
        <a
          href="admin.html#container"
          className={cn(
            'mt-auto inline-flex items-center gap-1 self-start pt-1 text-xs font-medium hover:underline sm:pt-2',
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

/* Identitas mesin, dilipat di bawah grid: jarang berubah, tapi distro dan
   kernel adalah pertanyaan pertama saat sesuatu berperilaku aneh. */
export function SystemInfo({ sys, h }: { sys?: System; h?: Host }) {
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
  return (
    <details className="group rounded-xl border bg-card shadow-xs">
      <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between px-4 py-2 text-sm font-medium [&::-webkit-details-marker]:hidden">
        <span>
          Informasi sistem{' '}
          <span className="font-normal text-muted-foreground">
            · {sys?.distro ? `${sys.distro} · ` : ''}menyala {uptime(h.uptime_seconds)}
          </span>
        </span>
        <ChevronDown className="size-4 text-muted-foreground transition-transform group-open:rotate-180" aria-hidden />
      </summary>
      <dl className="grid grid-cols-[minmax(0,9rem)_1fr] gap-x-4 gap-y-2 border-t px-4 py-4 text-sm sm:grid-cols-[minmax(0,9rem)_1fr_minmax(0,9rem)_1fr]">
        {rows.map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-muted-foreground">{k}</dt>
            <dd className="min-w-0 break-words">{v || '—'}</dd>
          </div>
        ))}
      </dl>
    </details>
  )
}
