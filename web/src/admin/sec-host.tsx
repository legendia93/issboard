import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { StatusDot } from '@/components/StatusDot'
import { bytes, cn, poolShape, scrubText } from '@/lib/format'
import { RANK } from '@/lib/sections'
import type { Finding, Level, Pool } from '@/lib/types'
import { useAdmin } from './ctx'
import { ActBtn, BtnRow, KV, Note, SectionHead } from './ui'

/* ---------- container ---------- */
export function SecContainers() {
  const { status, act } = useAdmin()
  // Temuan container (ctr.*) per nama: titik ikut tingkat temuan terburuk,
  // dan judul temuannya ditulis di baris itu — "Up 6 days" yang abu-abu
  // padahal tanpa network adalah persis kegagalan yang ingin ditangkap.
  const issues = new Map<string, Finding[]>()
  for (const f of status?.findings || []) {
    if (!f.key.startsWith('ctr.') || !f.subject) continue
    issues.set(f.subject, [...(issues.get(f.subject) || []), f])
  }
  const worstOf = (name: string): Level | undefined =>
    (issues.get(name) || []).reduce<Level | undefined>((w, f) => (!w || RANK[f.level] > RANK[w] ? f.level : w), undefined)
  // Yang bermasalah di atas; sisanya tetap urutan Docker.
  const cs = [...(status?.containers || [])].sort((a, b) => RANK[worstOf(b.name) || 'ok'] - RANK[worstOf(a.name) || 'ok'])
  const jalan = cs.filter((c) => c.state === 'running').length
  const nIssues = cs.filter((c) => issues.has(c.name)).length
  return (
    <>
      <SectionHead title="Container">
        Lewat socket Docker. Hapus hanya untuk container yang sudah berhenti; volume tidak ikut terhapus.
      </SectionHead>
      {!cs.length ? (
        <Card className="p-5">
          <Note>Tidak ada container terbaca — apakah socket Docker terjangkau?</Note>
        </Card>
      ) : (
        <>
          <p className="mb-3 text-sm text-muted-foreground">
            {cs.length} container · {jalan} jalan · {cs.length - jalan} berhenti
            {nIssues ? <span className="font-medium text-warn"> · {nIssues} bermasalah</span> : null}
          </p>
          <Card>
            <ul className="divide-y">
              {cs.map((c) => {
                const state = (c.state || '').toLowerCase()
                const running = state === 'running' || state === 'restarting' || state === 'paused'
                const k = (op: string) => `container.${op} ${c.name}`
                const url = (op: string) => `api/v1/containers/${encodeURIComponent(c.name)}/${op}`
                const found = issues.get(c.name) || []
                const level = worstOf(c.name) || (state === 'running' ? 'ok' : state === 'exited' || state === 'dead' ? 'off' : 'warn')
                return (
                  <li key={c.name} className="grid gap-3 px-5 py-4 md:grid-cols-[minmax(0,1fr)_auto] md:items-center">
                    <div className="flex min-w-0 gap-3">
                      <StatusDot level={level} className="mt-1.5" />
                      <div className="min-w-0">
                        <p className="truncate font-mono text-sm font-semibold">{c.name}</p>
                        <p className="truncate font-mono text-sm text-muted-foreground">{c.image}</p>
                        <p className="text-sm text-muted-foreground">
                          {c.status || state}
                          {(c.published_ports || []).length ? ` · ${(c.published_ports || []).join(' ')}` : ''}
                        </p>
                        {found.map((f) => (
                          <p key={f.key} className={cn('text-sm font-medium', f.level === 'crit' ? 'text-crit' : 'text-warn')} title={f.detail}>
                            {f.title}
                          </p>
                        ))}
                      </div>
                    </div>
                    <BtnRow>
                      {running ? (
                        <>
                          <ActBtn
                            label="Restart"
                            k={k('restart')}
                            onClick={() =>
                              act(k('restart'), url('restart'), null, {
                                title: `Restart ${c.name}?`,
                                text: 'Container dihentikan (tunggu sampai 10 detik) lalu dinyalakan lagi. Layanan di dalamnya putus sebentar.',
                                okLabel: 'Restart container',
                              })
                            }
                          />
                          <ActBtn
                            label="Hentikan"
                            k={k('stop')}
                            onClick={() =>
                              act(k('stop'), url('stop'), null, {
                                title: `Hentikan ${c.name}?`,
                                text: 'Layanan di dalamnya berhenti sampai dinyalakan lagi. Kebijakan restart Docker tidak akan menyalakannya sendiri.',
                                okLabel: 'Hentikan container',
                              })
                            }
                          />
                        </>
                      ) : (
                        <>
                          <ActBtn label="Nyalakan" k={k('start')} onClick={() => act(k('start'), url('start'), null)} />
                          <ActBtn
                            label="Hapus"
                            danger
                            k={k('remove')}
                            onClick={() =>
                              act(k('remove'), url('remove'), null, {
                                title: `Hapus ${c.name}?`,
                                text:
                                  `Container ${c.name} (${c.image}) dihapus. Volume dan image TIDAK ikut dihapus, tapi apa pun yang ditulis di dalam container di luar volume hilang, dan tidak ada undo. ` +
                                  'Kalau dibuat lewat compose, `docker compose up -d` akan membuatnya lagi.',
                                typeName: c.name,
                                okLabel: 'Hapus container',
                                danger: true,
                              })
                            }
                          />
                        </>
                      )}
                    </BtnRow>
                  </li>
                )
              })}
            </ul>
          </Card>
        </>
      )}
    </>
  )
}

