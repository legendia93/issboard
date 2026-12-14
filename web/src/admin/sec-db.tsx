import { Badge } from '@/components/ui/badge'
import { Code, Guide, Have, More, Step } from './guide'
import { Card } from '@/components/ui/card'
import { StatusDot } from '@/components/StatusDot'
import { connPct, major, newestMajor, totalBytes, usable } from '@/dashboard/db'
import { bytes, cn, relTime } from '@/lib/format'
import type { DBReport, NameCount, PGContainer } from '@/lib/types'
import { useAdmin } from './ctx'
import { BackupSetup } from './sec-backup'
import { Fold, FoldBody, InlineFold, KV, Note, SectionHead } from './ui'
import { tr } from '@/lib/i18n'

/* Kelola → Database & backup (9C). Hanya baca: tidak ada tombol yang
   menyentuh Postgres atau skrip backup. Rincian di sini menggantikan halaman
   Backup & DB di panel master app (dihapus setelah ini terpasang). */

const DB_SHOWN = 8

const at = (iso: string) =>
  new Date(iso).toLocaleString(tr('id-ID', 'en-GB'), {
    day: 'numeric',
    month: 'short',
    hour: '2-digit',
    minute: '2-digit',
  })

function counts(xs: NameCount[] | undefined, empty: React.ReactNode = tr('tidak ada koneksi', 'no connections')) {
  if (!xs?.length) return <span className="text-muted-foreground">{empty}</span>
  return xs.map((x) => `${x.name || tr('(tanpa db)', '(no db)')} ${x.n}`).join(' · ')
}

function dur(s: number) {
  if (!s) return '—'
  if (s < 60) return `${s} ${tr('dtk', 's')}`
  if (s < 3600) return `${Math.round(s / 60)} ${tr('mnt', 'min')}`
  return `${Math.round(s / 3600)} ${tr('jam', 'h')}`
}

