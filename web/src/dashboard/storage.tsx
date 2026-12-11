import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { StatusDot } from '@/components/StatusDot'
import { bytes, pct, poolShape, relTime, scrubText } from '@/lib/format'
import type { Container, Dataset, Level, Pool, SmartReport, SnapPolicySet } from '@/lib/types'
import { BigStat, Empty, Meter, SectionTitle, Spark } from './parts'

type Worst = Map<string, Level>

function CardHead({ name, level, badge }: { name: string; level: Level; badge: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-2">
      <div className="flex min-w-0 items-center gap-2">
        <StatusDot level={level} />
        <span className="truncate font-mono text-sm font-semibold">{name}</span>
      </div>
      {badge}
    </div>
  )
}

export function Pools({ pools, worst }: { pools: Pool[]; worst: Worst }) {
  return (
    <section>
      <SectionTitle>Pool ZFS</SectionTitle>
      {!pools.length ? (
        <Empty>Tidak ada pool ZFS terbaca di host ini.</Empty>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2">
          {pools.map((p) => {
            const used = pct(p.alloc_bytes, p.size_bytes)
            const online = (p.health || '').toUpperCase() === 'ONLINE'
            return (
              <Card key={p.name} className="p-5">
                <CardHead
                  name={p.name}
                  level={worst.get(p.name) || 'ok'}
                  badge={<Badge variant={online ? 'outline' : 'crit'}>{p.health || '?'}</Badge>}
                />
                <BigStat value={used} unit="% terpakai" className="mt-4" />
                <Meter value={used} level={used >= 90 ? 'crit' : used >= 80 ? 'warn' : 'ok'} identity={p.name} />
                <dl className="mt-3 grid gap-1 text-sm text-muted-foreground">
                  <dd>
                    {bytes(p.alloc_bytes)} / {bytes(p.size_bytes)} · frag {p.fragmentation_pct}%
                  </dd>
                  {/* Stripe vs mirror selalu ditulis: menentukan apakah scrub bisa
                      memperbaiki atau cuma bisa memberi tahu. */}
                  <dd className={p.mirrored ? '' : 'font-medium text-foreground'}>{poolShape(p)}</dd>
                  <dd className="break-words">Scrub: {scrubText(p.scan_line)}</dd>
                </dl>
                <Spark spec={{ k: 'pool', name: p.name }} />
              </Card>
            )
          })}
        </div>
      )}
    </section>
  )
}

export function Disks({ smart, worst }: { smart?: SmartReport; worst: Worst }) {
  const disks = smart?.disks || []
  const note = !disks.length
    ? 'Belum ada data SMART. issboard tidak pernah memanggil smartctl sendiri — datanya ditulis issboard-smart.timer.'
    : smart?.stale
      ? `Cache SMART basi (ditulis ${relTime(smart.written_at)}). issboard hanya membaca; periksa issboard-smart.timer.`
      : `Dari cache yang ditulis ${relTime(smart?.written_at)}. smartctl tidak dipanggil saat halaman dibuka, supaya disk yang tidur tetap tidur.`
  return (
    <section>
      <SectionTitle note={note}>Disk — SMART</SectionTitle>
      {disks.length ? (
        <div className="grid gap-4 sm:grid-cols-2">
          {disks.map((d) => (
            <Card key={d.device} className="p-5">
              <CardHead
                name={d.device}
                level={worst.get(d.device) || 'ok'}
                badge={
                  d.standby ? (
                    <Badge>tidur</Badge>
                  ) : (
                    <Badge variant={d.passed ? 'outline' : 'crit'}>{d.passed ? 'lolos' : 'gagal'}</Badge>
                  )
                }
              />
              {/* Disk tidur tidak melaporkan suhu: "—", bukan 0 °C yang terbaca dingin. */}
              <BigStat
                value={d.standby || !d.temperature_c ? '—' : d.temperature_c}
                unit={d.standby ? 'sedang tidur' : '°C'}
                className="mt-4"
              />
              <dl className="mt-3 grid gap-1 text-sm text-muted-foreground">
                <dd className="truncate">{d.model || 'Model tak dikenal'}</dd>
                <dd>
                  Nyala {Math.round(d.power_on_hours / 24)} hari · realloc {d.reallocated_sectors} · pending{' '}
                  {d.pending_sectors}
                </dd>
                <dd className="break-words">Self-test: {d.last_self_test || 'belum pernah selesai'}</dd>
              </dl>
              <Spark spec={{ k: 'disk', name: d.device }} />
            </Card>
          ))}
        </div>
      ) : null}
    </section>
  )
}