/* ---------- pool & scrub ---------- */
function scrubState(line?: string) {
  const s = (line || '').toLowerCase()
  if (s.includes('paused')) return 'paused'
  if (s.includes('in progress') && s.includes('scrub')) return 'running'
  return 'idle'
}

function PoolCard({ p }: { p: Pool }) {
  const { act } = useAdmin()
  const st = scrubState(p.scan_line)
  const k = (op: string) => `scrub.${op} ${p.name}`
  const url = (op: string) => `api/v1/pools/${encodeURIComponent(p.name)}/scrub/${op}`
  const online = (p.health || '').toUpperCase() === 'ONLINE'
  return (
    <Card className="grid gap-4 p-5">
      <div className="flex items-center justify-between gap-2">
        <h2 className="truncate font-mono text-base font-semibold">{p.name}</h2>
        <Badge variant={online ? 'outline' : 'crit'}>{p.health || '?'}</Badge>
      </div>
      <KV
        rows={[
          ['Terpakai', `${bytes(p.alloc_bytes)} / ${bytes(p.size_bytes)}`],
          ['Bentuk', poolShape(p)],
          ['Error', `baca ${p.read_errors} · tulis ${p.write_errors} · checksum ${p.cksum_errors}`],
          ['Scrub', scrubText(p.scan_line)],
        ]}
      />
      <BtnRow>
        {st === 'running' ? (
          <>
            <ActBtn root label="Jeda scrub" k={k('pause')} onClick={() => act(k('pause'), url('pause'), null)} />
            <ActBtn
              root
              label="Hentikan scrub"
              k={k('stop')}
              onClick={() =>
                act(k('stop'), url('stop'), null, {
                  title: `Hentikan scrub ${p.name}?`,
                  text: 'Scrub yang dihentikan TIDAK bisa dilanjutkan — mulai lagi berarti dari awal. Pakai "Jeda scrub" kalau hanya ingin menunda.',
                  okLabel: 'Hentikan scrub',
                })
              }
            />
          </>
        ) : (
          <>
            <ActBtn
              root
              label={st === 'paused' ? 'Lanjutkan scrub' : 'Mulai scrub'}
              k={k('start')}
              onClick={() =>
                act(
                  k('start'),
                  url('start'),
                  null,
                  st === 'paused'
                    ? undefined
                    : {
                        title: `Scrub ${p.name}?`,
                        text:
                          `Scrub membaca seluruh ${bytes(p.alloc_bytes)} data di pool ini dan memverifikasi checksum-nya. Bisa berjam-jam dan membebani disk selama berjalan. ` +
                          (p.mirrored
                            ? 'Pool ini redundan: blok yang rusak akan diperbaiki.'
                            : 'Pool ini TIDAK redundan: scrub hanya bisa melaporkan kerusakan, tidak memperbaikinya.'),
                        okLabel: 'Mulai scrub',
                      },
                )
              }
            />
            {st === 'paused' ? (
              <ActBtn root label="Hentikan scrub" k={k('stop')} onClick={() => act(k('stop'), url('stop'), null)} />
            ) : null}
          </>
        )}
      </BtnRow>
    </Card>
  )
}

