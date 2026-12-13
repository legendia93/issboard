import { bytes, round1 } from '@/lib/format'
import type { History, HistoryPoint, Status } from '@/lib/types'
import { tr } from '@/lib/i18n'

/* Sparkline digambar tangan sebagai satu <path> SVG. TIDAK ADA pustaka
   grafik: deret angka jadi garis itu belasan baris, dan halaman ini harus
   tetap tanpa aset pihak ketiga (CSP default-src 'self', host tanpa internet). */

export type SparkKey = 'cpu' | 'load1' | 'mem' | 'swap' | 'arc' | 'pool' | 'disk'
export interface SparkSpec {
  k: SparkKey
  name?: string
}
export type Range = 'fine' | 'coarse'
interface Sample {
  t: number
  v: number | null
}

/* Titik live dari polling /status, disimpan di memori browser saja. Agent
   menulis riwayat tiap menit; menyambung titik yang baru dibaca ke ekor
   grafik membuat halaman terasa hidup tanpa daemon di server. */
const LIVE = new Map<string, { t: number; v: number }[]>()
const LIVE_MAX = 240
const liveKey = (s: SparkSpec) => s.k + (s.name ? ':' + s.name : '')

function pushLive(spec: SparkSpec, t: number, v: number) {
  const k = liveKey(spec)
  const arr = LIVE.get(k) || []
  const last = arr[arr.length - 1]
  if (last && t - last.t < 5) return // hindari dobel saat refresh manual
  arr.push({ t, v })
  if (arr.length > LIVE_MAX) arr.splice(0, arr.length - LIVE_MAX)
  LIVE.set(k, arr)
}

const nul = (v: number | null | undefined) => (v === undefined || v === null ? null : v)

// Nilai satu metrik dari satu titik riwayat. null = TIDAK TERBACA — dibedakan
// dari nol, dan digambar sebagai putus, bukan jurang.
function pointValue(p: HistoryPoint, s: SparkSpec): number | null {
  switch (s.k) {
    case 'cpu':
      return p.cpu < 0 ? null : p.cpu
    case 'load1':
      return p.load1
    case 'mem':
      return p.mem_used
    case 'swap':
      return p.swap_used
    case 'arc':
      return p.arc
    case 'pool':
      return p.pools ? nul(p.pools[s.name!]) : null
    case 'disk':
      return p.disks ? nul(p.disks[s.name!]) : null
  }
}

// Nilai yang sama dari snapshot /status — supaya ekor grafik menyambung ke
// angka yang sedang tertulis besar di kartu.
function liveValue(d: Status, s: SparkSpec): number | null {
  const h = d.host
  switch (s.k) {
    case 'cpu':
      return h.cpu_percent < 0 ? null : round1(h.cpu_percent)
    case 'load1':
      return h.load1
    case 'mem':
      return h.mem_total_bytes - h.mem_available_bytes
    case 'swap':
      return h.swap_total_bytes - h.swap_free_bytes
    case 'arc':
      return h.arc_size_bytes
    case 'pool': {
      const p = (d.pools || []).find((x) => x.name === s.name)
      return p && p.size_bytes > 0 ? round1((p.alloc_bytes / p.size_bytes) * 100) : null
    }
    case 'disk': {
      const k = (d.smart?.disks || []).find((x) => x.device === s.name)
      // Disk tidur tidak melaporkan suhu; itu bukan 0 °C.
      return k && !k.standby && k.temperature_c ? k.temperature_c : null
    }
  }
}

export function collectLive(d: Status) {
  if (!d.host) return
  const t = Math.floor(new Date(d.collected_at).getTime() / 1000) || Math.floor(Date.now() / 1000)
  const specs: SparkSpec[] = [{ k: 'cpu' }, { k: 'load1' }, { k: 'mem' }, { k: 'swap' }, { k: 'arc' }]
  for (const p of d.pools || []) specs.push({ k: 'pool', name: p.name })
  for (const k of d.smart?.disks || []) specs.push({ k: 'disk', name: k.device })
  for (const s of specs) {
    const v = liveValue(d, s)
    if (v !== null && !Number.isNaN(v)) pushLive(s, t, v)
  }
}

