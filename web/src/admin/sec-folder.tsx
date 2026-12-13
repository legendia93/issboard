import { useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/form'
import { StatusDot } from '@/components/StatusDot'
import { getJSON, usePoll } from '@/lib/api'
import { bytes, relTime } from '@/lib/format'
import { fsPct } from '@/lib/types'
import { Meter } from '@/dashboard/parts'
import { useAdmin } from './ctx'
import { ActBtn, Fold, FoldBody, InlineFold, Note, SectionHead } from './ui'
import { tr } from '@/lib/i18n'

interface DirChild {
  name: string
  size: number
  dir: boolean
}
interface DirSize {
  path: string
  size: number
  files: number
  top: DirChild[]
  others?: number
  skipped?: string[]
  unreadable?: number
  partial?: boolean
  error?: string
  took_ms: number
}
interface Dirs {
  present: boolean
  written_at: string
  dirs: DirSize[]
  watch: string[]
  running: boolean
  error?: string
}

const SUGGEST = ['/srv', '/home', '/var/lib/docker', '/var/log', '/opt']

/* Disk & folder — filesystem di luar ZFS (langsung) dan ukuran folder yang
   dipantau (dihitung issboard-dirs.service, bukan saat halaman dibuka). */
export function SecFolder() {
  const { status, act, guard } = useAdmin()
  const [d, setD] = useState<Dirs | null>(null)
  const [err, setErr] = useState('')
  const [path, setPath] = useState('')
  const load = async () => {
    try {
      setD(await getJSON<Dirs>('api/v1/dirs'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(load, d?.running ? 3000 : 60000)

  const fss = status?.filesystems || []
  const watch = d?.watch || []
  const measured = new Map((d?.dirs || []).map((x) => [x.path, x]))

  const refresh = async () => {
    if (!guard('dirs.refresh', true)) return
    await act('dirs.refresh', 'api/v1/dirs/refresh', {})
    await load()
  }
  const saveWatch = async (next: string[], key: string, measure: boolean) => {
    if (!guard(key, true)) return
    if (await act(key, 'api/v1/settings/app', { values: { watch_dirs: next.join(', ') } })) {
      await load()
      if (measure && next.length) await refresh()
    }
  }
  const add = (p: string) => {
    p = p.trim().replace(/\/+$/, '') || p.trim()
    if (!p || watch.includes(p)) return
    void saveWatch([...watch, p], 'folder.add', true).then(() => setPath(''))
  }
  const remove = (p: string) => saveWatch(watch.filter((x) => x !== p), 'folder.del', false)

  const extra = [
    ...fss.map((f) => f.mount).filter((m) => m !== '/' && m !== '/boot' && !m.startsWith('/boot/')),
    ...(status?.datasets || []).filter((x) => x.name.split('/').length === 2 && x.mountpoint.startsWith('/')).map((x) => x.mountpoint),
  ]
  const suggest = [...new Set([...SUGGEST, ...extra])].filter((s) => !watch.includes(s)).slice(0, 6)

  return (
    <>
      <SectionHead title={tr('Disk & folder', 'Disks & folders')}>{tr('Filesystem di luar ZFS, dan ukuran folder yang Anda pantau.', 'Filesystems outside ZFS, and the size of folders you watch.')}</SectionHead>
      <div className="grid gap-4">
        <Card className="grid gap-3 p-4 md:p-5">
          <h2 className="text-base font-semibold tracking-tight">Filesystem</h2>
          {!fss.length ? (
            <Note>{tr('Tidak ada filesystem disk terbaca (ZFS tampil di Pool & scrub).', 'No disk filesystems found (ZFS shows under Pools & scrub).')}</Note>
          ) : (
            <ul className="grid gap-3">
              {fss.map((f) => {
                const used = fsPct(f)
                const ino = f.inodes ? Math.round(((f.inodes_used || 0) * 100) / f.inodes) : 0
                return (
                  <li key={f.mount} className="grid gap-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <StatusDot level={used >= 95 ? 'crit' : used >= 85 ? 'warn' : 'ok'} />
                      <span className="font-mono text-sm font-semibold">{f.mount}</span>
                      <Badge variant="outline">{f.type}</Badge>
                      <span className="ml-auto text-sm font-semibold tabular-nums">{used}%</span>
                    </div>
                    <Meter value={used} level={used >= 95 ? 'crit' : used >= 85 ? 'warn' : 'ok'} identity={f.mount} />
                    <p className="text-xs text-muted-foreground">
                      {bytes(f.used)} / {bytes(f.size)} · {tr('sisa', 'free')} {bytes(f.avail)} · <span className="font-mono">{f.device}</span>
                      {ino >= 50 ? ` · inode ${ino}%` : ''}
                    </p>
                  </li>
                )
              })}
            </ul>
          )}
        </Card>

        <Card className="grid gap-4 p-4 md:p-5">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-base font-semibold tracking-tight">{tr('Folder yang dipantau', 'Watched folders')}</h2>
            {d?.running ? <Badge variant="secondary">{tr('sedang menghitung…', 'measuring…')}</Badge> : null}
            <span className="ml-auto flex items-center gap-2 text-sm text-muted-foreground">
              {d?.present ? tr(`dihitung ${relTime(d.written_at)}`, `measured ${relTime(d.written_at)}`) : null}
              {watch.length ? <ActBtn root label={tr('Hitung sekarang', 'Measure now')} k="dirs.refresh" onClick={() => void refresh()} /> : null}
            </span>
          </div>
          {err ? <Alert tone="warn">{tr('Gagal memuat', 'Failed to load')}: {err}</Alert> : null}
          {d?.error ? <Alert tone="warn">{d.error}</Alert> : null}
          <form
            className="flex max-w-xl flex-wrap items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault()
              add(path)
            }}
          >
            <Input
              aria-label={tr('Jalur folder', 'Folder path')}
              className="min-w-48 flex-1 font-mono"
              placeholder="/srv/data"
              autoCapitalize="off"
              spellCheck={false}
              value={path}
              onChange={(e) => setPath(e.target.value)}
            />
            <Button type="submit" variant="outline">
              {tr('Pantau', 'Watch')}
            </Button>
          </form>
          {suggest.length ? (
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span className="text-muted-foreground">{tr('Cepat:', 'Quick:')}</span>
              {suggest.map((s) => (
                <Button key={s} type="button" size="sm" variant="ghost" className="font-mono" onClick={() => add(s)}>
                  + {s}
                </Button>
              ))}
            </div>
          ) : null}
          {!watch.length ? <Note>{tr('Belum ada folder yang dipantau.', 'No folders watched yet.')}</Note> : null}
        </Card>

        {watch.map((p) => (
          <DirCard key={p} path={p} m={measured.get(p)} watch={watch} onAdd={add} onRemove={() => void remove(p)} />
        ))}

        <InlineFold label={tr('Cara kerjanya', 'How it works')}>
          <Note>
            {tr(
              'Ukuran dihitung tiap malam (±04:40) dan saat Hitung sekarang ditekan, dengan prioritas terendah. Menghitung membaca data setiap berkas, jadi HDD yang tidur akan bangun. Isi berkas tidak dibaca; yang disimpan hanya ukuran dan nama isi teratas. Overlay Docker dan tmpfs dilewati supaya tidak terhitung dua kali.',
              'Sizes are measured nightly (±04:40) and when Measure now is pressed, at the lowest priority. Measuring reads every file\'s metadata, so sleeping HDDs will wake. File contents are not read; only sizes and the names of the largest entries are kept. Docker overlays and tmpfs are skipped so nothing is counted twice.',
            )}
          </Note>
        </InlineFold>
      </div>
    </>
  )
}

function DirCard({ path, m, watch, onAdd, onRemove }: { path: string; m?: DirSize; watch: string[]; onAdd: (p: string) => void; onRemove: () => void }) {
  const level = m?.error ? 'warn' : m?.partial ? 'warn' : m ? 'ok' : 'off'
  return (
    <Fold
      level={level}
      title={path}
      mono
      open={!!m?.error}
      aside={<span className="text-sm font-semibold tabular-nums">{m && !m.error ? bytes(m.size) : '—'}</span>}
      sub={
        <span className="text-xs text-muted-foreground">
          {!m
            ? tr('belum dihitung', 'not measured yet')
            : m.error
              ? m.error
              : `${m.files.toLocaleString(tr('id-ID', 'en-US'))} ${tr('berkas', 'files')}${m.partial ? tr(' · belum selesai (batas waktu habis)', ' · incomplete (time limit reached)') : ''}`}
        </span>
      }
    >
      <FoldBody>
        {m && m.top.length ? (
          <ul className="grid gap-2">
            {m.top.map((c) => {
              const full = path.replace(/\/$/, '') + '/' + c.name
              return (
                <li key={c.name} className="grid gap-1">
                  <div className="flex items-center gap-2 text-sm">
                    <span className="min-w-0 truncate font-mono">
                      {c.name}
                      {c.dir ? '/' : ''}
                    </span>
                    {c.dir && !watch.includes(full) ? (
                      <Button size="sm" variant="ghost" className="h-6 px-2 text-xs" onClick={() => onAdd(full)}>
                        {tr('pantau', 'watch')}
                      </Button>
                    ) : null}
                    <span className="ml-auto tabular-nums text-muted-foreground">{bytes(c.size)}</span>
                  </div>
                  <Meter value={m.size ? (c.size * 100) / m.size : 0} identity={path} />
                </li>
              )
            })}
          </ul>
        ) : m && !m.error ? (
          <Note>{tr('Folder kosong.', 'Empty folder.')}</Note>
        ) : null}
        {m?.others ? <Note>+ {m.others} {tr('isi lain yang lebih kecil.', 'smaller entries.')}</Note> : null}
        {m?.skipped?.length ? (
          <InlineFold label={tr(`Mount yang dilewati (${m.skipped.length})`, `Skipped mounts (${m.skipped.length})`)}>
            <ul className="grid gap-0.5 font-mono text-xs text-muted-foreground">
              {m.skipped.map((s) => (
                <li key={s}>{s}</li>
              ))}
            </ul>
          </InlineFold>
        ) : null}
        {m?.unreadable ? <Note>{m.unreadable} {tr('entri tidak terbaca.', 'entries unreadable.')}</Note> : null}
        <div>
          <ActBtn danger label={tr('Berhenti memantau', 'Stop watching')} k="folder.del" onClick={onRemove} />
        </div>
      </FoldBody>
    </Fold>
  )
}
