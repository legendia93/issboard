import { ChevronDown } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { StatusDot } from '@/components/StatusDot'
import { bytes, poolShape, scrubText } from '@/lib/format'
import { RANK } from '@/lib/sections'
import { findingsFor, worstLevel } from '@/lib/findings'
import type { Container, Finding, Level, Pool } from '@/lib/types'
import { useAdmin } from './ctx'
import { ActBtn, BtnRow, FindingLines, Fold, FoldBody, KV, Note, SectionHead } from './ui'

/* ---------- container ---------- */
export function SecContainers() {
  const { status } = useAdmin()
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
  const rankOf = (c: Container) => RANK[worstOf(c.name) || 'ok']
  const cs = status?.containers || []
  const jalan = cs.filter((c) => c.state === 'running').length
  const nIssues = cs.filter((c) => issues.has(c.name)).length

  // Dikelompokkan per stack compose. Stack bermasalah di atas, lalu abjad;
  // container tanpa compose dikumpulkan paling bawah.
  const stacks = new Map<string, Container[]>()
  for (const c of cs) stacks.set(c.project || '', [...(stacks.get(c.project || '') || []), c])
  const groups = [...stacks.entries()]
    .map(([name, list]) => ({
      name,
      list: [...list].sort((a, b) => rankOf(b) - rankOf(a) || a.name.localeCompare(b.name)),
    }))
    .sort((a, b) => {
      const w = (g: { list: Container[] }) => Math.max(...g.list.map(rankOf))
      return w(b) - w(a) || (a.name === '' ? 1 : b.name === '' ? -1 : a.name.localeCompare(b.name))
    })

  return (
    <>
      <SectionHead title="Container">
        Dikelompokkan per stack compose. Ketuk stack untuk membuka, ketuk container untuk aksi. Hapus hanya untuk container yang sudah berhenti;
        volume tidak ikut terhapus.
      </SectionHead>
      {!cs.length ? (
        <Card className="p-4 md:p-5">
          <Note>Tidak ada container terbaca — apakah socket Docker terjangkau?</Note>
        </Card>
      ) : (
        <>
          <p className="mb-3 text-sm text-muted-foreground">
            {groups.length} stack · {cs.length} container · {jalan} jalan · {cs.length - jalan} berhenti
            {nIssues ? <span className="font-medium text-warn"> · {nIssues} bermasalah</span> : null}
          </p>
          <div className="grid gap-2">
            {groups.map((g) => (
              <StackGroup key={g.name || '_'} name={g.name} list={g.list} issues={issues} worstOf={worstOf} />
            ))}
          </div>
        </>
      )}
    </>
  )
}

function ctrLevel(c: Container, worst?: Level): Level | 'off' {
  const state = (c.state || '').toLowerCase()
  return worst || (state === 'running' ? 'ok' : state === 'exited' || state === 'dead' ? 'off' : 'warn')
}

function StackGroup({
  name,
  list,
  issues,
  worstOf,
}: {
  name: string
  list: Container[]
  issues: Map<string, Finding[]>
  worstOf: (n: string) => Level | undefined
}) {
  const up = list.filter((c) => c.state === 'running').length
  const bad = list.filter((c) => issues.has(c.name)).length
  const worst = list.map((c) => worstOf(c.name)).reduce<Level | undefined>((w, l) => (l && (!w || RANK[l] > RANK[w]) ? l : w), undefined)
  const level: Level | 'off' = worst || (up === list.length ? 'ok' : up === 0 ? 'off' : 'warn')
  return (
    // Stack bermasalah terbuka sendiri; yang sehat cukup satu baris.
    <Fold
      level={level}
      title={name || 'Tanpa stack'}
      mono={!!name}
      open={bad > 0}
      aside={
        <>
          {bad ? <Badge variant={worst === 'crit' ? 'crit' : 'warn'}>{bad} bermasalah</Badge> : null}
          <span className="text-sm tabular-nums text-muted-foreground">
            {up}/{list.length}
            <span className="sr-only"> jalan</span>
          </span>
        </>
      }
    >
      <ul className="divide-y">
        {list.map((c) => (
          <CtrRow key={c.name} c={c} found={issues.get(c.name) || []} level={ctrLevel(c, worstOf(c.name))} />
        ))}
      </ul>
    </Fold>
  )
}

function CtrRow({ c, found, level }: { c: Container; found: Finding[]; level: Level | 'off' }) {
  const { act } = useAdmin()
  const state = (c.state || '').toLowerCase()
  const running = state === 'running' || state === 'restarting' || state === 'paused'
  const k = (op: string) => `container.${op} ${c.name}`
  const url = (op: string) => `api/v1/containers/${encodeURIComponent(c.name)}/${op}`
  const ports = c.published_ports || []
  return (
    <li>
      <details className="group/ctr">
        {/* Satu baris: titik, nama, status singkat. Temuan tetap terlihat tanpa dibuka. */}
        <summary className="flex cursor-pointer list-none gap-3 px-4 py-2.5 hover:bg-accent/50 md:px-5 [&::-webkit-details-marker]:hidden">
          <StatusDot level={level} className="mt-1.5" />
          <span className="grid min-w-0 flex-1 gap-0.5">
            <span className="flex min-w-0 items-baseline gap-2">
              <span className="min-w-0 flex-1 truncate font-mono text-sm font-medium">{c.name}</span>
              <span className="shrink-0 text-xs text-muted-foreground">{shortStatus(c)}</span>
            </span>
            <FindingLines found={found} />
          </span>
          <ChevronDown className="mt-1 size-4 shrink-0 text-muted-foreground transition-transform group-open/ctr:rotate-180" aria-hidden />
        </summary>
        <div className="grid gap-3 bg-muted/30 px-4 pb-4 pt-2 pl-[2.375rem] md:pl-[2.625rem]">
          <KV
            rows={[
              ['Image', <span className="break-all font-mono">{c.image}</span>],
              ['Status', c.status || state],
              ...(ports.length ? [['Port terbuka', <span className="font-mono">{ports.join(' ')}</span>] as [string, React.ReactNode]] : []),
              ...(c.networks?.length ? [['Network', <span className="font-mono">{c.networks.join(', ')}</span>] as [string, React.ReactNode]] : []),
              ...found.filter((f) => f.detail).map((f) => [f.title, f.detail] as [string, React.ReactNode]),
            ]}
          />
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
        </div>
      </details>
    </li>
  )
}

