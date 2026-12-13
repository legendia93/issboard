import { isEN } from './i18n'
import { RANK } from './sections'
import type { Finding, Level } from './types'

/* Temuan milik satu benda (pool, disk, container Postgres): Key berpola
   `<awalan><jenis>.<nama>`, mis. pool.full.kolam atau smart.temp./dev/sdd.
   Dicocokkan lewat akhiran Key karena tidak semua temuan mengisi subject. */
export function findingsFor(fs: Finding[] | undefined, prefix: string, name: string): Finding[] {
  return (fs || []).filter((f) => f.key.startsWith(prefix) && f.key.endsWith('.' + name))
}

export function worstLevel(fs: { level: Level }[]): Level | undefined {
  return fs.reduce<Level | undefined>((w, f) => (!w || RANK[f.level] > RANK[w] ? f.level : w), undefined)
}

/* Teks temuan sesuai bahasa tampilan: Go mengirim keduanya (title/detail dan
   title_en/detail_en); yang belum punya terjemahan jatuh ke bahasa Indonesia. */
export function ftitle(f: { title: string; title_en?: string }): string {
  return (isEN && f.title_en) || f.title
}
export function fdetail(f: { detail?: string; detail_en?: string }): string {
  return (isEN && f.detail_en) || f.detail || ''
}