/* Autoscale murni membesar-besarkan hal sepele: pool yang bergerak dari 62,0%
   ke 62,4% tergambar seperti tebing. Tiap metrik punya rentang MINIMUM. */
const SPAN_MIN: Partial<Record<SparkKey, number>> = { cpu: 20, load1: 0.5, pool: 8, disk: 6 }

function domain(values: number[], s: SparkSpec): [number, number] {
  let lo = Math.min(...values)
  let hi = Math.max(...values)
  const min = SPAN_MIN[s.k] ?? Math.max(hi * 0.08, 1)
  if (hi - lo < min) {
    const mid = (hi + lo) / 2
    lo = mid - min / 2
    hi = mid + min / 2
  }
  if (s.k === 'cpu' || s.k === 'pool') {
    lo = Math.max(0, lo)
    hi = Math.min(100, hi)
  }
  if (s.k === 'load1') lo = Math.max(0, lo)
  if (hi - lo <= 0) hi = lo + 1
  return [lo, hi]
}

/* Riwayat yang bolong — agent mati, mesin baru menyala — digambar PUTUS.
   Menyambungnya lurus menyembunyikan justru periode yang tidak terpantau. */
function segments(series: Sample[], step: number) {
  const out: { t: number; v: number }[][] = []
  let cur: { t: number; v: number }[] = []
  let prev: number | null = null
  for (const s of series) {
    const bolong = prev !== null && s.t - prev > step * 2.5
    if (s.v === null || bolong) {
      if (cur.length) out.push(cur)
      cur = []
    }
    if (s.v !== null) cur.push({ t: s.t, v: s.v })
    prev = s.t
  }
  if (cur.length) out.push(cur)
  return out
}

export const SPARK_H = 34

export interface SparkData {
  path: string | null
  title: string
}

export function sparkData(hist: History | null, range: Range, s: SparkSpec): SparkData {
  if (!hist) return { path: null, title: tr('riwayat belum dimuat', 'history not loaded yet') }
  const layer = range === 'coarse' ? hist.coarse : hist.fine
  const step = layer?.step_seconds || 60
  const series: Sample[] = (layer?.points || []).map((p) => ({ t: p.t, v: pointValue(p, s) }))

  // Titik live hanya disambung ke lapis halus; di grafik 24 jam tidak menambah apa pun.
  if (range === 'fine') {
    const akhir = series.length ? series[series.length - 1].t : 0
    for (const x of LIVE.get(liveKey(s)) || []) if (x.t > akhir) series.push(x)
  }

  const vals = series.filter((x) => x.v !== null).map((x) => x.v as number)
  if (vals.length < 2) return { path: null, title: hist.note || tr('belum cukup riwayat untuk digambar', 'not enough history to draw') }

  const [lo, hi] = domain(vals, s)
  const t0 = series[0].t
  const tspan = Math.max(1, series[series.length - 1].t - t0)
  const pad = 2
  const x = (t: number) => ((t - t0) / tspan) * 100
  const y = (v: number) => SPARK_H - pad - ((v - lo) / (hi - lo)) * (SPARK_H - pad * 2)

  let d = ''
  for (const seg of segments(series, step)) {
    if (seg.length === 1) {
      // Titik tunggal diberi ruas sangat pendek supaya tetap terlihat.
      d += `M${x(seg[0].t).toFixed(2)} ${y(seg[0].v).toFixed(2)}h.6`
      continue
    }
    seg.forEach((p, i) => {
      d += (i ? 'L' : 'M') + x(p.t).toFixed(2) + ' ' + y(p.v).toFixed(2) + ' '
    })
  }
  const fmt = (v: number) => (s.k === 'mem' || s.k === 'arc' || s.k === 'swap' ? bytes(v) : String(round1(v)))
  const jam = range === 'coarse' ? tr('24 jam', '24 h') : tr('1 jam', '1 h')
  return {
    path: d.trim() || null,
    title: tr(`${jam} terakhir · terendah ${fmt(Math.min(...vals))} · tertinggi ${fmt(Math.max(...vals))}`, `last ${jam} · low ${fmt(Math.min(...vals))} · high ${fmt(Math.max(...vals))}`),
  }
}