function ContainerCard({ c, newest, listed, hasList }: { c: PGContainer; newest: number; listed: boolean; hasList: boolean }) {
  const down = !c.running || !!c.error
  const p = connPct(c)
  const dbs = c.databases || []
  const behind = major(c) > 0 && major(c) < newest
  const level = down || p >= 90 || (hasList && !listed) ? 'crit' : p >= 70 || behind ? 'warn' : 'ok'
  return (
    <Fold
      level={level}
      title={c.name}
      mono
      // Versi tertinggal saja tidak membuka kartu: itu catatan, bukan yang perlu ditindak.
      open={down || p >= 70 || (hasList && !listed)}
      sub={
        down ? (
          <span className="text-sm font-medium text-crit">{tr('tidak jalan', 'not running')}</span>
        ) : hasList && !listed ? (
          <span className="text-sm font-medium text-crit">{tr('tanpa backup', 'no backup')}</span>
        ) : null
      }
      aside={
        down ? null : (
          <>
            <span
              className={cn('text-sm tabular-nums text-muted-foreground', p >= 90 ? 'font-medium text-crit' : p >= 70 && 'font-medium text-warn')}
            >
              {c.connections}/{usable(c)}
            </span>
            <Badge variant={behind ? 'warn' : 'outline'}>PG {major(c) || '?'}</Badge>
          </>
        )
      }
    >
      <FoldBody>
        {down ? (
          <p className="text-sm text-crit">{c.running ? c.error : tr(`container berstatus "${c.state}"`, `container state "${c.state}"`)}</p>
        ) : (
          <>
            <KV
              rows={[
                ['Image', <span className="break-all font-mono text-xs">{c.image}</span>],
                ['Compose', c.project || '—'],
                [
                  tr('Koneksi', 'Connections'),
                  <span>
                    <span className={cn('font-medium tabular-nums', p >= 90 ? 'text-crit' : p >= 70 && 'text-warn')}>
                      {c.connections}/{usable(c)}
                    </span>{' '}
                    <span className="text-muted-foreground">
                      ({p}% · max_connections {c.max_connections}, {c.reserved} {tr('cadangan superuser', 'reserved for superuser')})
                    </span>
                  </span>,
                ],
                [tr('Per database', 'By database'), counts(c.by_db)],
                [tr('Per role', 'By role'), counts(c.by_role)],
                [tr('Query terlama', 'Longest query'), dur(c.longest_query_s)],
                [tr('Transaksi idle', 'Idle transaction'), dur(c.longest_idle_tx_s)],
                ...(behind
                  ? ([[tr('Catatan', 'Note'), <span className="text-warn">{tr(`versi mayor tertinggal dari PG ${newest} di container lain`, `major version behind PG ${newest} in another container`)}</span>]] as [
                      string,
                      React.ReactNode,
                    ][])
                  : []),
              ]}
            />
            <div>
              <h3 className="mb-1.5 text-sm font-medium">
                {dbs.length} database · {bytes(totalBytes(c))}
              </h3>
              <ul className="divide-y rounded-lg border text-sm">
                {dbs.slice(0, DB_SHOWN).map((d) => (
                  <li key={d.name} className="flex justify-between gap-3 px-3 py-1.5">
                    <span className="min-w-0 truncate font-mono text-xs">{d.name}</span>
                    <span className="tabular-nums text-muted-foreground">{bytes(d.bytes)}</span>
                  </li>
                ))}
              </ul>
              {dbs.length > DB_SHOWN ? (
                <InlineFold
                  className="mt-1"
                  label={<span className="font-normal text-muted-foreground">{dbs.length - DB_SHOWN} {tr('database lainnya', 'more databases')}</span>}
                >
                  <ul className="divide-y rounded-lg border text-sm">
                    {dbs.slice(DB_SHOWN).map((d) => (
                      <li key={d.name} className="flex justify-between gap-3 px-3 py-1.5">
                        <span className="min-w-0 truncate font-mono text-xs">{d.name}</span>
                        <span className="tabular-nums text-muted-foreground">{bytes(d.bytes)}</span>
                      </li>
                    ))}
                  </ul>
                </InlineFold>
              ) : null}
            </div>
          </>
        )}
      </FoldBody>
    </Fold>
  )
}

