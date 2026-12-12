import { Badge } from '@/components/ui/badge'
import { Code, Guide, Have, More, Step } from './guide'
import { Card } from '@/components/ui/card'
import { StatusDot } from '@/components/StatusDot'
import { connPct, major, newestMajor, totalBytes, usable } from '@/dashboard/db'
import { bytes, cn, relTime } from '@/lib/format'
import type { DBReport, NameCount, PGContainer } from '@/lib/types'
import { useAdmin } from './ctx'
import { Fold, FoldBody, InlineFold, KV, Note, SectionHead } from './ui'

/* Kelola → Database & backup (9C). Hanya baca: tidak ada tombol yang
   menyentuh Postgres atau skrip backup. Rincian di sini menggantikan halaman
   Backup & DB di panel master app (dihapus setelah ini terpasang). */

const DB_SHOWN = 8

const at = (iso: string) =>
  new Date(iso).toLocaleString('id-ID', {
    day: 'numeric',
    month: 'short',
    hour: '2-digit',
    minute: '2-digit',
  })

function counts(xs: NameCount[] | undefined, empty = 'tidak ada koneksi') {
  if (!xs?.length) return <span className="text-muted-foreground">{empty}</span>
  return xs.map((x) => `${x.name || '(tanpa db)'} ${x.n}`).join(' · ')
}

