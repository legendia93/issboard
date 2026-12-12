import type { Finding, Level } from './types'

/* Temuan → bagian kelola yang menanganinya. Dibaca dari awalan kunci temuan
   (internal/health): pool.*, smart.*, snap.*, ctr.*, db.* & backup.* (9C). Temuan host (memori,
   swap, dll.) tidak punya bagian kelola sendiri. Dipakai dashboard untuk
   tautan "urus" dan sidebar kelola untuk lencana jumlah temuan. */
export type FindingSection = 'pool' | 'disk' | 'dataset' | 'container' | 'db' | 'folder'

const PREFIX: [string, FindingSection][] = [
  ['pool.', 'pool'],
  ['fs.', 'folder'],
  ['smart.', 'disk'],
  ['snap.', 'dataset'],
  ['ctr.', 'container'],
  ['db.', 'db'],
  ['backup.', 'db'],
]

export function sectionOf(f: Finding): FindingSection | null {
  for (const [p, s] of PREFIX) if (f.key.startsWith(p)) return s
  return null
}

export const RANK: Record<Level, number> = { ok: 0, warn: 1, crit: 2 }

/* Jumlah dan tingkat terburuk temuan per bagian. */
export function countBySection(list: Finding[]): Map<FindingSection, { n: number; level: Level }> {
  const m = new Map<FindingSection, { n: number; level: Level }>()
  for (const f of list) {
    const s = sectionOf(f)
    if (!s) continue
    const cur = m.get(s) || { n: 0, level: 'ok' as Level }
    m.set(s, { n: cur.n + 1, level: RANK[f.level] > RANK[cur.level] ? f.level : cur.level })
  }
  return m
}