/* Baris daftar: nama + keterangan, lalu chip di kanan (di HP turun ke bawah). */
function ListRow({ dot, name, meta, tail }: { dot: React.ReactNode; name: string; meta: string; tail: React.ReactNode }) {
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3 gap-y-2 px-5 py-3 md:grid-cols-[auto_minmax(0,1fr)_auto] md:items-center">
      <span className="mt-1.5 md:mt-0">{dot}</span>
      <div className="min-w-0">
        <p className="truncate font-mono text-sm font-medium">{name}</p>
        <p className="truncate text-sm text-muted-foreground">{meta}</p>
      </div>
      <div className="col-start-2 flex flex-wrap gap-1.5 md:col-start-3 md:justify-end">{tail}</div>
    </li>
  )
}

export function Containers({ cs, worst }: { cs: Container[]; worst: Worst }) {
  return (
    <section>
      <SectionTitle>Container</SectionTitle>
      {!cs.length ? (
        <Empty>Tidak ada container terbaca — apakah socket Docker terjangkau?</Empty>
      ) : (
        <Card>
          <ul className="divide-y">
            {cs.map((c) => {
              const running = (c.state || '').toLowerCase() === 'running'
              return (
                <ListRow
                  key={c.name}
                  dot={<StatusDot level={worst.get(c.name) || (running ? 'ok' : 'off')} />}
                  name={c.name}
                  meta={`${c.image} · ${c.status}`}
                  tail={
                    <>
                      {c.health ? (
                        <Badge variant={c.health.toLowerCase() === 'healthy' ? 'outline' : 'crit'}>{c.health}</Badge>
                      ) : null}
                      {/* Up tapi tanpa network terlihat normal di `docker ps` — bentuk
                          kegagalan yang paling lama tidak ketahuan. */}
                      {running && !(c.networks || []).length ? <Badge variant="crit">tanpa network</Badge> : null}
                      {/* Port netral: yang menentukan bahaya hanya internal/health (titik status). */}
                      {(c.published_ports || []).map((p) => (
                        <Badge key={p} className="font-mono">
                          {p}
                        </Badge>
                      ))}
                    </>
                  }
                />
              )
            })}
          </ul>
        </Card>
      )}
    </section>
  )
}

export function Datasets({ ds, pol, worst }: { ds: Dataset[]; pol?: SnapPolicySet; worst: Worst }) {
  const punyaKebijakan = !!pol?.present
  return (
    <section>
      <SectionTitle>Dataset</SectionTitle>
      {!ds.length ? (
        <Empty>Tidak ada dataset terbaca.</Empty>
      ) : (
        <Card>
          <ul className="divide-y">
            {ds.map((d) => {
              const temuan = worst.get(d.name)
              const level: Level | 'off' = temuan || (d.snapshot_count > 0 ? 'ok' : 'off')
              const p = d.snap_policy
              // Pil kebijakan hanya muncul kalau ada berkas kebijakan untuk
              // dibandingkan; warna peringatan HANYA bila aturannya sendiri
              // menganggapnya temuan (dataset wadah memang tidak perlu snapshot).
              let kebijakan: React.ReactNode = null
              if (punyaKebijakan) {
                if (p) {
                  kebijakan = (
                    <Badge
                      title={`bagian [${p.section}]${p.template ? ` · template ${p.template}` : ''} · simpan ${p.hourly}/jam ${p.daily}/hari ${p.monthly}/bulan`}
                    >
                      {p.autosnap ? 'auto' : 'auto mati'}
                    </Badge>
                  )
                } else if (d.snap_exempt) {
                  kebijakan = <Badge title="dikecualikan lewat snapshot_exempt di config">dikecualikan</Badge>
                } else {
                  kebijakan = (
                    <Badge variant={temuan ? 'warn' : 'outline'} title={`tidak masuk bagian mana pun di ${pol?.source || 'berkas kebijakan'}`}>
                      tanpa kebijakan
                    </Badge>
                  )
                }
              }
              return (
                <ListRow
                  key={d.name}
                  dot={<StatusDot level={level} />}
                  name={d.name}
                  meta={d.mountpoint || '—'}
                  tail={
                    <>
                      <Badge>{bytes(d.used_bytes)}</Badge>
                      {kebijakan}
                      <Badge title={`${d.snapshot_count} snapshot`}>
                        {d.last_snapshot ? `snapshot ${relTime(d.last_snapshot)}` : 'belum ada snapshot'}
                      </Badge>
                    </>
                  }
                />
              )
            })}
          </ul>
        </Card>
      )}
    </section>
  )
}
