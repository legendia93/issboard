import { ChevronRight } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { StatusDot } from '@/components/StatusDot'
import { bytes, cn, relTime } from '@/lib/format'
import { RANK } from '@/lib/sections'
import type { DBReport, Level, PGContainer } from '@/lib/types'
import { Meter, Tile } from './parts'
import { tr } from '@/lib/i18n'

type Worst = Map<string, Level>

/* Database & backup (9C). Dua ubin sejajar di bawah Pool/Disk:
     Database — satu baris per container Postgres: versi, koneksi, ukuran.
     Backup   — malam terakhir, tujuan luar mesin, uji pulih, cakupan.
   Data dari cache issboard-db.timer; issboard tidak menyentuh Postgres. */

const KELOLA = (
  <a href="admin.html#db" className="inline-flex items-center gap-0.5 hover:text-foreground">
    {tr('Kelola', 'Manage')} <ChevronRight className="size-3.5" aria-hidden />
  </a>
)

export const usable = (c: PGContainer) => Math.max(0, (c.max_connections || 0) - (c.reserved || 0))
export const connPct = (c: PGContainer) => (usable(c) ? Math.round((c.connections * 100) / usable(c)) : 0)
export const totalBytes = (c: PGContainer) => (c.databases || []).reduce((n, d) => n + d.bytes, 0)
export const major = (c: PGContainer) => Math.floor((c.version_num || 0) / 10000)

/* Versi mayor tertinggal dari container lain = catatan, bukan temuan:
   upgrade Postgres keputusan per app, bukan sesuatu yang rusak. */
export function newestMajor(cs: PGContainer[]) {
  return cs.reduce((m, c) => Math.max(m, major(c)), 0)
}

