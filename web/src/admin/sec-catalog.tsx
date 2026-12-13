import { ArrowUpCircle, Check as CheckIcon, ExternalLink, X } from 'lucide-react'
import { useRef, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { Field, Input, Select } from '@/components/ui/form'
import { Button } from '@/components/ui/button'
import { IconButton } from '@/components/IconButton'
import { getJSON, usePoll } from '@/lib/api'
import { cn, pastelFor } from '@/lib/format'
import { isEN, tr } from '@/lib/i18n'
import type { Status } from '@/lib/types'
import { useAdmin } from './ctx'
import { PlanPanel, type Plan, type PlanReq } from './sec-apt'
import { JobLog, useJob } from './steps'
import { ActBtn, BtnRow, Note, SectionHead } from './ui'

interface Text {
  id: string
  en: string
}
interface Tool {
  id: string
  pkg: string
  name: string
  cat: string
  desc: Text
  more: Text
  hint?: 'zfs' | 'disks' | 'backup'
  svc?: Text
  installed?: string
  candidate?: string
}
interface InstalledApp {
  stack: string
  version: string
  pool?: string
  running: number
  total: number
}
interface App {
  id: string
  name: string
  cat: string
  desc: Text
  more: Text
  version: string
  port: number
  subs: string[]
  notes?: Text[]
  release: string
  size?: string
  installed: InstalledApp[]
}
interface Catalog {
  categories: { id: string; title: Text }[]
  tools: Tool[]
  error?: string
  app_categories: { id: string; title: Text }[]
  apps: App[]
  docker: boolean
  pools: string[]
  app_error?: string
}

const t = (x?: Text) => (x ? (isEN ? x.en : x.id) : '')
const hasUpdate = (x: Tool) => !!x.installed && !!x.candidate && x.candidate !== x.installed

/* Rak "Disarankan": dari keadaan host, bukan daftar tetap. */
function suggested(x: Tool, st: Status | null): boolean {
  if (x.installed || !x.candidate) return false
  switch (x.hint) {
    case 'zfs':
      return st?.components?.zfs === 'on'
    case 'disks':
      return true
    case 'backup':
      return !!st?.db?.present
  }
  return false
}

/* Katalog — fase 12A. Alat sistem pilihan dari paket APT; memasang dan
   memperbarui memakai jalur APT yang sama (simulasi → rencana → jalankan). */
export function SecCatalog() {
  const { act, status } = useAdmin()
  const [cat, setCat] = useState<Catalog | null>(null)
  const [err, setErr] = useState('')
  const [tab, setTab] = useState<'tools' | 'apps' | 'installed'>('tools')
  const [filter, setFilter] = useState('')
  const [open, setOpen] = useState<string>('')
  const [preq, setPreq] = useState<PlanReq | null>(null)
  const [plan, setPlan] = useState<Plan | null>(null)
  const [planErr, setPlanErr] = useState('')
  const detailRef = useRef<HTMLDivElement>(null)

  const load = async () => {
    try {
      setCat(await getJSON<Catalog>('api/v1/catalog'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(load, 60000)
  const { job, reload: reloadJob } = useJob('apt', load)
  const running = job?.state === 'running'
  // Pasang/perbarui app = job stack (compose up / pull).
  const { job: sjob, reload: reloadStackJob } = useJob('stack', load)
  const sRunning = sjob?.state === 'running'

  const ask = async (r: PlanReq) => {
    setPreq(r)
    setPlan(null)
    setPlanErr('')
    try {
      setPlan(await getJSON<Plan>(`api/v1/apt/plan?op=${r.op}&pkgs=${encodeURIComponent(r.pkgs.join(','))}`))
    } catch (e) {
      setPlanErr((e as Error).message)
    }
  }
  const close = () => {
    setPreq(null)
    setPlan(null)
    setPlanErr('')
  }
  const run = async () => {
    if (!preq) return
    const ok = await act(`apt ${preq.op}`, 'api/v1/apt/run', { op: preq.op, packages: preq.pkgs })
    if (ok) close()
    await reloadJob()
  }
  const show = (id: string) => {
    setOpen(id)
    close()
    // Rincian tampil di atas kisi: di HP, gulung ke sana.
    requestAnimationFrame(() => detailRef.current?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }))
  }
  const planView = (where: string) => (preq?.where === where ? <PlanPanel req={preq} plan={plan} err={planErr} onRun={run} onClose={close} /> : null)

  const tools = cat?.tools ?? []
  const installed = tools.filter((x) => x.installed)
  const updates = installed.filter(hasUpdate)
  const sugg = tools.filter((x) => suggested(x, status))
  const shown = filter ? tools.filter((x) => x.cat === filter) : tools
  const cur = tools.find((x) => x.id === open)
  const catTitle = (id: string) => t(cat?.categories.find((c) => c.id === id)?.title) || id
  const apps = cat?.apps ?? []
  const appInst = apps.flatMap((a) => a.installed.map((i) => ({ app: a, inst: i })))
  const appUpdates = appInst.filter((x) => x.inst.version !== x.app.version)

  return (
    <>
      <SectionHead title={tr('Katalog', 'Catalog')}>
        {tr('Alat sistem dan app pilihan yang tinggal dipasang. Alat sistem lewat APT (disimulasikan dulu); app jadi stack Docker di dataset sendiri.', 'Hand-picked system tools and apps, ready to install. Tools go through APT (simulated first); apps become Docker stacks in their own datasets.')}
      </SectionHead>
      <div className="grid gap-4">
        {job && job.state !== 'none' && tab !== 'apps' ? (
          <Card className="p-4 md:p-5">
            <JobLog job={job} title={tr('Pekerjaan APT', 'APT job')} />
          </Card>
        ) : null}
        {sjob && sjob.state !== 'none' && tab !== 'tools' ? (
          <Card className="p-4 md:p-5">
            <JobLog job={sjob} title={tr('Pekerjaan stack', 'Stack job')} />
          </Card>
        ) : null}
        {err ? <Alert tone="warn">{tr('Katalog gagal dimuat', 'Failed to load the catalog')}: {err}</Alert> : !cat ? <Note>{tr('Memuat…', 'Loading…')}</Note> : null}
        {cat?.error ? (
          <Alert tone="warn">
            {tr('Versi paket tidak terbaca — lencana terpasang tidak tampil', 'Package versions could not be read — installed badges are hidden')}: {cat.error}
          </Alert>
        ) : null}

        {cat ? (
          <>
            <div role="tablist" aria-label={tr('Rak katalog', 'Catalog shelves')} className="flex gap-1 border-b">
              <TabBtn on={tab === 'tools'} onClick={() => setTab('tools')}>
                {tr('Alat sistem', 'System tools')}
              </TabBtn>
              <TabBtn on={tab === 'apps'} onClick={() => setTab('apps')}>
                App
              </TabBtn>
              <TabBtn on={tab === 'installed'} onClick={() => setTab('installed')}>
                {tr('Terpasang', 'Installed')}
                <span className="ml-1.5 tabular-nums text-muted-foreground">{installed.length + appInst.length}</span>
                {updates.length + appUpdates.length ? <span className="ml-1.5 inline-block size-2 rounded-full bg-warn" aria-label={tr(`${updates.length + appUpdates.length} pembaruan`, `${updates.length + appUpdates.length} updates`)} /> : null}
              </TabBtn>
            </div>

            {tab === 'tools' ? (
              <>
                {cur ? (
                  <div ref={detailRef} className="scroll-mt-20">
                    <Detail tool={cur} catTitle={catTitle(cur.cat)} running={running} onAsk={ask} onClose={() => setOpen('')}>
                      {planView('detail')}
                    </Detail>
                  </div>
                ) : null}

                {sugg.length ? (
                  <div className="grid gap-2">
                    <h2 className="text-sm font-semibold">{tr('Disarankan untuk server ini', 'Suggested for this server')}</h2>
                    <Grid>
                      {sugg.map((x) => (
                        <ToolCard key={x.id} tool={x} cat={catTitle(x.cat)} on={open === x.id} onClick={() => show(x.id)} />
                      ))}
                    </Grid>
                  </div>
                ) : null}

                <div className="grid gap-2">
                  <div className="flex flex-wrap gap-1.5" role="group" aria-label={tr('Kategori', 'Category')}>
                    <Chip on={!filter} onClick={() => setFilter('')}>
                      {tr('Semua', 'All')}
                    </Chip>
                    {cat.categories.map((c) => (
                      <Chip key={c.id} on={filter === c.id} onClick={() => setFilter(filter === c.id ? '' : c.id)}>
                        {t(c.title)}
                      </Chip>
                    ))}
                  </div>
                  <Grid>
                    {shown.map((x) => (
                      <ToolCard key={x.id} tool={x} cat={catTitle(x.cat)} on={open === x.id} onClick={() => show(x.id)} />
                    ))}
                  </Grid>
                </div>
                <Note>
                  {tr('Paket lain dicari di', 'Other packages: search in')}{' '}
                  <a href="#apt" className="underline">
                    {tr('Paket (APT)', 'Packages (APT)')}
                  </a>
                  .
                </Note>
              </>
            ) : tab === 'apps' ? (
              <AppShelf cat={cat} running={sRunning} onStarted={reloadStackJob} />
            ) : (
              <>
                {appInst.length ? <InstalledApps items={appInst} running={sRunning} onStarted={reloadStackJob} /> : null}
                <Installed tools={installed} updates={updates} running={running} onAsk={ask} catTitle={catTitle}>
                  {planView('installed')}
                </Installed>
              </>
            )}
          </>
        ) : null}
      </div>
    </>
  )
}

function TabBtn({ on, onClick, children }: { on: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      role="tab"
      aria-selected={on}
      onClick={onClick}
      className={cn(
        '-mb-px inline-flex h-10 items-center border-b-2 px-3 text-sm',
        on ? 'border-primary font-medium text-foreground' : 'border-transparent text-muted-foreground hover:text-foreground',
      )}
    >
      {children}
    </button>
  )
}

function Chip({ on, onClick, children }: { on: boolean; onClick: () => void; children: React.ReactNode }) {
  return (
    <button
      type="button"
      aria-pressed={on}
      onClick={onClick}
      className={cn(
        'h-8 rounded-full border px-3 text-sm',
        on ? 'border-transparent bg-primary text-primary-foreground' : 'bg-card text-foreground/80 hover:bg-accent hover:text-foreground',
      )}
    >
      {children}
    </button>
  )
}

function Grid({ children }: { children: React.ReactNode }) {
  return <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">{children}</div>
}

/* Ikon: inisial berwarna pastel (A4). Tidak ada gambar dari luar — CSP tetap
   default-src 'self'. */
function Avatar({ tool, big }: { tool: { id: string; name: string }; big?: boolean }) {
  return (
    <span
      aria-hidden
      style={pastelFor(tool.id)}
      className={cn(
        'flex shrink-0 items-center justify-center rounded-xl border border-[var(--line)] bg-[var(--fill)] font-semibold text-neutral-900',
        big ? 'size-12 text-lg' : 'size-10 text-base',
      )}
    >
      {tool.name.slice(0, 1).toUpperCase()}
    </span>
  )
}

function StateBadge({ tool }: { tool: Tool }) {
  if (hasUpdate(tool)) return <Badge variant="warn">{tr('ada pembaruan', 'update available')}</Badge>
  if (tool.installed) return <Badge variant="secondary">{tr('terpasang', 'installed')}</Badge>
  if (!tool.candidate) return <Badge variant="outline">{tr('tidak tersedia', 'unavailable')}</Badge>
  return null
}

function ToolCard({ tool, cat, on, onClick }: { tool: Tool; cat: string; on: boolean; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-expanded={on}
      className={cn(
        'flex min-w-0 items-start gap-3 rounded-xl border bg-card p-3.5 text-left transition-colors hover:bg-accent/60',
        on && 'ring-2 ring-primary',
      )}
    >
      <Avatar tool={tool} />
      <span className="grid min-w-0 flex-1 gap-1">
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <span className="font-semibold">{tool.name}</span>
          <StateBadge tool={tool} />
        </span>
        <span className="line-clamp-2 text-sm text-muted-foreground">{t(tool.desc)}</span>
        <span className="text-xs text-muted-foreground/80">{cat}</span>
      </span>
    </button>
  )
}

function Detail({
  tool,
  catTitle,
  running,
  onAsk,
  onClose,
  children,
}: {
  tool: Tool
  catTitle: string
  running: boolean
  onAsk: (r: PlanReq) => void
  onClose: () => void
  children: React.ReactNode
}) {
  return (
    <Card className="grid gap-4 p-4 md:p-5">
      <div className="flex items-start gap-3">
        <Avatar tool={tool} big />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h2 className="flex flex-wrap items-center gap-2 text-base font-semibold tracking-tight">
            {tool.name} <StateBadge tool={tool} />
          </h2>
          <p className="text-sm text-muted-foreground">
            {catTitle} · <span className="font-mono">{tool.pkg}</span>
          </p>
        </div>
        <span className="-mr-2 -mt-1">
          <IconButton label={tr('Tutup rincian', 'Close details')} onClick={onClose}>
            <X />
          </IconButton>
        </span>
      </div>
      <div className="grid gap-2 text-sm">
        <p>{t(tool.desc)}</p>
        <p className="text-muted-foreground">{t(tool.more)}</p>
        <VersionLine tool={tool} />
      </div>
      {tool.svc && !tool.installed ? <Alert tone="warn">{t(tool.svc)}</Alert> : null}
      {children ? (
        children
      ) : running ? (
        <Note>{tr('Pekerjaan APT sedang berjalan — tunggu selesai.', 'An APT job is running — wait for it to finish.')}</Note>
      ) : (
        <BtnRow>
          {!tool.installed && tool.candidate ? (
            <ActBtn root variant="default" label={tr('Pasang…', 'Install…')} k={`apt install ${tool.pkg}`} onClick={() => onAsk({ op: 'install', pkgs: [tool.pkg], where: 'detail' })} />
          ) : null}
          {hasUpdate(tool) ? (
            <ActBtn root variant="default" label={tr('Perbarui…', 'Update…')} k={`apt upgrade-some ${tool.pkg}`} onClick={() => onAsk({ op: 'upgrade-some', pkgs: [tool.pkg], where: 'detail' })} />
          ) : null}
          {tool.installed ? (
            <ActBtn root danger label={tr('Hapus…', 'Remove…')} k={`apt remove ${tool.pkg}`} onClick={() => onAsk({ op: 'remove', pkgs: [tool.pkg], where: 'detail' })} />
          ) : null}
          {!tool.installed && !tool.candidate ? (
            <Note>
              {tr('Tidak ada di daftar paket host ini. Perbarui daftar di', "Not in this host's package list. Refresh the list in")}{' '}
              <a href="#apt" className="underline">
                {tr('Paket (APT)', 'Packages (APT)')}
              </a>
              .
            </Note>
          ) : null}
        </BtnRow>
      )}
    </Card>
  )
}

function VersionLine({ tool }: { tool: Tool }) {
  if (tool.installed)
    return (
      <p className="font-mono text-xs text-muted-foreground">
        {tr('terpasang', 'installed')} {tool.installed}
        {hasUpdate(tool) ? ` → ${tool.candidate}` : ''}
      </p>
    )
  if (tool.candidate)
    return (
      <p className="font-mono text-xs text-muted-foreground">
        {tr('versi', 'version')} {tool.candidate}
      </p>
    )
  return null
}

/* Tab Terpasang: alat dari katalog yang sudah ada di host, dengan versinya.
   Paket di luar katalog tetap di menu Paket (APT). */
function Installed({
  tools,
  updates,
  running,
  onAsk,
  catTitle,
  children,
}: {
  tools: Tool[]
  updates: Tool[]
  running: boolean
  onAsk: (r: PlanReq) => void
  catTitle: (id: string) => string
  children: React.ReactNode
}) {
  if (!tools.length) return <Note>{tr('Belum ada alat dari katalog yang terpasang.', 'No catalog tools installed yet.')}</Note>
  return (
    <Card className="grid gap-3 p-4 md:p-5">
      <h2 className="text-base font-semibold tracking-tight">{tr('Alat sistem', 'System tools')}</h2>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-muted-foreground">
          {updates.length
            ? tr(`${updates.length} dari ${tools.length} punya pembaruan.`, `${updates.length} of ${tools.length} have updates.`)
            : tr(`${tools.length} alat terpasang, semuanya versi terbaru dari daftar paket.`, `${tools.length} tools installed, all at the latest version in the package list.`)}
        </p>
        {updates.length > 1 && !running ? (
          <ActBtn
            root
            variant="default"
            label={tr(`Perbarui ${updates.length}…`, `Update ${updates.length}…`)}
            k="apt upgrade-some"
            onClick={() => onAsk({ op: 'upgrade-some', pkgs: updates.map((x) => x.pkg), where: 'installed' })}
          />
        ) : null}
      </div>
      {children}
      <ul className="divide-y">
        {tools.map((x) => (
          <li key={x.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 py-2.5">
            <Avatar tool={x} />
            <div className="grid min-w-0 flex-1 basis-48 gap-0.5">
              <span className="flex flex-wrap items-center gap-2 text-sm">
                <span className="font-semibold">{x.name}</span>
                <span className="text-xs text-muted-foreground">{catTitle(x.cat)}</span>
              </span>
              <span className="flex flex-wrap items-center gap-x-1.5 font-mono text-xs text-muted-foreground">
                {hasUpdate(x) ? (
                  <>
                    {x.installed} <ArrowUpCircle className="size-3.5 text-warn" aria-label={tr('ke', 'to')} /> <span className="text-foreground">{x.candidate}</span>
                  </>
                ) : (
                  <>
                    <CheckIcon className="size-3.5" aria-hidden /> {x.installed}
                  </>
                )}
              </span>
            </div>
            {hasUpdate(x) && !running ? (
              <ActBtn root label={tr('Perbarui…', 'Update…')} k={`apt upgrade-some ${x.pkg}`} onClick={() => onAsk({ op: 'upgrade-some', pkgs: [x.pkg], where: 'installed' })} />
            ) : null}
          </li>
        ))}
      </ul>
    </Card>
  )
}

/* ---------- rak App (fase 12B) ---------- */

/* Folder data → keterangan: "library (1M)", "postgres (16K)". */
const subLabel = (v: string) => {
  const [n, rs] = v.split(':')
  return rs ? `${n} (recordsize ${rs})` : n
}

function AppShelf({ cat, running, onStarted }: { cat: Catalog; running: boolean; onStarted: () => Promise<void> }) {
  const [open, setOpen] = useState('')
  const ref = useRef<HTMLDivElement>(null)
  const cur = cat.apps.find((a) => a.id === open)
  const catTitle = (id: string) => t(cat.app_categories.find((c) => c.id === id)?.title) || id
  return (
    <>
      {!cat.docker ? (
        <Alert tone="warn">
          {tr('App berjalan di Docker, yang belum terpasang di host ini.', 'Apps run on Docker, which is not installed on this host.')}{' '}
          <a href="#docker" className="underline">
            {tr('Siapkan Docker', 'Set up Docker')}
          </a>
        </Alert>
      ) : null}
      {cat.app_error ? <Alert tone="warn">{tr('Daftar stack tidak terbaca', 'Stack list could not be read')}: {cat.app_error}</Alert> : null}
      {cur ? (
        <div ref={ref} className="scroll-mt-20">
          <AppDetail app={cur} cat={cat} catTitle={catTitle(cur.cat)} running={running} onStarted={onStarted} onClose={() => setOpen('')} />
        </div>
      ) : null}
      <Grid>
        {cat.apps.map((a) => (
          <button
            key={a.id}
            type="button"
            onClick={() => {
              setOpen(a.id)
              requestAnimationFrame(() => ref.current?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }))
            }}
            aria-expanded={open === a.id}
            className={cn('flex min-w-0 items-start gap-3 rounded-xl border bg-card p-3.5 text-left transition-colors hover:bg-accent/60', open === a.id && 'ring-2 ring-primary')}
          >
            <Avatar tool={a} />
            <span className="grid min-w-0 flex-1 gap-1">
              <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <span className="font-semibold">{a.name}</span>
                <span className="font-mono text-xs text-muted-foreground">{a.version}</span>
                {a.installed.length ? <Badge variant="secondary">{tr('terpasang', 'installed')}</Badge> : null}
              </span>
              <span className="line-clamp-2 text-sm text-muted-foreground">{t(a.desc)}</span>
              <span className="text-xs text-muted-foreground/80">{catTitle(a.cat)}</span>
            </span>
          </button>
        ))}
      </Grid>
      <Note>
        {tr('App dipasang sebagai stack biasa: sesudahnya dikelola di', 'Apps are installed as ordinary stacks: manage them afterwards in')}{' '}
        <a href="#stack" className="underline">
          Stack
        </a>
        . {tr('Rahasia di .env (mis. kata sandi database) dibangkitkan acak dan tidak ditampilkan.', 'Secrets in .env (e.g. the database password) are generated randomly and never shown.')}
      </Note>
    </>
  )
}

function AppDetail({
  app,
  cat,
  catTitle,
  running,
  onStarted,
  onClose,
}: {
  app: App
  cat: Catalog
  catTitle: string
  running: boolean
  onStarted: () => Promise<void>
  onClose: () => void
}) {
  const { act, busy } = useAdmin()
  const taken = new Set(cat.apps.flatMap((a) => a.installed.map((i) => i.stack)))
  const defName = taken.has(app.id) ? `${app.id}-2` : app.id
  const [name, setName] = useState(defName)
  const [pool, setPool] = useState(cat.pools[0] ?? '')
  const [port, setPort] = useState(String(app.port))
  const [done, setDone] = useState<{ name: string; port: string } | null>(null)
  const k = `app.install ${app.id}`
  const base = pool ? `${pool}/stacks/${name || '…'}` : `/srv/stacks/${name || '…'}`
  const install = async (e: React.FormEvent) => {
    e.preventDefault()
    const ok = await act(k, 'api/v1/catalog/apps/install', { app: app.id, name: name.trim(), pool, port: Number(port) })
    if (ok) setDone({ name: name.trim(), port })
    await onStarted()
  }
  const url = (p: string) => `${location.protocol === 'https:' ? 'https' : 'http'}://${location.hostname}:${p}`
  return (
    <Card className="grid gap-4 p-4 md:p-5">
      <div className="flex items-start gap-3">
        <Avatar tool={app} big />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h2 className="flex flex-wrap items-center gap-2 text-base font-semibold tracking-tight">
            {app.name} <span className="font-mono text-xs font-normal text-muted-foreground">{app.version}</span>
          </h2>
          <p className="text-sm text-muted-foreground">
            {catTitle}
            {app.size ? ` · ${tr('unduhan', 'download')} ${app.size}` : ''} ·{' '}
            <a href={app.release} target="_blank" rel="noreferrer" className="inline-flex items-center gap-0.5 underline">
              {tr('catatan rilis', 'release notes')}
              <ExternalLink className="size-3" aria-hidden />
            </a>
          </p>
        </div>
        <span className="-mr-2 -mt-1">
          <IconButton label={tr('Tutup rincian', 'Close details')} onClick={onClose}>
            <X />
          </IconButton>
        </span>
      </div>
      <div className="grid gap-2 text-sm">
        <p>{t(app.desc)}</p>
        <p className="text-muted-foreground">{t(app.more)}</p>
      </div>
      {app.notes?.map((n) => (
        <Alert key={n.id} tone="warn">
          {t(n)}
        </Alert>
      ))}
      {app.installed.length ? (
        <Note>
          {tr('Sudah terpasang sebagai', 'Already installed as')} {app.installed.map((i) => i.stack).join(', ')} — {tr('lihat tab Terpasang.', 'see the Installed tab.')}
        </Note>
      ) : null}

      {done ? (
        <Alert tone="muted" className="grid gap-2 text-foreground">
          <p>
            {tr(`Stack ${done.name} dibuat. Image sedang diunduh dan dinyalakan — lognya di atas.`, `Stack ${done.name} created. Images are being pulled and started — the log is above.`)}
          </p>
          <p>
            <a href={url(done.port)} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 font-medium underline">
              {tr('Buka', 'Open')} {app.name} ({url(done.port)})
              <ExternalLink className="size-3.5" aria-hidden />
            </a>
          </p>
        </Alert>
      ) : cat.docker ? (
        <form className="grid gap-3 rounded-md border bg-muted/40 p-3 md:p-4" onSubmit={install}>
          <p className="text-sm font-semibold">{tr('Pasang', 'Install')} {app.name}</p>
          <div className="grid gap-3 sm:grid-cols-3">
            <Field label={tr('Nama stack', 'Stack name')} htmlFor={`an-${app.id}`}>
              <Input id={`an-${app.id}`} value={name} onChange={(e) => setName(e.target.value.toLowerCase())} autoCapitalize="off" spellCheck={false} required pattern="[a-z0-9][a-z0-9_\-]{0,47}" />
            </Field>
            <Field label={tr('Tempat', 'Location')} htmlFor={`ap-${app.id}`}>
              <Select id={`ap-${app.id}`} value={pool} onChange={(e) => setPool(e.target.value)}>
                {cat.pools.map((p) => (
                  <option key={p} value={p}>
                    {tr(`pool ${p} (dataset)`, `pool ${p} (dataset)`)}
                  </option>
                ))}
                <option value="">{tr('folder biasa /srv/stacks', 'plain folder /srv/stacks')}</option>
              </Select>
            </Field>
            <Field label="Port" htmlFor={`ao-${app.id}`}>
              <Input id={`ao-${app.id}`} type="number" inputMode="numeric" min={1024} max={65535} value={port} onChange={(e) => setPort(e.target.value)} required />
            </Field>
          </div>
          <div className="grid gap-1 text-xs text-muted-foreground">
            {pool ? (
              <>
                <p>
                  {tr('Dataset baru', 'New datasets')}: <span className="font-mono">{base}</span>
                </p>
                {app.subs.map((sb) => (
                  <p key={sb} className="pl-3 font-mono">
                    └ {base}/{subLabel(sb)}
                  </p>
                ))}
              </>
            ) : (
              <p>
                {tr('Folder biasa — tanpa snapshot atau rollback sendiri.', 'Plain folder — no snapshots or rollback of its own.')} <span className="font-mono">{base}</span> ({app.subs.map((sb) => sb.split(':')[0]).join(', ')})
              </p>
            )}
          </div>
          {!pool && cat.pools.length ? (
            <Alert tone="warn">{tr('Ada pool ZFS: lebih baik dipasang di dataset, supaya app ini punya snapshot dan rollback sendiri.', 'A ZFS pool exists: installing into a dataset gives this app its own snapshots and rollback.')}</Alert>
          ) : null}
          <BtnRow>
            {running ? (
              <Note>{tr('Pekerjaan stack lain sedang berjalan — tunggu selesai.', 'Another stack job is running — wait for it to finish.')}</Note>
            ) : (
              <Button type="submit" size="sm" disabled={busy.has(k)} aria-busy={busy.has(k) || undefined}>
                {tr('Pasang', 'Install')} {app.name}
              </Button>
            )}
          </BtnRow>
        </form>
      ) : null}
    </Card>
  )
}

/* App dari katalog di tab Terpasang: versi terpasang vs versi templat. */
function InstalledApps({ items, running, onStarted }: { items: { app: App; inst: InstalledApp }[]; running: boolean; onStarted: () => Promise<void> }) {
  const { act } = useAdmin()
  const update = async (a: App, i: InstalledApp) => {
    await act(`app.update ${i.stack}`, 'api/v1/catalog/apps/update', { name: i.stack }, {
      title: tr(`Perbarui ${i.stack} ke ${a.version}?`, `Update ${i.stack} to ${a.version}?`),
      text: tr(
        `compose.yaml ditulis ulang dengan image ${a.name} ${a.version} (salinan lama disimpan, .env tidak disentuh), lalu image diunduh dan container dinyalakan ulang. Baca catatan rilisnya dulu — versi besar kadang butuh langkah manual: ${a.release}`,
        `compose.yaml is rewritten with ${a.name} ${a.version} images (the old copy is kept, .env is untouched), then the images are pulled and containers restarted. Read the release notes first — major versions sometimes need manual steps: ${a.release}`,
      ),
      okLabel: tr('Perbarui', 'Update'),
    })
    await onStarted()
  }
  return (
    <Card className="grid gap-3 p-4 md:p-5">
      <h2 className="text-base font-semibold tracking-tight">App</h2>
      <ul className="divide-y">
        {items.map(({ app: a, inst: i }) => {
          const old = i.version !== a.version
          return (
            <li key={i.stack} className="flex flex-wrap items-center gap-x-3 gap-y-2 py-2.5">
              <Avatar tool={a} />
              <div className="grid min-w-0 flex-1 basis-48 gap-0.5">
                <span className="flex flex-wrap items-center gap-2 text-sm">
                  <span className="font-semibold">{i.stack}</span>
                  <span className="text-xs text-muted-foreground">
                    {a.name}
                    {i.pool ? ` · ${i.pool}` : ''} · {i.running}/{i.total} {tr('jalan', 'running')}
                  </span>
                </span>
                <span className="flex flex-wrap items-center gap-x-1.5 font-mono text-xs text-muted-foreground">
                  {old ? (
                    <>
                      {i.version} <ArrowUpCircle className="size-3.5 text-warn" aria-label={tr('ke', 'to')} /> <span className="text-foreground">{a.version}</span>
                    </>
                  ) : (
                    <>
                      <CheckIcon className="size-3.5" aria-hidden /> {i.version}
                    </>
                  )}
                </span>
              </div>
              <a href="#stack" className="text-sm text-muted-foreground underline-offset-2 hover:text-foreground hover:underline">
                Stack
              </a>
              {old && !running ? <ActBtn root label={tr('Perbarui…', 'Update…')} k={`app.update ${i.stack}`} onClick={() => update(a, i)} /> : null}
            </li>
          )
        })}
      </ul>
    </Card>
  )
}
