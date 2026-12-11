import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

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

export function relTime(iso?: string): string {
  const t = iso ? new Date(iso).getTime() : 0
  if (!t) return '—'
  // Jam perangkat bisa sedikit lebih cepat dari server: jangan tulis "-1 dtk lalu".
  const s = Math.max(0, Math.round((Date.now() - t) / 1000))
  if (s < 5) return 'baru saja'
  if (s < 60) return `${s} dtk lalu`
  if (s < 3600) return `${Math.round(s / 60)} mnt lalu`
  if (s < 86400) return `${Math.round(s / 3600)} jam lalu`
  return `${Math.round(s / 86400)} hari lalu`
}

// Waktu ke depan ("dalam 5 mnt") — jadwal timer. Waktu lampau jatuh ke relTime.
export function relWhen(iso?: string): string {
  const t = iso ? new Date(iso).getTime() : 0
  if (!t) return '—'
  const s = Math.round((t - Date.now()) / 1000)
  if (s <= 0) return relTime(iso)
  if (s < 60) return `dalam ${s} dtk`
  if (s < 3600) return `dalam ${Math.round(s / 60)} mnt`
  if (s < 86400) return `dalam ${Math.round(s / 3600)} jam`
  return `dalam ${Math.round(s / 86400)} hari`
}

// zpool status sudah menulis "scrub repaired ..." di baris scan:, jadi label
// "Scrub:" di kartu akan menghasilkan "Scrub: scrub repaired ...".
export function scrubText(line?: string): string {
  if (!line || line === 'none requested') return 'belum pernah'
  return line.replace(/^scrub\s+/, '')
}

export function poolShape(p: { mirrored: boolean; devices?: string[] }): string {
  if (p.mirrored) return 'redundan (mirror/raidz)'
  return p.devices && p.devices.length > 1 ? 'STRIPE — tanpa redundansi' : 'disk tunggal'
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