export function DbTile({ db, worst, className }: { db: DBReport; worst: Worst; className?: string }) {
  const cs = db.containers || []
  const newest = newestMajor(cs)
  const listed = new Set((db.backup.pg_stacks || []).map((s) => s.container))
  return (
    <Tile
      title="Database"
      className={className}
      aside={
        <>
          {db.stale ? <span className="font-medium text-warn">cache basi · {relTime(db.written_at)}</span> : null}
          {KELOLA}
        </>
      }
    >
      {!cs.length ? (
        <p className="px-4 py-4 text-sm text-muted-foreground">{db.error || 'Tidak ada container Postgres di host ini.'}</p>
      ) : (
        <table className="w-full text-sm">
          <thead className="sr-only">
            <tr>
              <th>Container</th>
              <th>Versi</th>
              <th>Koneksi</th>
              <th>Ukuran</th>
            </tr>
          </thead>
          <tbody className="divide-y">
            {cs.map((c) => {
              const p = connPct(c)
              const lv: Level = p >= 90 ? 'crit' : p >= 70 ? 'warn' : 'ok'
              const behind = major(c) > 0 && major(c) < newest
              const down = !c.running || !!c.error
              return (
                <tr key={c.name} className="h-9 sm:h-11">
                  {/* HP: kolom nama yang mengalah (max-w-0 + w-full) supaya truncate
                      bekerja — sel tabel tidak memotong teks tanpa batas lebar. */}
                  <td className="py-1 pl-4 pr-2 max-sm:w-full max-sm:max-w-0">
                    <span className="flex min-w-0 items-center gap-2">
                      <StatusDot level={worst.get(c.name) || (down ? 'crit' : 'ok')} />
                      <span className="truncate font-mono font-medium" title={c.image}>
                        {c.name}
                      </span>
                      {db.backup.pg_stacks && !listed.has(c.name) ? <Badge variant="crit">tanpa backup</Badge> : null}
                    </span>
                  </td>
                  <td className="whitespace-nowrap px-2 tabular-nums">
                    {down ? (
                      <span className="text-crit">{c.running ? 'tak menjawab' : c.state}</span>
                    ) : (
                      <span
                        className={cn(behind ? 'font-medium text-warn' : 'text-muted-foreground')}
                        title={behind ? `tertinggal dari PG ${newest} di container lain` : c.version}
                      >
                        PG {major(c) || '?'}
                      </span>
                    )}
                  </td>
                  <td className="w-full px-2 max-sm:hidden">
                    {down ? null : (
                      <div className="flex items-center gap-2 [&>div]:mt-0">
                        <Meter value={p} level={lv} identity={c.name} />
                        <span
                          className={cn('whitespace-nowrap text-xs tabular-nums', lv === 'ok' ? 'text-muted-foreground' : 'font-medium')}
                          title={`${c.connections} dari ${usable(c)} slot (max_connections ${c.max_connections}, ${c.reserved} cadangan superuser)`}
                        >
                          {c.connections}/{usable(c)}
                        </span>
                      </div>
                    )}
                  </td>
                  <td className="whitespace-nowrap py-1 pl-2 pr-4 text-right tabular-nums text-muted-foreground">
                    <span className={cn('sm:hidden', lv !== 'ok' && 'font-medium text-foreground')}>{down ? '' : `${p}% · `}</span>
                    {down ? '' : bytes(totalBytes(c))}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      )}
    </Tile>
  )
}

const worstOf = (ls: Level[]) => ls.reduce<Level>((w, l) => (RANK[l] > RANK[w] ? l : w), 'ok')

function targetLevel(state: string): Level {
  return state === 'ok' ? 'ok' : state === 'skip' ? 'warn' : 'crit'
}

export function BackupTile({ db, findings, className }: { db: DBReport; findings: number; className?: string }) {
  const st = db.backup.status
  const run = st?.lastRun
  const rt = st?.restoreTest
  const cs = db.containers || []
  const listed = new Set((db.backup.pg_stacks || []).map((s) => s.container))
  const covered = cs.filter((c) => listed.has(c.name)).length
  return (
    <Tile title="Backup" className={className} aside={KELOLA}>
      {db.backup.error || !run ? (
        <p className="px-4 py-4 text-sm text-crit">{db.backup.error || 'Backup belum pernah tercatat.'}</p>
      ) : (
        <ul className="divide-y text-sm">
          <li className="flex items-center gap-2 px-4 py-2 sm:py-2.5">
            <StatusDot level={run.ok ? 'ok' : 'crit'} />
            <span className="font-medium">Malam terakhir</span>
            <span className="min-w-0 truncate text-muted-foreground">
              {relTime(run.finishedAt)} · {run.stacks.filter((s) => s.ok).length}/{run.stacks.length} stack
              <span className="max-sm:hidden"> · {bytes(run.stacks.reduce((n, s) => n + s.bytes, 0))}</span>
            </span>
          </li>
          <li className="flex items-center gap-2 px-4 py-2 sm:py-2.5">
            <StatusDot level={worstOf(run.targets.map((t) => targetLevel(t.state)))} />
            <span className="font-medium">Luar mesin</span>
            <span className="flex min-w-0 flex-wrap gap-1.5">
              {run.targets.map((t) => (
                <Badge key={t.name} variant={t.state === 'ok' ? 'outline' : (targetLevel(t.state) as 'warn' | 'crit')} title={t.message || t.snapshot}>
                  {t.name} {t.state === 'ok' ? '✓' : t.state}
                </Badge>
              ))}
            </span>
          </li>
          <li className="flex items-center gap-2 px-4 py-2 sm:py-2.5">
            <StatusDot level={!rt ? 'warn' : rt.ok ? 'ok' : 'crit'} />
            <span className="font-medium">Uji pulih</span>
            <span className="min-w-0 truncate text-muted-foreground">
              {!rt ? 'belum pernah' : `${rt.ok ? 'lolos' : 'GAGAL'} · ${relTime(rt.at)} · dari ${rt.source}`}
            </span>
          </li>
          {db.backup.pg_stacks ? (
            <li className="flex items-center gap-2 px-4 py-2 sm:py-2.5">
              <StatusDot level={covered < cs.length ? 'crit' : findings ? 'warn' : 'ok'} />
              <span className="font-medium">Cakupan</span>
              <span className="min-w-0 truncate text-muted-foreground">
                {covered}/{cs.length} container Postgres dibackup
                {findings ? <span className="font-medium text-warn"> · {findings} catatan</span> : null}
              </span>
            </li>
          ) : null}
        </ul>
      )}
    </Tile>
  )
}