function BackupCard({ db }: { db: DBReport }) {
  const b = db.backup
  const st = b.status
  const run = st?.lastRun
  const rt = st?.restoreTest
  if (b.off) {
    return (
      <Card className="p-4 md:p-5">
        <p className="text-sm">{tr('Pemeriksaan backup mati — lokasi status backup belum diatur.', 'Backup check is off — the backup status location is not set.')}</p>
        <Note>{tr('Atur lewat langkah di bawah.', 'Set it up with the steps below.')}</Note>
      </Card>
    )
  }
  if (b.error || !run) {
    return (
      <Card className="p-4 md:p-5">
        <p className="text-sm text-crit">{b.error || tr('Backup belum pernah tercatat.', 'No backup recorded yet.')}</p>
        <Note>{tr('Sumber', 'Source')}: {b.source}</Note>
      </Card>
    )
  }
  return (
    <Card className="grid gap-5 p-4 md:p-5">
      <div className="flex flex-wrap items-center gap-2">
        <StatusDot level={run.ok ? 'ok' : 'crit'} />
        <h2 className="text-base font-semibold">{tr('Malam', 'Night of')} {run.date}</h2>
        <Badge variant={run.ok ? 'outline' : 'crit'}>{run.ok ? tr('berhasil', 'succeeded') : tr('gagal', 'failed')}</Badge>
        <span className="text-sm text-muted-foreground">
          {tr('selesai', 'finished')} {at(run.finishedAt)} ({relTime(run.finishedAt)})
        </span>
      </div>

      <div className="overflow-x-auto">
        <table className="w-full text-sm">
          <thead className="text-left text-xs text-muted-foreground">
            <tr>
              <th className="py-1 pr-3 font-medium">Stack</th>
              <th className="px-3 font-medium">Database</th>
              <th className="px-3 text-right font-medium">{tr('Ukuran', 'Size')}</th>
              <th className="px-3 text-right font-medium">{tr('Baris', 'Rows')}</th>
              <th className="pl-3 font-medium">{tr('Catatan', 'Notes')}</th>
            </tr>
          </thead>
          <tbody className="divide-y">
            {run.stacks.map((s) => (
              <tr key={s.name}>
                <td className="py-1.5 pr-3">
                  <span className="flex items-center gap-2">
                    <StatusDot level={s.ok ? 'ok' : 'crit'} />
                    <span className="font-mono text-xs">{s.name}</span>
                  </span>
                </td>
                <td className="px-3 tabular-nums">{s.databases || '—'}</td>
                <td className="whitespace-nowrap px-3 text-right tabular-nums">{bytes(s.bytes)}</td>
                <td className="px-3 text-right tabular-nums">{s.rows ? s.rows.toLocaleString(tr('id-ID', 'en-US')) : '—'}</td>
                <td className={cn('pl-3 text-muted-foreground', !s.ok && 'text-crit')}>{s.message}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <KV
        rows={[
          [
            tr('Luar mesin', 'Off-site'),
            <span className="flex flex-wrap gap-1.5">
              {run.targets.map((t) => {
                const repo = st?.repos?.find((r) => r.name === t.name)
                return (
                  <Badge
                    key={t.name}
                    variant={t.state === 'ok' ? 'outline' : 'crit'}
                    title={t.message}
                    className="h-auto max-w-full whitespace-normal py-0.5 text-left"
                  >
                    {t.name} {t.state}
                    {t.snapshot ? ` · ${t.snapshot}` : ''}
                    {repo?.bytes
                      ? ` · ${bytes(repo.bytes)} / ${bytes(repo.quotaBytes)} (${Math.round((repo.bytes * 100) / repo.quotaBytes)}%, ${tr('batas', 'limit')} ${repo.limitPct || 75}%)`
                      : ''}
                  </Badge>
                )
              })}
            </span>,
          ],
          [
            tr('Uji pulih', 'Restore test'),
            !rt ? (
              <span className="text-warn">{tr('belum pernah dijalankan', 'never run')}</span>
            ) : (
              <div className="grid gap-1">
                <span>
                  <span className={rt.ok ? '' : 'font-medium text-crit'}>{rt.ok ? tr('lolos', 'passed') : tr('GAGAL', 'FAILED')}</span> · {at(rt.at)} ({relTime(rt.at)}) · {tr('dari', 'from')}{' '}
                  {rt.source}
                </span>
                <ul className="text-xs text-muted-foreground">
                  {rt.items.map((it) => (
                    <li key={it.name} className={it.ok ? undefined : 'text-crit'}>
                      {it.name}: {it.detail}
                    </li>
                  ))}
                </ul>
              </div>
            ),
          ],
          [tr('Sumber', 'Source'), <span className="break-all font-mono text-xs">{b.source}</span>],
        ]}
      />

      {st?.history?.length ? (
        <InlineFold label={tr(`Riwayat ${st.history.length} malam`, `History: ${st.history.length} nights`)}>
          <ul className="divide-y rounded-lg border text-sm">
            {st.history.map((h) => (
              <li key={h.date} className="flex flex-wrap items-center gap-x-3 gap-y-0.5 px-3 py-1.5">
                <StatusDot level={h.ok ? 'ok' : 'crit'} />
                <span className="tabular-nums">{h.date}</span>
                <span className="text-muted-foreground">
                  {h.stacksOk}/{h.stacksTotal} stack · {bytes(h.bytes)}
                </span>
                <span className="ml-auto text-xs text-muted-foreground">
                  {Object.entries(h.targets)
                    .map(([k, v]) => `${k} ${v}`)
                    .join(' · ')}
                </span>
              </li>
            ))}
          </ul>
        </InlineFold>
      ) : null}
    </Card>
  )
}


const STATUS_EXAMPLE = `{
  "updatedAt": "2026-12-12T02:10:00+07:00",
  "lastRun": {
    "date": "2026-12-12",
    "startedAt": "2026-12-12T02:00:00+07:00",
    "finishedAt": "2026-12-12T02:10:00+07:00",
    "ok": true,
    "stacks": [
      { "name": "app", "ok": true, "databases": 2, "bytes": 123456789 }
    ],
    "targets": [
      { "name": "luar-mesin", "state": "ok" }
    ]
  },
  "restoreTest": {
    "at": "2026-12-01T03:00:00+07:00", "source": "luar-mesin", "ok": true
  }
}`

/* Rujukan, tertutup: deteksi container dan bentuk status.json untuk yang
   memakai skrip backup sendiri. */
function DetectGuide({ db }: { db?: DBReport }) {
  const cs = db?.containers || []
  return (
    <Guide
      title={tr('Format status.json & deteksi container', 'status.json format & container detection')}
      intro={tr('Untuk skrip backup sendiri, dan cara container Postgres ditemukan.', 'For your own backup script, and how Postgres containers are found.')}
    >
      <Step n={1} title={tr('Container Postgres — otomatis', 'Postgres containers — automatic')} done={cs.length > 0}>
        <p>
          {tr(
            <>
              Image yang namanya mengandung <code>postgres</code> dipantau tanpa kata sandi. Image lain (PostGIS, Timescale): label{' '}
              <code>issboard.postgres: "true"</code>; database dev yang sering mati: <code>"false"</code>. Label terbaca setelah container dibuat ulang.
            </>,
            <>
              Images whose name contains <code>postgres</code> are monitored without a password. Other images (PostGIS, Timescale): label{' '}
              <code>issboard.postgres: "true"</code>; a dev database that is often stopped: <code>"false"</code>. Labels are read after the container is
              recreated.
            </>,
          )}
        </p>
        <Have ok={cs.length > 0}>{cs.length > 0 ? tr(`${cs.length} container Postgres ditemukan.`, `${cs.length} Postgres containers found.`) : tr('Belum ada container Postgres.', 'No Postgres containers yet.')}</Have>
      </Step>
      <Step n={2} title={tr('Skrip sendiri: tulis status.json', 'Own script: write status.json')}>
        <Code label={tr('bentuk minimal (waktu RFC 3339)', 'minimal shape (RFC 3339 times)')}>{STATUS_EXAMPLE}</Code>
        <More label={tr('Aturan yang dinilai', 'Rules applied')}>
          <ul className="grid list-disc gap-1 pl-5">
            <li>
              {tr(
                <>
                  <code>lastRun</code> lebih dari 26 jam atau <code>ok: false</code> → kritis
                </>,
                <>
                  <code>lastRun</code> older than 26 hours or <code>ok: false</code> → critical
                </>,
              )}
            </li>
            <li>
              {tr(
                <>
                  <code>targets[].state</code> selain <code>ok</code> → <code>skip</code> perhatian, lainnya kritis
                </>,
                <>
                  <code>targets[].state</code> other than <code>ok</code> → <code>skip</code> warning, anything else critical
                </>,
              )}
            </li>
            <li>
              {tr(
                <>
                  <code>restoreTest</code> tidak ada atau lebih dari 40 hari → perhatian; gagal → kritis
                </>,
                <>
                  <code>restoreTest</code> missing or older than 40 days → warning; failed → critical
                </>,
              )}
            </li>
            <li>
              {tr(
                <>
                  opsional <code>repos[]</code> dengan <code>bytes</code>/<code>quotaBytes</code> (+ <code>limitPct</code>, bawaan 75): 10 poin di bawah batas perhatian, di batas kritis
                </>,
                <>
                  optional <code>repos[]</code> with <code>bytes</code>/<code>quotaBytes</code> (+ <code>limitPct</code>, default 75): warning 10 points below the limit, critical at the limit
                </>,
              )}
            </li>
          </ul>
        </More>
      </Step>
    </Guide>
  )
}

function DbGuide({ db }: { db?: DBReport }) {
  return <DetectGuide db={db} />
}

export function SecDB() {
  const { status } = useAdmin()
  const db = status?.db
  if (!db?.present) {
    return (
      <>
        <SectionHead title={tr('Database & backup', 'Database & backup')} />
        <Card className="p-4 md:p-5">
          <Note>
            {tr(
              'Belum ada cache database. Datanya ditulis issboard-db.timer (root, tiap menit) ke /var/cache/issboard/db.json; issboard sendiri tidak pernah menjalankan perintah di container.',
              'No database cache yet. It is written by issboard-db.timer (root, every minute) to /var/cache/issboard/db.json; issboard itself never runs commands inside containers.',
            )}
          </Note>
        </Card>
        <h2 className="mb-3 mt-8 text-lg font-semibold tracking-tight">Backup</h2>
        <BackupSetup />
        <div className="mt-8">
          <DbGuide />
        </div>
      </>
    )
  }
  const cs = db.containers || []
  const newest = newestMajor(cs)
  const listed = new Set((db.backup.pg_stacks || []).map((s) => s.container))
  const orphans = (db.backup.pg_stacks || []).filter((s) => !cs.some((c) => c.name === s.container))
  return (
    <>
      <SectionHead title="Database & backup">
        {tr(
          'Semua container Postgres yang ditemukan lewat Docker, dan backup malam yang ditulis skrip host. Data dari cache yang diperbarui tiap menit (',
          'All Postgres containers found through Docker, and the nightly backup. Data comes from a cache refreshed every minute (',
        )}
        {db.stale ? <span className="font-medium text-warn">{tr('basi', 'stale')}, {relTime(db.written_at)}</span> : relTime(db.written_at)}
        {tr('); hanya baca.', '); read-only.')}
      </SectionHead>

      <h2 className="mb-3 text-lg font-semibold tracking-tight">Backup</h2>
      {/* Belum diatur: langkah pengaturan langsung di sini. Sudah jalan: hasil dulu, pengaturan terlipat. */}
      {db.backup.off ? (
        <BackupSetup db={db} />
      ) : (
        <>
          <BackupCard db={db} />
          <InlineFold label={tr('Pengaturan backup', 'Backup settings')} className="mt-3">
            <BackupSetup db={db} />
          </InlineFold>
        </>
      )}
      {db.backup.lib_error ? <p className="mt-2 text-sm text-warn">{db.backup.lib_error}</p> : null}
      {orphans.length ? (
        <p className="mt-2 text-sm text-warn">
          {tr(
            `Daftar backup (PG_STACKS) masih memuat ${orphans.map((o) => `${o.name} → ${o.container}`).join(', ')}, padahal container-nya tidak ada. Lepas centangnya di Pengaturan backup (atau hapus dari berkas daftar skrip Anda) supaya backup malam tidak gagal.`,
            `The backup list (PG_STACKS) still contains ${orphans.map((o) => `${o.name} → ${o.container}`).join(', ')}, but those containers do not exist. Untick them in Backup settings (or remove them from your script's list file) so the nightly backup does not fail.`,
          )}
        </p>
      ) : null}

      <h2 className="mb-3 mt-8 text-lg font-semibold tracking-tight">{tr('Container Postgres', 'Postgres containers')}</h2>
      {db.error ? <p className="mb-3 text-sm text-warn">{db.error}</p> : null}
      {!cs.length ? (
        <Card className="p-4 md:p-5">
          <Note>{tr('Tidak ada container Postgres ditemukan.', 'No Postgres containers found.')}</Note>
        </Card>
      ) : (
        <div className="grid items-start gap-2 lg:grid-cols-2 lg:gap-4">
          {cs.map((c) => (
            <ContainerCard key={c.name} c={c} newest={newest} listed={listed.has(c.name)} hasList={!!db.backup.pg_stacks} />
          ))}
        </div>
      )}

      <div className="mt-8">
        <DbGuide db={db} />
      </div>
    </>
  )
}
