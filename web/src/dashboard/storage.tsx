import { ChevronRight } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { StatusDot } from '@/components/StatusDot'
import { bytes, cn, pct, relTime, scrubText } from '@/lib/format'
import { fsPct, type Comp, type Dataset, type Filesystem, type Level, type Pool, type SmartReport } from '@/lib/types'
import { Meter, Spark, Tile } from './parts'

type Worst = Map<string, Level>

/* Baris yang sehat dibiarkan polos (titik redup); hanya yang bermasalah
   menyala, supaya mata langsung jatuh ke sana. */
const dot = (w: Worst, name: string, fallback: Level | 'off' = 'ok') => <StatusDot level={w.get(name) || fallback} />

function shape(p: Pool): { text: string; loud: boolean } {
  if (p.mirrored) return { text: 'redundan', loud: false }
  return p.devices && p.devices.length > 1 ? { text: 'STRIPE', loud: true } : { text: 'disk tunggal', loud: false }
}

// "repaired 0B in 01:28:23 with 0 errors on Sat Nov 14 03:52:06 2026" → "14 Nov · 0 galat"
function scrubShort(line?: string): string {
  const t = scrubText(line)
  const m = t.match(/with (\d+) errors on\s+\w+\s+(\w+)\s+(\d+)/)
  if (m) return `scrub ${m[3]} ${m[2]} · ${m[1]} galat`
  if (/in progress/.test(t)) return 'scrub berjalan'
  return 'scrub ' + t
}

export function PoolTile({
  pools,
  ds,
  dsIssues,
  worst,
  className,
}: {
  pools: Pool[]
  ds: Dataset[]
  dsIssues: number
  worst: Worst
  className?: string
}) {
  const withSnap = ds.filter((d) => d.snapshot_count > 0).length
  return (
    <Tile
      title="Pool ZFS"
      className={className}
      bodyClassName="flex flex-col"
      aside={
        <a href="admin.html#pool" className="inline-flex items-center gap-0.5 hover:text-foreground">
          Kelola <ChevronRight className="size-3.5" aria-hidden />
        </a>
      }
    >
      {!pools.length ? (
        <p className="px-4 py-4 text-sm text-muted-foreground">Tidak ada pool ZFS terbaca di host ini.</p>
      ) : (
        <ul className="divide-y">
          {pools.map((p) => {
            const used = pct(p.alloc_bytes, p.size_bytes)
            const online = (p.health || '').toUpperCase() === 'ONLINE'
            const sh = shape(p)
            return (
              <li key={p.name} className="px-4 py-2 sm:py-3">
                <div className="flex items-center gap-2">
                  {dot(worst, p.name)}
                  <span className="min-w-0 truncate font-mono text-sm font-semibold">{p.name}</span>
                  {!online ? <Badge variant="crit">{p.health || '?'}</Badge> : null}
                  {/* Stripe vs mirror selalu ditulis: menentukan apakah scrub bisa
                      memperbaiki atau cuma bisa memberi tahu. */}
                  <Badge
                    variant={sh.loud ? 'warn' : 'outline'}
                    title={sh.loud ? 'tanpa redundansi' : undefined}
                    className={sh.loud ? undefined : 'max-sm:hidden'}
                  >
                    {sh.text}
                  </Badge>
                  {/* HP: bar sebaris dengan nama, supaya satu pool = satu baris. */}
                  <div className="min-w-8 flex-1 sm:hidden [&>div]:mt-0">
                    <Meter value={used} level={used >= 90 ? 'crit' : used >= 80 ? 'warn' : 'ok'} identity={p.name} />
                  </div>
                  <span className="ml-auto text-lg font-semibold tabular-nums">
                    {used}
                    <span className="text-xs font-normal text-muted-foreground"> %</span>
                  </span>
                </div>
                <div className="max-sm:hidden">
                  <Meter value={used} level={used >= 90 ? 'crit' : used >= 80 ? 'warn' : 'ok'} identity={p.name} />
                </div>
                <div className="mt-1.5 flex items-center gap-3 text-xs text-muted-foreground max-sm:hidden">
                  <span className="min-w-0 truncate" title={scrubText(p.scan_line)}>
                    {bytes(p.alloc_bytes)} / {bytes(p.size_bytes)} · frag {p.fragmentation_pct}% · {scrubShort(p.scan_line)}
                  </span>
                  <Spark spec={{ k: 'pool', name: p.name }} className="mt-0 ml-auto h-5 w-20 shrink-0 max-sm:hidden" />
                </div>
              </li>
            )
          })}
        </ul>
      )}
      {/* Rekap dataset: rinciannya di Kelola → Dataset; yang bermasalah
          sudah muncul di ubin Status host. */}
      <a
        href="admin.html#dataset"
        className="mt-auto flex items-center gap-2 border-t px-4 py-2 text-sm hover:bg-accent/50 sm:py-2.5"
      >
        <StatusDot level={dsIssues ? 'warn' : 'ok'} />
        <span className="font-medium">Dataset</span>
        <span className="min-w-0 truncate text-muted-foreground">
          {ds.length}
          <span className="max-sm:hidden"> · {withSnap} punya snapshot</span>
          {dsIssues ? <span className="font-medium text-warn"> · {dsIssues} bermasalah</span> : null}
        </span>
        <ChevronRight className="ml-auto size-4 shrink-0 text-muted-foreground" aria-hidden />
      </a>
    </Tile>
  )
}

