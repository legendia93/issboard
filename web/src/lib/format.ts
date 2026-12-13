import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'
import { tr } from '@/lib/i18n'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

export function bytes(n: number | null | undefined): string {
  if (!n || n < 0) return '0'
  const u = ['B', 'K', 'M', 'G', 'T', 'P']
  let i = 0
  let v = n
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024
    i++
  }
  return (v < 10 && i > 0 ? v.toFixed(1) : Math.round(v)) + u[i]
}

export function pct(a: number, b: number): number {
  return b > 0 ? Math.round((a / b) * 100) : 0
}

export function round1(v: number): number {
  return Math.round(v * 10) / 10
}

/** "0.14.2" → "v0.14.2"; build lokal tanpa versi tetap "dev". */
export function verLabel(v?: string): string {
  if (!v) return ''
  return /^\d/.test(v) ? 'v' + v : v
}

/** Teks tooltip versi: versi, commit, waktu build. */
export function verTitle(b?: { version: string; commit?: string; built?: string; dirty?: boolean }): string {
  if (!b) return ''
  const parts = ['issboard ' + verLabel(b.version)]
  if (b.commit) parts.push('commit ' + b.commit + (b.dirty ? '+dirty' : ''))
  if (b.built) parts.push(new Date(b.built).toLocaleString())
  return parts.join(' · ')
}

export function relTime(iso?: string): string {
  const t = iso ? new Date(iso).getTime() : 0
  if (!t) return '—'
  // Jam perangkat bisa sedikit lebih cepat dari server: jangan tulis "-1 dtk lalu".
  const s = Math.max(0, Math.round((Date.now() - t) / 1000))
  if (s < 5) return tr('baru saja', 'just now')
  if (s < 60) return tr(`${s} dtk lalu`, `${s}s ago`)
  if (s < 3600) return tr(`${Math.round(s / 60)} mnt lalu`, `${Math.round(s / 60)} min ago`)
  if (s < 86400) return tr(`${Math.round(s / 3600)} jam lalu`, `${Math.round(s / 3600)} h ago`)
  return tr(`${Math.round(s / 86400)} hari lalu`, `${Math.round(s / 86400)} days ago`)
}

// Waktu ke depan ("dalam 5 mnt") — jadwal timer. Waktu lampau jatuh ke relTime.
export function relWhen(iso?: string): string {
  const t = iso ? new Date(iso).getTime() : 0
  if (!t) return '—'
  const s = Math.round((t - Date.now()) / 1000)
  if (s <= 0) return relTime(iso)
  if (s < 60) return tr(`dalam ${s} dtk`, `in ${s}s`)
  if (s < 3600) return tr(`dalam ${Math.round(s / 60)} mnt`, `in ${Math.round(s / 60)} min`)
  if (s < 86400) return tr(`dalam ${Math.round(s / 3600)} jam`, `in ${Math.round(s / 3600)} h`)
  return tr(`dalam ${Math.round(s / 86400)} hari`, `in ${Math.round(s / 86400)} days`)
}

// zpool status sudah menulis "scrub repaired ..." di baris scan:, jadi label
// "Scrub:" di kartu akan menghasilkan "Scrub: scrub repaired ...".
export function scrubText(line?: string): string {
  if (!line || line === 'none requested') return tr('belum pernah', 'never')
  return line.replace(/^scrub\s+/, '')
}

export function poolShape(p: { mirrored: boolean; devices?: string[] }): string {
  if (p.mirrored) return tr('redundan (mirror/raidz)', 'redundant (mirror/raidz)')
  return p.devices && p.devices.length > 1 ? tr('STRIPE — tanpa redundansi', 'STRIPE — no redundancy') : tr('disk tunggal', 'single disk')
}

/* Pastel = IDENTITAS data ("pool yang mana"), bukan status. Dipetakan dari
   nama supaya satu pool memegang warna yang sama di bar dan sparkline-nya. */
const PASTELS = ['mint', 'sky', 'lav', 'teal'] as const

export function pastelFor(name: string): React.CSSProperties {
  let h = 0
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0
  const p = PASTELS[h % PASTELS.length]
  return { '--fill': `var(--p-${p}-fill)`, '--line': `var(--p-${p}-line)` } as React.CSSProperties
}