/* "Up 6 days (healthy)" → "Up 6 days"; "Exited (1) 3 hours ago" → "Exited (1)".
   Rinciannya tetap ada saat baris dibuka. */
function shortStatus(c: Container) {
  const s = c.status || c.state || ''
  const m = /^Exited \(\d+\)/.exec(s)
  if (m) return m[0]
  return s.replace(/\s*\((healthy|unhealthy|health: starting)\)$/, '')
}

/* ---------- pool & scrub ---------- */
function scrubState(line?: string) {
  const s = (line || '').toLowerCase()
  if (s.includes('paused')) return 'paused'
  if (s.includes('in progress') && s.includes('scrub')) return 'running'
  return 'idle'
}

function PoolCard({ p }: { p: Pool }) {
  const { act, status } = useAdmin()
  const st = scrubState(p.scan_line)
  const k = (op: string) => `scrub.${op} ${p.name}`
  const url = (op: string) => `api/v1/pools/${encodeURIComponent(p.name)}/scrub/${op}`
  const online = (p.health || '').toUpperCase() === 'ONLINE'
  const found = findingsFor(status?.findings, 'pool.', p.name)
  return (
    <Fold
      level={worstLevel(found) || 'ok'}
      title={p.name}
      mono
      open={found.length > 0}
      sub={<FindingLines found={found} />}
      aside={
        <>
          <span className="text-sm tabular-nums text-muted-foreground">
            {p.size_bytes ? Math.round((p.alloc_bytes / p.size_bytes) * 100) + '%' : ''}
          </span>
          <Badge variant={online ? 'outline' : 'crit'}>{p.health || '?'}</Badge>
        </>
      }
    >
      <FoldBody>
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
              {st === 'paused' ? <ActBtn root label="Hentikan scrub" k={k('stop')} onClick={() => act(k('stop'), url('stop'), null)} /> : null}
            </>
          )}
        </BtnRow>
      </FoldBody>
    </Fold>
  )
}

export function SecPools() {
  const { status } = useAdmin()
  const pools = status?.pools || []
  return (
    <>
      <SectionHead title="Pool & scrub">
        Scrub membaca seluruh data dan memverifikasi checksum. Pool tanpa redundansi hanya bisa melaporkan kerusakan, tidak memperbaikinya.
      </SectionHead>
      {!pools.length ? (
        <Card className="p-4 md:p-5">
          <Note>Tidak ada pool ZFS.</Note>
        </Card>
      ) : (
        <div className="grid items-start gap-2 lg:grid-cols-2 lg:gap-4">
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
        Tes membangunkan disk yang sedang tidur. Hasilnya baru terlihat setelah tes selesai dan cache SMART diperbarui: ±2 menit untuk tes singkat,
        berjam-jam untuk tes panjang.
      </SectionHead>
      <div className="mb-4">
        <ActBtn root label="Segarkan cache SMART" k="smart.refresh" onClick={() => act('smart.refresh', 'api/v1/smart/refresh', null)} />
      </div>
      {!disks.length ? (
        <Card className="p-4 md:p-5">
          <Note>Belum ada disk di cache SMART.</Note>
        </Card>
      ) : (
        <div className="grid items-start gap-2 lg:grid-cols-2 lg:gap-4">
          {disks.map((d) => {
            const k = (op: string) => `smart.${op} ${d.device}`
            const go = (op: string, c?: Parameters<typeof act>[3]) => act(k(op), `api/v1/smart/${op}`, { device: d.device }, c)
            const bangun = d.standby ? 'Disk ini SEDANG TIDUR dan akan dibangunkan. ' : 'Disk yang tidur akan dibangunkan. '
            const found = findingsFor(status?.findings, 'smart.', d.device)
            return (
              <Fold
                key={d.device}
                level={worstLevel(found) || (d.standby ? 'off' : 'ok')}
                title={d.device}
                mono
                open={found.length > 0}
                sub={
                  <>
                    <span className="truncate text-xs text-muted-foreground">{d.model || '—'}</span>
                    <FindingLines found={found} />
                  </>
                }
                aside={
                  <>
                    {!d.standby && d.temperature_c ? <span className="text-sm tabular-nums text-muted-foreground">{d.temperature_c}°</span> : null}
                    {d.standby ? <Badge>tidur</Badge> : <Badge variant={d.passed ? 'outline' : 'crit'}>{d.passed ? 'lolos' : 'gagal'}</Badge>}
                  </>
                }
              >
                <FoldBody>
                  <KV
                    rows={[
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
                </FoldBody>
              </Fold>
            )
          })}
        </div>
      )}
    </>
  )
}