export function DiskTile({ smart, worst, hot, className }: { smart?: SmartReport; worst: Worst; hot: Set<string>; className?: string }) {
  const disks = smart?.disks || []
  const note = !disks.length
    ? 'belum ada cache'
    : smart?.stale
      ? `cache basi · ${relTime(smart.written_at)}`
      : `cache ${relTime(smart?.written_at)}`
  const help = !disks.length
    ? 'Belum ada data SMART. issboard tidak pernah memanggil smartctl sendiri — datanya ditulis issboard-smart.timer.'
    : 'smartctl tidak dipanggil saat halaman dibuka, supaya disk yang tidur tetap tidur. Data dibaca dari cache yang ditulis issboard-smart.timer.'
  return (
    <Tile
      title="Disk SMART"
      className={className}
      aside={
        <span title={help} className={cn(smart?.stale && 'font-medium text-warn')}>
          {note}
        </span>
      }
    >
      {!disks.length ? (
        <p className="px-4 py-4 text-sm text-muted-foreground">{help}</p>
      ) : (
        <table className="w-full text-sm">
          <thead className="sr-only">
            <tr>
              <th>Disk</th>
              <th>Suhu</th>
              <th>Model</th>
              <th>Umur</th>
              <th>Sektor</th>
              <th>Grafik suhu</th>
            </tr>
          </thead>
          <tbody className="divide-y">
            {disks.map((d) => {
              const w = worst.get(d.device)
              const bad = d.reallocated_sectors > 0 || d.pending_sectors > 0
              return (
                <tr key={d.device} className="h-8 sm:h-11">
                  <td className="py-1 pl-4 pr-2 sm:py-1.5">
                    <span className="flex items-center gap-2">
                      {dot(worst, d.device, d.standby ? 'off' : 'ok')}
                      <a href="admin.html#disk" className="font-mono font-medium hover:underline">
                        {d.device.replace(/^\/dev\//, '')}
                      </a>
                    </span>
                  </td>
                  {/* Disk tidur tidak melaporkan suhu: "—", bukan 0 °C yang terbaca dingin. */}
                  <td className="whitespace-nowrap px-2 text-right tabular-nums">
                    {d.standby ? (
                      <span className="text-muted-foreground">tidur</span>
                    ) : (
                      <span className={cn('font-semibold', hot.has(d.device) && (w === 'crit' ? 'text-crit' : 'text-warn'))}>
                        {d.temperature_c ? `${d.temperature_c}°` : '—'}
                      </span>
                    )}
                  </td>
                  <td className="w-full max-w-0 truncate px-2 text-muted-foreground max-md:hidden" title={d.model}>
                    {d.standby && !d.model ? '' : d.model || 'model tak dikenal'}
                  </td>
                  <td className="whitespace-nowrap px-2 text-right text-muted-foreground tabular-nums max-sm:hidden">
                    {d.standby && !d.power_on_hours ? '' : `${Math.round(d.power_on_hours / 24)} hr`}
                  </td>
                  <td
                    className={cn('whitespace-nowrap px-2 text-right tabular-nums', bad ? 'font-medium text-warn' : 'text-muted-foreground')}
                    title={`reallocated ${d.reallocated_sectors} · pending ${d.pending_sectors}`}
                  >
                    {d.standby && !bad ? '' : `r${d.reallocated_sectors} p${d.pending_sectors}`}
                  </td>
                  <td className="w-24 py-1.5 pl-2 pr-4 max-sm:hidden">
                    <Spark spec={{ k: 'disk', name: d.device }} className="mt-0 h-5 w-24" />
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

/* Server yang belum selesai disiapkan: bukan error, tapi undangan ke layar
   Penyiapan di Kelola. Hanya komponen yang "missing" — yang sengaja tidak
   dipakai tidak disebut lagi. */
export function SetupTile({ comp, className }: { comp: { zfs: Comp; docker: Comp }; className?: string }) {
  const rows = [
    comp.zfs === 'missing' ? 'ZFS belum terpasang' : '',
    comp.docker === 'missing' ? 'Docker belum terpasang' : '',
  ].filter(Boolean)
  return (
    <Tile title="Penyiapan" className={className} bodyClassName="grid content-start gap-3 p-4">
      <p className="text-sm text-muted-foreground">Server ini belum selesai disiapkan. Ini bukan error.</p>
      <ul className="grid gap-1 text-sm">
        {rows.map((r) => (
          <li key={r}>☐ {r}</li>
        ))}
      </ul>
      <a href="admin.html#penyiapan" className="inline-flex items-center gap-1 self-start text-sm font-medium hover:underline">
        Buka Penyiapan
        <ChevronRight className="size-3.5" aria-hidden />
      </a>
    </Tile>
  )
}

/* Filesystem disk biasa (ext4, xfs, …). Di server tanpa ZFS ubin ini
   menggantikan Pool; dengan ZFS ia tetap ada, karena root yang penuh
   menghentikan apt, journald, dan Docker sekaligus. */
export function FsTile({ list, worst, className }: { list: Filesystem[]; worst: Worst; className?: string }) {
  return (
    <Tile
      title="Filesystem"
      className={className}
      aside={
        <a href="admin.html#folder" className="inline-flex items-center gap-0.5 hover:text-foreground">
          Folder <ChevronRight className="size-3.5" aria-hidden />
        </a>
      }
    >
      {!list.length ? (
        <p className="px-4 py-4 text-sm text-muted-foreground">Tidak ada filesystem disk terbaca.</p>
      ) : (
        <ul className="divide-y">
          {list.map((f) => {
            const used = fsPct(f)
            const lv = used >= 95 ? 'crit' : used >= 85 ? 'warn' : 'ok'
            return (
              <li key={f.mount} className="px-4 py-2 sm:py-3">
                <div className="flex items-center gap-2">
                  {dot(worst, f.mount)}
                  <span className="min-w-0 truncate font-mono text-sm font-semibold">{f.mount}</span>
                  <Badge variant="outline" className="max-sm:hidden">
                    {f.type}
                  </Badge>
                  <div className="min-w-8 flex-1 sm:hidden [&>div]:mt-0">
                    <Meter value={used} level={lv} identity={f.mount} />
                  </div>
                  <span className="ml-auto text-lg font-semibold tabular-nums">
                    {used}
                    <span className="text-xs font-normal text-muted-foreground"> %</span>
                  </span>
                </div>
                <div className="max-sm:hidden">
                  <Meter value={used} level={lv} identity={f.mount} />
                </div>
                <p className="mt-1.5 truncate text-xs text-muted-foreground max-sm:hidden">
                  {bytes(f.used)} / {bytes(f.size)} · sisa {bytes(f.avail)} · {f.device}
                </p>
              </li>
            )
          })}
        </ul>
      )}
    </Tile>
  )
}