function dur(s: number) {
  if (!s) return '—'
  if (s < 60) return `${s} dtk`
  if (s < 3600) return `${Math.round(s / 60)} mnt`
  return `${Math.round(s / 3600)} jam`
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
          <span className="text-sm font-medium text-crit">tidak jalan</span>
        ) : hasList && !listed ? (
          <span className="text-sm font-medium text-crit">tanpa backup</span>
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
          <p className="text-sm text-crit">{c.running ? c.error : `container berstatus "${c.state}"`}</p>
        ) : (
          <>
            <KV
              rows={[
                ['Image', <span className="break-all font-mono text-xs">{c.image}</span>],
                ['Compose', c.project || '—'],
                [
                  'Koneksi',
                  <span>
                    <span className={cn('font-medium tabular-nums', p >= 90 ? 'text-crit' : p >= 70 && 'text-warn')}>
                      {c.connections}/{usable(c)}
                    </span>{' '}
                    <span className="text-muted-foreground">
                      ({p}% · max_connections {c.max_connections}, {c.reserved} cadangan superuser)
                    </span>
                  </span>,
                ],
                ['Per database', counts(c.by_db)],
                ['Per role', counts(c.by_role)],
                ['Query terlama', dur(c.longest_query_s)],
                ['Transaksi idle', dur(c.longest_idle_tx_s)],
                ...(behind
                  ? ([['Catatan', <span className="text-warn">versi mayor tertinggal dari PG {newest} di container lain</span>]] as [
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
                  label={<span className="font-normal text-muted-foreground">{dbs.length - DB_SHOWN} database lainnya</span>}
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
        <p className="text-sm">Pemeriksaan backup mati — lokasi status backup belum diatur.</p>
        <Note>Ikuti langkah 2 dan 3 di panduan di atas untuk menyalakannya.</Note>
      </Card>
    )
  }
  if (b.error || !run) {
    return (
      <Card className="p-4 md:p-5">
        <p className="text-sm text-crit">{b.error || 'Backup belum pernah tercatat.'}</p>
        <Note>Sumber: {b.source}</Note>
      </Card>
    )
  }
  return (
    <Card className="grid gap-5 p-4 md:p-5">
      <div className="flex flex-wrap items-center gap-2">
        <StatusDot level={run.ok ? 'ok' : 'crit'} />
        <h2 className="text-base font-semibold">Malam {run.date}</h2>
        <Badge variant={run.ok ? 'outline' : 'crit'}>{run.ok ? 'berhasil' : 'gagal'}</Badge>
        <span className="text-sm text-muted-foreground">
          selesai {at(run.finishedAt)} ({relTime(run.finishedAt)})
        </span>
      </div>

      <div className="overflow-x-auto">
        <table className="w-full text-sm">
          <thead className="text-left text-xs text-muted-foreground">
            <tr>
              <th className="py-1 pr-3 font-medium">Stack</th>
              <th className="px-3 font-medium">Database</th>
              <th className="px-3 text-right font-medium">Ukuran</th>
              <th className="px-3 text-right font-medium">Baris</th>
              <th className="pl-3 font-medium">Catatan</th>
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
                <td className="px-3 text-right tabular-nums">{s.rows ? s.rows.toLocaleString('id-ID') : '—'}</td>
                <td className={cn('pl-3 text-muted-foreground', !s.ok && 'text-crit')}>{s.message}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <KV
        rows={[
          [
            'Luar mesin',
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
                    {repo?.bytes ? ` · ${bytes(repo.bytes)} / ${bytes(repo.quotaBytes)}` : ''}
                  </Badge>
                )
              })}
            </span>,
          ],
          [
            'Uji pulih',
            !rt ? (
              <span className="text-warn">belum pernah dijalankan</span>
            ) : (
              <div className="grid gap-1">
                <span>
                  <span className={rt.ok ? '' : 'font-medium text-crit'}>{rt.ok ? 'lolos' : 'GAGAL'}</span> · {at(rt.at)} ({relTime(rt.at)}) · dari{' '}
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
          ['Sumber', <span className="break-all font-mono text-xs">{b.source}</span>],
        ]}
      />

      {st?.history?.length ? (
        <InlineFold label={`Riwayat ${st.history.length} malam`}>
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

/* Panduan: apa yang dideteksi otomatis, dan apa yang harus diisi supaya
   pemeriksaan backup jalan. Tiap langkah menunjukkan keadaan host ini. */
function DbGuide({ db }: { db?: DBReport }) {
  const cs = db?.containers || []
  const off = !db || !!db.backup.off
  return (
    <Guide
      title="Panduan: supaya Database & backup terisi"
      intro="issboard tidak membuat backup dan tidak memegang kata sandi database. Ia membaca dua hal: container Postgres lewat Docker (otomatis), dan berkas status yang ditulis skrip backup Anda (harus diatur)."
    >
      <Step n={1} title="Container Postgres — otomatis" done={cs.length > 0}>
        <p>
          Tiap menit <code>issboard-db.timer</code> (root) mencari container yang nama image-nya mengandung <code>postgres</code>, lalu menjalankan satu kueri
          baca-saja di dalamnya: <code>docker exec … psql -U $POSTGRES_USER -d postgres</code>, batas 2 detik. Tidak perlu kata sandi — kueri lewat socket
          lokal di dalam container.
        </p>
        <Have ok={cs.length > 0}>
          {cs.length > 0 ? `${cs.length} container Postgres ditemukan di host ini.` : 'Belum ada container Postgres yang ditemukan.'}
        </Have>
        <More label="Image lain (PostGIS, Timescale) atau container yang mau dikecualikan">
          <div className="grid gap-2">
            <p>
              Atur lewat label. <code>"true"</code> untuk image yang namanya tidak mengandung <code>postgres</code>; <code>"false"</code> untuk yang tidak perlu
              dipantau — misalnya database dev yang memang sering dimatikan, supaya tidak muncul sebagai "Postgres mati".
            </p>
            <Code label="compose.yaml">{`services:
  db:
    image: postgis/postgis:17-3.5
    labels:
      issboard.postgres: "true"    # atau "false" untuk mengecualikan`}</Code>
            <p>
              Lalu <code>docker compose up -d</code>. Label hanya terbaca setelah container dibuat ulang.
            </p>
          </div>
        </More>
      </Step>

      <Step n={2} title="Skrip backup Anda menulis berkas status" done={off ? undefined : !db?.backup.error}>
        <p>
          Setiap selesai backup, skrip menulis satu berkas JSON. Bentuk minimal yang dibaca issboard (kolom lain diabaikan; waktu dalam RFC 3339):
        </p>
        <Code label="contoh: /srv/backup/status.json">{STATUS_EXAMPLE}</Code>
        <More label="Aturan yang dinilai dari berkas ini">
          <ul className="grid list-disc gap-1 pl-5">
            <li>
              <code>lastRun.finishedAt</code> lebih dari 26 jam lalu → <b className="text-crit">kritis</b> (backup basi)
            </li>
            <li>
              <code>lastRun.ok: false</code> → <b className="text-crit">kritis</b>; stack yang gagal disebut dari <code>stacks[].ok</code> +{' '}
              <code>message</code>
            </li>
            <li>
              <code>targets[].state</code>: <code>ok</code> aman, <code>skip</code> → perhatian, lainnya → kritis (kirim ke luar mesin gagal)
            </li>
            <li>
              <code>restoreTest</code> tidak ada → perhatian; <code>ok: false</code> → kritis; lebih dari 40 hari → perhatian
            </li>
            <li>
              opsional <code>repos[]</code> dengan <code>bytes</code> dan <code>quotaBytes</code>: ≥80% perhatian, ≥95% kritis
            </li>
          </ul>
        </More>
      </Step>

      <Step n={3} title="Beri tahu issboard lokasi berkasnya" done={!off}>
        <p>Satu-satunya pengaturan, sebagai root di server:</p>
        <Code>{`sudo tee /etc/issboard/db.env >/dev/null <<'EOF'
ISSBOARD_BACKUP_STATUS=/srv/backup/status.json
EOF
sudo systemctl start issboard-db.service`}</Code>
        <Have ok={!off}>
          {off ? (
            'Belum diatur — pemeriksaan backup mati, kartu Backup tidak tampil di dashboard.'
          ) : (
            <>
              Diatur: <code>{db?.backup.source}</code>
              {db?.backup.error ? <span className="text-crit"> — {db.backup.error}</span> : null}
            </>
          )}
        </Have>
      </Step>

      <Step n={4} title="Opsional: cakupan — container mana yang dibackup" done={db?.backup.pg_stacks ? true : undefined}>
        <p>
          Kalau skrip backup Anda punya daftar stack dalam berkas shell, issboard bisa menandai container Postgres yang <b>tidak</b> ikut dibackup. Berkasnya
          hanya dibaca, tidak pernah dijalankan.
        </p>
        <Code label="contoh: /srv/backup/backup-lib.sh">{`PG_STACKS=(
  "app:app-db:postgres"       # nama:container:superuser
  "billing:billing-db:postgres"
)`}</Code>
        <Code>{`echo 'ISSBOARD_BACKUP_LIB=/srv/backup/backup-lib.sh' | sudo tee -a /etc/issboard/db.env
sudo systemctl start issboard-db.service`}</Code>
        <Have ok={!!db?.backup.pg_stacks}>
          {db?.backup.pg_stacks ? `${db.backup.pg_stacks.length} stack di daftar backup.` : 'Belum diatur — aturan "Postgres tanpa backup" diam.'}
        </Have>
      </Step>
    </Guide>
  )
}

export function SecDB() {
  const { status } = useAdmin()
  const db = status?.db
  if (!db?.present) {
    return (
      <>
        <SectionHead title="Database & backup" />
        <Card className="p-4 md:p-5">
          <Note>
            Belum ada cache database. Datanya ditulis issboard-db.timer (root, tiap menit) ke /var/cache/issboard/db.json; issboard sendiri tidak
            pernah menjalankan perintah di container.
          </Note>
        </Card>
        <div className="mt-5">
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
        Semua container Postgres yang ditemukan lewat Docker, dan backup malam yang ditulis skrip host. Data dari cache yang diperbarui tiap menit (
        {db.stale ? <span className="font-medium text-warn">basi, {relTime(db.written_at)}</span> : relTime(db.written_at)}
        ); hanya baca.
      </SectionHead>

      {/* Belum lengkap diatur: panduan di depan. Sudah jalan: di belakang, sebagai rujukan. */}
      {db.backup.off ? (
        <div className="mb-6">
          <DbGuide db={db} />
        </div>
      ) : null}

      <h2 className="mb-3 text-lg font-semibold tracking-tight">Backup</h2>
      <BackupCard db={db} />
      {db.backup.lib_error ? <p className="mt-2 text-sm text-warn">{db.backup.lib_error}</p> : null}
      {orphans.length ? (
        <p className="mt-2 text-sm text-warn">
          Daftar backup (PG_STACKS) masih memuat {orphans.map((o) => `${o.name} → ${o.container}`).join(', ')}, padahal container-nya tidak ada. Hapus
          dari backup-lib.sh di host supaya backup malam tidak gagal.
        </p>
      ) : null}

      <h2 className="mb-3 mt-8 text-lg font-semibold tracking-tight">Container Postgres</h2>
      {db.error ? <p className="mb-3 text-sm text-warn">{db.error}</p> : null}
      {!cs.length ? (
        <Card className="p-4 md:p-5">
          <Note>Tidak ada container Postgres ditemukan.</Note>
        </Card>
      ) : (
        <div className="grid items-start gap-2 lg:grid-cols-2 lg:gap-4">
          {cs.map((c) => (
            <ContainerCard key={c.name} c={c} newest={newest} listed={listed.has(c.name)} hasList={!!db.backup.pg_stacks} />
          ))}
        </div>
      )}

      {!db.backup.off ? (
        <InlineFold label="Panduan pengaturan" className="mt-8">
          <DbGuide db={db} />
        </InlineFold>
      ) : null}
    </>
  )
}