export function SecPools() {
  const { status } = useAdmin()
  const pools = status?.pools || []
  return (
    <>
      <SectionHead title="Pool & scrub">
        Scrub membaca seluruh data dan memverifikasi checksum. Pool tanpa redundansi hanya bisa melaporkan kerusakan, tidak
        memperbaikinya.
      </SectionHead>
      {!pools.length ? (
        <Card className="p-5">
          <Note>Tidak ada pool ZFS.</Note>
        </Card>
      ) : (
        <div className="grid gap-4 lg:grid-cols-2">
          {pools.map((p) => (
            <PoolCard key={p.name} p={p} />
          ))}
        </div>
      )}
    </>
  )
}

/* ---------- disk SMART ---------- */
export function SecDisks() {
  const { status, act } = useAdmin()
  const disks = status?.smart?.disks || []
  return (
    <>
      <SectionHead title="Disk — SMART self-test">
        Tes membangunkan disk yang sedang tidur. Hasilnya baru terlihat setelah tes selesai dan cache SMART diperbarui: ±2
        menit untuk tes singkat, berjam-jam untuk tes panjang.
      </SectionHead>
      <div className="mb-4">
        <ActBtn
          root
          label="Segarkan cache SMART"
          k="smart.refresh"
          onClick={() => act('smart.refresh', 'api/v1/smart/refresh', null)}
        />
      </div>
      {!disks.length ? (
        <Card className="p-5">
          <Note>Belum ada disk di cache SMART.</Note>
        </Card>
      ) : (
        <div className="grid gap-4 lg:grid-cols-2">
          {disks.map((d) => {
            const k = (op: string) => `smart.${op} ${d.device}`
            const go = (op: string, c?: Parameters<typeof act>[3]) => act(k(op), `api/v1/smart/${op}`, { device: d.device }, c)
            const bangun = d.standby ? 'Disk ini SEDANG TIDUR dan akan dibangunkan. ' : 'Disk yang tidur akan dibangunkan. '
            return (
              <Card key={d.device} className="grid gap-4 p-5">
                <div className="flex items-center justify-between gap-2">
                  <h2 className="truncate font-mono text-base font-semibold">{d.device}</h2>
                  {d.standby ? (
                    <Badge>tidur</Badge>
                  ) : (
                    <Badge variant={d.passed ? 'outline' : 'crit'}>{d.passed ? 'lolos' : 'gagal'}</Badge>
                  )}
                </div>
                <KV
                  rows={[
                    ['Model', d.model || '—'],
                    ['Suhu', d.standby || !d.temperature_c ? '—' : `${d.temperature_c} °C`],
                    ['Realloc', `${d.reallocated_sectors} · pending ${d.pending_sectors}`],
                    ['Self-test', d.last_self_test || 'belum pernah selesai'],
                  ]}
                />
                <BtnRow>
                  <ActBtn
                    root
                    label="Tes singkat"
                    k={k('short')}
                    onClick={() =>
                      go('short', {
                        title: `Tes singkat ${d.device}?`,
                        text: bangun + 'Tes singkat butuh sekitar 2 menit dan berjalan di dalam disk; disk tetap bisa dipakai.',
                        okLabel: 'Mulai tes singkat',
                      })
                    }
                  />
                  <ActBtn
                    root
                    label="Tes panjang"
                    k={k('long')}
                    onClick={() =>
                      go('long', {
                        title: `Tes panjang ${d.device}?`,
                        text:
                          bangun +
                          'Tes panjang membaca seluruh permukaan disk — berjam-jam, dan disk tidak akan tidur selama itu. Kinerja disk turun selama tes berjalan.',
                        okLabel: 'Mulai tes panjang',
                      })
                    }
                  />
                  <ActBtn root label="Batalkan tes" k={k('abort')} onClick={() => go('abort')} />
                </BtnRow>
              </Card>
            )
          })}
        </div>
      )}
    </>
  )
}
