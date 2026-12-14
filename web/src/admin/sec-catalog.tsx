import { ArrowUpCircle, Check as CheckIcon, ExternalLink, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { Check, Field, Input, Select } from '@/components/ui/form'
import { Button } from '@/components/ui/button'
import { IconButton } from '@/components/IconButton'
import { getJSON, usePoll } from '@/lib/api'
import { cn, pastelFor } from '@/lib/format'
import { isEN, tr } from '@/lib/i18n'
import type { Status } from '@/lib/types'
import { useAdmin } from './ctx'
import { AptSearch, AptUpdates, useApt, type PlanReq } from './sec-apt'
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
  /** image Docker setara yang ada di host, mis. restic/restic:0.18.1 */
  docker?: string
  /** paketnya dari repo vendor resmi (mis. Tailscale), bukan repo distro */
  repo?: string
  repo_info?: { id: string; name: string; uri: string; fingerprint: string }
}
interface InstalledApp {
  stack: string
  version: string
  pool?: string
  root?: string
  dir?: string
  /** dipasang di luar katalog, dikenali dari image container */
  manual?: boolean
  /** proyeknya stack yang dikelola issboard (syarat Perbarui versi) */
  managed?: boolean
  running: number
  total: number
}
interface AppPort {
  env?: string
  port: number
  proto: 'tcp' | 'udp' | 'tcp+udp'
  label: Text
  web?: boolean
  /** antarmuka https (sertifikat buatan sendiri) */
  https?: boolean
}
/* Isian pasang (mis. token tunnel) — masuk ke .env, tidak pernah dikembalikan. */
interface AppInput {
  env: string
  label: Text
  hint: Text
  secret?: boolean
}
interface App {
  id: string
  name: string
  cat: string
  desc: Text
  more: Text
  version: string
  ports: AppPort[]
  subs: string[]
  notes?: Text[]
  login: Text
  release: string
  source: string
  size?: string
  services: string[]
  host_net?: boolean
  privileged?: boolean
  /** memasang socket Docker — setara root di host */
  docker_sock?: boolean
  inputs?: AppInput[]
  needs_host?: boolean
  logo?: boolean
  installed: InstalledApp[]
}
/* Akar stack pilihan (mis. tank-main/prod) — lihat Stack → Akar stack. */
interface StackRoot {
  pool?: string
  dir: string
  dataset?: string
  custom?: boolean
  db_dir?: string
}
interface Catalog {
  categories: { id: string; title: Text }[]
  tools: Tool[]
  error?: string
  app_categories: { id: string; title: Text }[]
  apps: App[]
  docker: boolean
  pools: string[]
  roots: StackRoot[]
  app_error?: string
}

const t = (x?: Text) => (x ? (isEN ? x.en : x.id) : '')
const hasUpdate = (x: Tool) => !!x.installed && !!x.candidate && x.candidate !== x.installed

/* Rak "Disarankan": dari keadaan host, bukan daftar tetap. */
function suggested(x: Tool, st: Status | null): boolean {
  if (x.installed || x.docker || !x.candidate) return false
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

type Tab = 'updates' | 'tools' | 'apps' | 'installed' | 'search'
const TAB_HASH: Record<Tab, string> = { updates: 'pembaruan', tools: 'alat', apps: 'app', installed: 'terpasang', search: 'cari' }

/* Tab dari hash: #katalog/pembaruan, #katalog/cari, … — dan #apt lama
   (menu Paket sebelum digabung) = Pembaruan. */
function tabFromHash(): Tab | '' {
  const [sec, sub] = location.hash.slice(1).split('/')
  if (sec === 'apt') return 'updates'
  return ((Object.keys(TAB_HASH) as Tab[]).find((k) => TAB_HASH[k] === sub) as Tab) || ''
}

/* Katalog — fase 12, dan sejak 13 Desember 2026 juga menu Paket (APT):
   Pembaruan · Alat sistem · App · Terpasang · Cari paket. Semua yang
   menyentuh paket memakai jalur APT yang sama (simulasi → rencana →
   jalankan), satu job "apt". */
export function SecCatalog() {
  const { status } = useAdmin()
  const [cat, setCat] = useState<Catalog | null>(null)
  const [err, setErr] = useState('')
  const [tab, setTabState] = useState<Tab>(() => tabFromHash() || 'tools')
  const picked = useRef(!!tabFromHash())
  const setTab = (x: Tab) => {
    picked.current = true
    setTabState(x)
    history.replaceState(null, '', `#katalog/${TAB_HASH[x]}`)
  }
  const [filter, setFilter] = useState('')
  const [open, setOpen] = useState<string>('')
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
  const apt = useApt(load)
  const { job, running, ask, planView } = apt
  // Pasang/perbarui app = job stack (compose up / pull).
  const { job: sjob, reload: reloadStackJob } = useJob('stack', load)
  const sRunning = sjob?.state === 'running'
  // Ada pembaruan keamanan dan belum memilih tab: buka Pembaruan.
  const sec = apt.st?.security ?? 0
  useEffect(() => {
    if (sec > 0 && !picked.current) setTabState('updates')
  }, [sec])
  const aptUp = apt.st?.upgradable.length ?? 0

  const show = (id: string) => {
    setOpen(id)
    apt.close()
    // Rincian tampil di atas kisi: di HP, gulung ke sana.
    requestAnimationFrame(() => detailRef.current?.scrollIntoView({ block: 'nearest', behavior: 'smooth' }))
  }

  const tools = cat?.tools ?? []
  const installed = tools.filter((x) => x.installed)
  const updates = installed.filter(hasUpdate)
  const sugg = tools.filter((x) => suggested(x, status))
  const shown = filter ? tools.filter((x) => x.cat === filter) : tools
  const cur = tools.find((x) => x.id === open)
  const catTitle = (id: string) => t(cat?.categories.find((c) => c.id === id)?.title) || id
  const apps = cat?.apps ?? []
  const appInst = apps.flatMap((a) => a.installed.map((i) => ({ app: a, inst: i })))
  const appUpdates = appInst.filter((x) => !x.inst.manual && x.inst.version !== x.app.version)

  return (
    <>
      <SectionHead title={tr('Katalog & paket', 'Catalog & packages')}>
        {tr('Pembaruan sistem, alat dan app pilihan yang tinggal dipasang, dan paket lain. Semua perubahan paket disimulasikan dulu; app jadi stack Docker di dataset sendiri.', 'System updates, hand-picked tools and apps ready to install, and other packages. Every package change is simulated first; apps become Docker stacks in their own datasets.')}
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
            <div role="tablist" aria-label={tr('Rak katalog', 'Catalog shelves')} className="-mx-1 flex gap-1 overflow-x-auto border-b px-1 [scrollbar-width:none]">
              <TabBtn on={tab === 'updates'} onClick={() => setTab('updates')}>
                {tr('Pembaruan', 'Updates')}
                {aptUp ? <span className="ml-1.5 tabular-nums text-muted-foreground">{aptUp}</span> : null}
                {sec ? <span className="ml-1.5 inline-block size-2 rounded-full bg-warn" aria-label={tr(`${sec} pembaruan keamanan`, `${sec} security updates`)} /> : null}
              </TabBtn>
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
              <TabBtn on={tab === 'search'} onClick={() => setTab('search')}>
                {tr('Cari paket', 'Find packages')}
              </TabBtn>
            </div>

            {tab === 'updates' ? (
              <AptUpdates a={apt} />
            ) : tab === 'search' ? (
              <AptSearch a={apt} />
            ) : tab === 'tools' ? (
              <>
                {cur ? (
                  <div ref={detailRef} className="scroll-mt-20">
                    <Detail tool={cur} catTitle={catTitle(cur.cat)} running={running} onAsk={ask} onStarted={apt.reloadJob} onClose={() => setOpen('')}>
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
                  {tr('Paket lain:', 'Other packages:')}{' '}
                  <button type="button" className="underline" onClick={() => setTab('search')}>
                    {tr('cari paket', 'find packages')}
                  </button>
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
        'inline-flex h-10 shrink-0 items-center whitespace-nowrap border-b-2 px-3 text-sm',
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

/* Ikon: logo app (dari binary issboard sendiri, jadi CSP tetap
   default-src 'self'), selain itu inisial berwarna pastel (A4). */
function Avatar({ tool, big }: { tool: { id: string; name: string; logo?: boolean; version?: string }; big?: boolean }) {
  const [broken, setBroken] = useState(false)
  const box = cn('flex shrink-0 items-center justify-center rounded-xl border border-[var(--line)]', big ? 'size-12' : 'size-10')
  if (tool.logo && !broken) {
    return (
      <span aria-hidden className={cn(box, 'bg-white p-1.5 dark:bg-neutral-100')}>
        <img src={`api/v1/catalog/logo/${encodeURIComponent(tool.id)}?v=${encodeURIComponent(tool.version || '')}`} alt="" className="size-full object-contain" loading="lazy" onError={() => setBroken(true)} />
      </span>
    )
  }
  return (
    <span aria-hidden style={pastelFor(tool.id)} className={cn(box, 'bg-[var(--fill)] font-semibold text-neutral-900', big ? 'text-lg' : 'text-base')}>
      {tool.name.slice(0, 1).toUpperCase()}
    </span>
  )
}

function StateBadge({ tool }: { tool: Tool }) {
  if (hasUpdate(tool)) return <Badge variant="warn">{tr('ada pembaruan', 'update available')}</Badge>
  if (tool.installed) return <Badge variant="secondary">{tr('terpasang', 'installed')}</Badge>
  if (tool.docker) return <Badge variant="secondary">{tr('lewat Docker', 'via Docker')}</Badge>
  if (!tool.candidate && tool.repo) return <Badge variant="outline">{tr('perlu repo', 'needs repo')}</Badge>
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
  onStarted,
  onClose,
  children,
}: {
  tool: Tool
  catTitle: string
  running: boolean
  onAsk: (r: PlanReq) => void
  onStarted: () => Promise<void>
  onClose: () => void
  children: React.ReactNode
}) {
  const { act } = useAdmin()
  const repo = tool.repo_info
  const addRepo = async () => {
    if (!repo) return
    await act(`apt.repo ${repo.id}`, 'api/v1/apt/repo', { repo: repo.id }, {
      title: tr(`Tambah repo resmi ${repo.name}?`, `Add the official ${repo.name} repo?`),
      text: tr(
        `Repo ${repo.uri} ditambahkan ke sumber APT. Kuncinya diunduh lalu dicocokkan dengan sidik jari ${repo.fingerprint} — tidak cocok = dibatalkan. Sesudah itu daftar paket diperbarui, lalu ${tool.name} bisa dipasang.`,
        `The ${repo.uri} repo is added to the APT sources. Its key is downloaded and checked against fingerprint ${repo.fingerprint} — a mismatch aborts. The package list is then refreshed, and ${tool.name} can be installed.`,
      ),
      okLabel: tr('Tambah repo', 'Add repo'),
    })
    await onStarted()
  }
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
        {tool.docker && !tool.installed ? (
          <p>
            {tr('Sudah dipakai di server ini lewat image Docker', 'Already used on this server through the Docker image')} <span className="font-mono">{tool.docker}</span>
            {tr(' (mis. backup issboard). Paketnya hanya perlu bila ingin perintah ini di terminal.', ' (e.g. issboard backups). The package is only needed if you want the command in the terminal.')}
          </p>
        ) : null}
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
          {!tool.installed && !tool.candidate && repo ? (
            <>
              <ActBtn root variant="default" label={tr(`Tambah repo ${repo.name}…`, `Add ${repo.name} repo…`)} k={`apt.repo ${repo.id}`} onClick={addRepo} />
              <Note>{tr(`Paket ini dari repo resmi ${repo.name}, bukan dari repo distro.`, `This package comes from the official ${repo.name} repo, not the distro repo.`)}</Note>
            </>
          ) : null}
          {!tool.installed && !tool.candidate && !repo ? (
            <Note>
              {tr('Tidak ada di daftar paket host ini. Perbarui daftar di', "Not in this host's package list. Refresh the list in")}{' '}
              <a href="#katalog/pembaruan" className="underline">
                {tr('Pembaruan', 'Updates')}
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
   Paket di luar katalog: tab Cari paket. */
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
/* "data:1M@1000" → "data (recordsize 1M, milik uid 1000)" */
const subName = (v: string) => v.split(/[:@]/)[0]
const subLabel = (v: string) => {
  const [nr, own] = v.split('@')
  const [n, rs] = nr.split(':')
  const extra = [rs ? `recordsize ${rs}` : '', own ? tr(`milik uid ${own}`, `owned by uid ${own}`) : ''].filter(Boolean)
  return extra.length ? `${n} (${extra.join(', ')})` : n
}

function AppShelf({ cat, running, onStarted }: { cat: Catalog; running: boolean; onStarted: () => Promise<void> }) {
  const [open, setOpen] = useState('')
  const [filter, setFilter] = useState('')
  const ref = useRef<HTMLDivElement>(null)
  const cur = cat.apps.find((a) => a.id === open)
  const catTitle = (id: string) => t(cat.app_categories.find((c) => c.id === id)?.title) || id
  const shown = filter ? cat.apps.filter((a) => a.cat === filter) : cat.apps
  return (
    <>
      <Alert tone="muted" className="text-foreground">
        {tr(
          'Tiap app dipasang sebagai stack Docker: satu atau beberapa container yang dibuat dari image resmi app itu, dengan datanya di dataset sendiri. Sesudahnya container-nya tampil di menu Container dan Stack seperti yang lain.',
          "Each app is installed as a Docker stack: one or more containers built from the app's official images, with its data in its own datasets. Afterwards its containers appear under Container and Stack like any other.",
        )}
      </Alert>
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
          <AppDetail key={cur.id} app={cur} cat={cat} catTitle={catTitle(cur.cat)} running={running} onStarted={onStarted} onClose={() => setOpen('')} />
        </div>
      ) : null}
      <div className="flex flex-wrap gap-1.5" role="group" aria-label={tr('Kategori', 'Category')}>
        <Chip on={!filter} onClick={() => setFilter('')}>
          {tr('Semua', 'All')}
        </Chip>
        {cat.app_categories
          .filter((c) => cat.apps.some((a) => a.cat === c.id))
          .map((c) => (
            <Chip key={c.id} on={filter === c.id} onClick={() => setFilter(filter === c.id ? '' : c.id)}>
              {t(c.title)}
            </Chip>
          ))}
      </div>
      <Grid>
        {shown.map((a) => (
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
              <span className="text-xs text-muted-foreground/80">
                {catTitle(a.cat)} · {a.services.length} container
              </span>
            </span>
          </button>
        ))}
      </Grid>
      <Note>
        {tr('Rahasia di .env (mis. kata sandi database) dibangkitkan acak dan tidak ditampilkan di sini; bila perlu, baca lewat', 'Secrets in .env (e.g. the database password) are generated randomly and not shown here; if needed, read them via')}{' '}
        <a href="#stack" className="underline">
          Stack → .env
        </a>
        .
      </Note>
    </>
  )
}

const protoLabel = (p: AppPort['proto']) => (p === 'tcp+udp' ? 'tcp/udp' : p)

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
  // Tempat: akar pilihan dulu (pola host), lalu <pool>/stacks, lalu /srv/stacks.
  const roots = cat.roots ?? []
  const [where, setWhere] = useState(roots[0]?.dataset ?? cat.pools[0] ?? '')
  const root = roots.find((r) => r.dataset === where)
  const [ports, setPorts] = useState<Record<string, string>>(() => Object.fromEntries(app.ports.filter((p) => p.env).map((p) => [p.env!, String(p.port)])))
  const [inputs, setInputs] = useState<Record<string, string>>(() => Object.fromEntries((app.inputs ?? []).map((x) => [x.env, ''])))
  const [done, setDone] = useState<{ name: string; port: number } | null>(null)
  const k = `app.install ${app.id}`
  const nm = name || '…'
  const base = root ? `${root.dataset}/${nm}` : where ? `${where}/stacks/${nm}` : `/srv/stacks/${nm}`
  // Database (satu-satunya folder 16K) pindah ke <akar>/db/<nama> bila akarnya punya db.
  const dbs = app.subs.filter((sb) => sb.split('@')[0].endsWith(':16K'))
  const dbSub = dbs.length === 1 && root?.db_dir ? dbs[0] : ''
  const subPath = (sb: string) => (sb === dbSub ? `${root!.dataset}/db/${nm} (recordsize 16K)` : `${base}/${subLabel(sb)}`)
  const webPort = (p = app.ports.find((x) => x.web)) => (p?.env ? Number(ports[p.env]) : p?.port) || 0
  const install = async (e: React.FormEvent) => {
    e.preventDefault()
    const body = {
      app: app.id,
      name: name.trim(),
      where,
      ports: Object.fromEntries(Object.entries(ports).map(([k2, v]) => [k2, Number(v)])),
      host: location.hostname,
      inputs: Object.fromEntries(Object.entries(inputs).map(([k2, v]) => [k2, v.trim()])),
    }
    const ok = await act(k, 'api/v1/catalog/apps/install', body)
    // Token tidak disimpan di halaman sesudah terkirim.
    if (ok) setInputs(Object.fromEntries(Object.keys(inputs).map((k2) => [k2, ''])))
    if (ok) setDone({ name: name.trim(), port: webPort() })
    await onStarted()
  }
  const webP = app.ports.find((x) => x.web)
  const url = (p: number) => `${webP?.https ? 'https' : 'http'}://${location.hostname}:${p}`
  const fixed = app.ports.filter((p) => !p.env)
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

      {/* Yang akan dibuat di Docker — dibaca dari templatnya sendiri. */}
      <div className="grid gap-1.5 rounded-md border p-3 text-sm">
        <p className="font-medium">
          {tr(`Membuat ${app.services.length} container Docker`, `Creates ${app.services.length} Docker container${app.services.length > 1 ? 's' : ''}`)}
        </p>
        <p className="flex flex-wrap gap-1.5">
          {app.services.map((sv) => (
            <span key={sv} className="rounded border bg-muted/50 px-1.5 py-0.5 font-mono text-xs">
              {sv}
            </span>
          ))}
        </p>
        <p className="text-xs text-muted-foreground">
          {tr('Templat dari', 'Template from')}{' '}
          <a href={app.source} target="_blank" rel="noreferrer" className="inline-flex items-center gap-0.5 underline">
            {tr('contoh compose resmi', 'the official compose example')}
            <ExternalLink className="size-3" aria-hidden />
          </a>
          {tr(', versi image dipin.', ', image versions pinned.')}
        </p>
        {app.host_net ? (
          <p className="text-xs text-warn">
            {app.ports.length
              ? tr('Memakai jaringan host: port-nya langsung port server, tidak bisa diubah.', "Uses host networking: its ports are the server's own and cannot be changed.")
              : tr('Memakai jaringan host: menjangkau app lain lewat localhost, tanpa membuka port.', 'Uses host networking: reaches other apps via localhost, without opening ports.')}
          </p>
        ) : null}
        {app.docker_sock ? (
          <p className="text-xs text-warn">
            {tr(
              'Memakai socket Docker: siapa pun yang masuk ke app ini setara root di server. Jangan buka antarmukanya ke internet — LAN atau VPN saja.',
              'Uses the Docker socket: anyone who signs in to this app is effectively root on the server. Do not expose its interface to the internet — LAN or VPN only.',
            )}
          </p>
        ) : null}
        {app.privileged ? <p className="text-xs text-warn">{tr('Berjalan privileged (akses penuh ke perangkat host), seperti instalasi resminya.', 'Runs privileged (full access to host devices), as in its official install.')}</p> : null}
      </div>

      {app.notes?.map((n) => (
        <Alert key={n.id} tone="warn">
          {t(n)}
        </Alert>
      ))}
      <p className="text-sm">
        <span className="font-medium">{tr('Masuk pertama kali', 'First sign-in')}:</span> <span className="text-muted-foreground">{t(app.login)}</span>
      </p>
      {app.installed.length ? (
        <Note>
          {tr('Sudah terpasang sebagai', 'Already installed as')} {app.installed.map((i) => (i.manual ? `${i.stack} (${i.version}, ${tr('dipasang manual', 'installed manually')})` : i.stack)).join(', ')} — {tr('lihat tab Terpasang.', 'see the Installed tab.')}
        </Note>
      ) : null}

      {done ? (
        <Alert tone="muted" className="grid gap-2 text-foreground">
          <p>
            {tr(`Stack ${done.name} dibuat. Image sedang diunduh dan container dinyalakan — lognya di atas.`, `Stack ${done.name} created. Images are being pulled and containers started — the log is above.`)}
          </p>
          {done.port ? (
            <p>
              <a href={url(done.port)} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 font-medium underline">
                {tr('Buka', 'Open')} {app.name} ({url(done.port)})
                <ExternalLink className="size-3.5" aria-hidden />
              </a>
            </p>
          ) : null}
        </Alert>
      ) : cat.docker ? (
        <form className="grid gap-3 rounded-md border bg-muted/40 p-3 md:p-4" onSubmit={install}>
          <p className="text-sm font-semibold">
            {tr('Pasang', 'Install')} {app.name}
          </p>
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={tr('Nama stack', 'Stack name')} htmlFor={`an-${app.id}`}>
              <Input id={`an-${app.id}`} value={name} onChange={(e) => setName(e.target.value.toLowerCase())} autoCapitalize="off" spellCheck={false} required pattern="[a-z0-9][a-z0-9_\-]{0,47}" />
            </Field>
            <Field label={tr('Tempat', 'Location')} htmlFor={`ap-${app.id}`}>
              <Select id={`ap-${app.id}`} value={where} onChange={(e) => setWhere(e.target.value)}>
                {roots.map((r) => (
                  <option key={r.dataset} value={r.dataset}>
                    {r.dataset}/…{r.db_dir ? tr(' (DB ke db/)', ' (DB in db/)') : ''}
                  </option>
                ))}
                {cat.pools.map((p) => (
                  <option key={p} value={p}>
                    {p}/stacks/…
                  </option>
                ))}
                <option value="">{tr('folder biasa /srv/stacks', 'plain folder /srv/stacks')}</option>
              </Select>
            </Field>
            {app.ports
              .filter((p) => p.env)
              .map((p) => (
                <Field key={p.env} label={`Port ${t(p.label)}`} htmlFor={`ao-${app.id}-${p.env}`}>
                  <Input
                    id={`ao-${app.id}-${p.env}`}
                    type="number"
                    inputMode="numeric"
                    min={1024}
                    max={65535}
                    value={ports[p.env!]}
                    onChange={(e) => setPorts({ ...ports, [p.env!]: e.target.value })}
                    required
                  />
                </Field>
              ))}
            {(app.inputs ?? []).map((x) => (
              <Field key={x.env} label={t(x.label)} htmlFor={`ai-${app.id}-${x.env}`} help={t(x.hint)} className="sm:col-span-2">
                <Input
                  id={`ai-${app.id}-${x.env}`}
                  type={x.secret ? 'password' : 'text'}
                  autoComplete="off"
                  autoCapitalize="off"
                  spellCheck={false}
                  className="font-mono"
                  value={inputs[x.env] ?? ''}
                  onChange={(e) => setInputs({ ...inputs, [x.env]: e.target.value })}
                  required
                />
              </Field>
            ))}
          </div>
          {fixed.length ? (
            <p className="text-xs text-muted-foreground">
              {tr('Port tetap', 'Fixed ports')}:{' '}
              {fixed.map((p, i) => (
                <span key={`${p.port}${p.proto}`}>
                  {i ? ', ' : ''}
                  <span className="font-mono">
                    {p.port}/{protoLabel(p.proto)}
                  </span>{' '}
                  ({t(p.label)})
                </span>
              ))}
            </p>
          ) : null}
          <div className="grid gap-1 text-xs text-muted-foreground">
            {where ? (
              <>
                <p>
                  {tr('Dataset baru', 'New datasets')}: <span className="font-mono">{base}</span>
                </p>
                {app.subs.map((sb) => (
                  <p key={sb} className="pl-3 font-mono">
                    └ {subPath(sb)}
                  </p>
                ))}
              </>
            ) : (
              <p>
                {tr('Folder biasa — tanpa snapshot atau rollback sendiri.', 'Plain folder — no snapshots or rollback of its own.')} <span className="font-mono">{base}</span> ({app.subs.map(subName).join(', ')})
              </p>
            )}
          </div>
          {!where && cat.pools.length ? (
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
          if (i.manual) return <ManualRow key={`m-${i.stack}`} a={a} i={i} running={running} onStarted={onStarted} />
          return <AppRow key={i.stack} a={a} i={i} old={old} running={running} onUpdate={() => update(a, i)} />
        })}
      </ul>
    </Card>
  )
}

function AppRow({
  a,
  i,
  old,
  running,
  onUpdate,
}: {
  a: App;
  i: InstalledApp;
  old: boolean;
  running: boolean;
  onUpdate: () => void;
}) {
  const [bk, setBk] = useState(false);
  return (
    <li className="grid gap-3 py-2.5">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <Avatar tool={a} />
        <div className="grid min-w-0 flex-1 basis-48 gap-0.5">
          <span className="flex flex-wrap items-center gap-2 text-sm">
            <span className="font-semibold">{i.stack}</span>
            <span className="text-xs text-muted-foreground">
              {a.name}
              {i.root ? ` · ${i.root}` : i.pool ? ` · ${i.pool}` : ""} ·{" "}
              {i.running}/{i.total} {tr("jalan", "running")}
            </span>
          </span>
          <span className="flex flex-wrap items-center gap-x-1.5 font-mono text-xs text-muted-foreground">
            {old ? (
              <>
                {i.version}{" "}
                <ArrowUpCircle
                  className="size-3.5 text-warn"
                  aria-label={tr("ke", "to")}
                />{" "}
                <span className="text-foreground">{a.version}</span>
              </>
            ) : (
              <>
                <CheckIcon className="size-3.5" aria-hidden /> {i.version}
              </>
            )}
          </span>
        </div>
        <a
          href="#stack"
          className="text-sm text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
        >
          Stack
        </a>
        <BackupToggle open={bk} setOpen={setBk} />
        {old && !running ? (
          <ActBtn
            root
            label={tr("Perbarui…", "Update…")}
            k={`app.update ${i.stack}`}
            onClick={onUpdate}
          />
        ) : null}
      </div>
      {bk ? <AppBackup a={a} i={i} /> : null}
    </li>
  );
}

function BackupToggle({
  open,
  setOpen,
}: {
  open: boolean;
  setOpen: (b: boolean) => void;
}) {
  return (
    <Button
      size="sm"
      variant={open ? "secondary" : "outline"}
      onClick={() => setOpen(!open)}
      aria-expanded={open}
    >
      {tr("Backup…", "Backup…")}
    </Button>
  );
}

/* 12C: Postgres app lewat pg_dumpall, .env + compose + folder data sebagai
   satu sumber berkas. Folder media besar tidak dicentang bawaan: kuota. */
interface AppBackupPlan {
  error?: string;
  stack: string;
  configured: boolean;
  pg_name: string;
  file_name: string;
  pg: { container: string; in: boolean }[];
  paths: { path: string; big?: boolean; in: boolean }[];
  no_dir?: boolean;
}

function AppBackup({ a, i }: { a: App; i: InstalledApp }) {
  const { act } = useAdmin();
  const [p, setP] = useState<AppBackupPlan | null>(null);
  const [err, setErr] = useState("");
  const [pg, setPg] = useState<string[]>([]);
  const [paths, setPaths] = useState<string[]>([]);
  const load = async () => {
    try {
      const r = await getJSON<AppBackupPlan>(
        `api/v1/catalog/apps/backup?stack=${encodeURIComponent(i.stack)}&app=${encodeURIComponent(a.id)}`,
      );
      if (r.error) return setErr(r.error);
      setErr("");
      setP(r);
      setPg(r.pg.map((x) => x.container));
      const anyIn = r.paths.some((x) => x.in);
      setPaths(
        r.paths.filter((x) => (anyIn ? x.in : !x.big)).map((x) => x.path),
      );
    } catch (e) {
      setErr((e as Error).message);
    }
  };
  useEffect(() => {
    void load();
  }, [i.stack]);
  if (err) return <Alert tone="warn">{err}</Alert>;
  if (!p) return <Note>{tr("Memeriksa…", "Checking…")}</Note>;
  if (!p.configured)
    return (
      <Note>
        {tr(
          "Backup bawaan belum disiapkan. Siapkan dulu di ",
          "The built-in backup is not set up yet. Set it up first in ",
        )}
        <a href="#db" className="underline">
          Database &amp; backup
        </a>
        .
      </Note>
    );
  const allIn =
    p.pg.every((x) => x.in) &&
    p.paths.filter((x) => paths.includes(x.path)).every((x) => x.in) &&
    (p.pg.length > 0 || paths.length > 0);
  const toggle = (list: string[], set: (l: string[]) => void, v: string) =>
    set(list.includes(v) ? list.filter((x) => x !== v) : [...list, v]);
  const k = `app.backup ${i.stack}`;
  const save = async () => {
    if (
      await act(k, "api/v1/catalog/apps/backup", {
        stack: i.stack,
        app: a.id,
        containers: pg,
        paths,
      })
    )
      await load();
  };
  return (
    <div className="grid gap-3 rounded-md border p-3 text-sm">
      {p.pg.length ? (
        <div className="grid gap-1.5">
          <span className="font-medium">
            Postgres{" "}
            <span className="font-normal text-muted-foreground">
              —{" "}
              {tr(
                "dump tiap malam (pg_dumpall)",
                "dumped nightly (pg_dumpall)",
              )}
            </span>
          </span>
          {p.pg.map((x) => (
            <Check
              key={x.container}
              checked={pg.includes(x.container)}
              onChange={() => toggle(pg, setPg, x.container)}
              label={
                <span className="font-mono text-xs">
                  {x.container}
                  {x.in ? (
                    <Badge variant="secondary" className="ml-2">
                      {tr("sudah masuk", "included")}
                    </Badge>
                  ) : null}
                </span>
              }
            />
          ))}
        </div>
      ) : null}
      {p.paths.length ? (
        <div className="grid gap-1.5">
          <span className="font-medium">
            {tr("Berkas", "Files")}{" "}
            <span className="font-normal text-muted-foreground">
              — {tr(`sumber "${p.file_name}"`, `source "${p.file_name}"`)}
            </span>
          </span>
          {p.paths.map((x) => (
            <Check
              key={x.path}
              checked={paths.includes(x.path)}
              onChange={() => toggle(paths, setPaths, x.path)}
              label={
                <span className="font-mono text-xs">
                  {x.path}
                  {x.in ? (
                    <Badge variant="secondary" className="ml-2">
                      {tr("sudah masuk", "included")}
                    </Badge>
                  ) : null}
                  {x.big ? (
                    <Badge variant="outline" className="ml-2">
                      {tr("media — bisa besar", "media — can be large")}
                    </Badge>
                  ) : null}
                </span>
              }
            />
          ))}
          {paths.some((x) => p.paths.find((y) => y.path === x)?.big) ? (
            <Alert tone="warn">
              {tr(
                "Folder media bisa jauh lebih besar dari kuota tujuan (R2/B2 gratis 10 GB). Penjaga kuota akan memangkas retensi sampai hanya 3 harian, lalu backup tetap melewati batas. Pastikan ukurannya muat.",
                "Media folders can be far larger than the destination quota (free R2/B2: 10 GB). The quota guard trims retention down to 3 dailies, and backups still exceed the limit. Make sure it fits.",
              )}
            </Alert>
          ) : null}
        </div>
      ) : null}
      {p.no_dir ? (
        <Note>
          {tr(
            "Folder app ini tidak diketahui (proyeknya belum dikelola di Stack), jadi hanya Postgres yang bisa ditawarkan.",
            "This app's folder is unknown (its project isn't managed under Stack), so only Postgres can be offered.",
          )}
        </Note>
      ) : null}
      {!p.pg.length && !p.paths.length ? (
        <Note>
          {tr(
            "Tidak ada yang bisa dibackup dari app ini.",
            "Nothing to back up for this app.",
          )}
        </Note>
      ) : (
        <BtnRow>
          <ActBtn
            root
            label={
              allIn
                ? tr("Simpan ulang", "Save again")
                : tr("Masukkan ke backup", "Add to backup")
            }
            k={k}
            onClick={save}
          />
        </BtnRow>
      )}
    </div>
  );
}

/* App yang dipasang di luar katalog. "Perbarui versi" hanya mengganti versi
   image app itu sendiri di tempat versinya ditulis (.env atau compose);
   compose, pendamping (Postgres, …), dan data tidak disentuh. */
interface ImageLine {
  line: number
  image: string
  repo: string
  var?: string
  cur: string
  own?: boolean
  new?: string
}
interface ManualPlan {
  error?: string
  app: string
  plan: {
    stack: string
    dir: string
    file: string
    lines: ImageLine[]
    env_edits?: Record<string, string>
    line_edits?: Record<string, string>
    from: string[]
    to: string
    changed: boolean
    snapshots: string[]
    skipped?: { dataset: string; why: string; paths?: string[] }[]
    last?: { at: string; from: string[]; to: string; snapshots: string[]; gone?: string[] }
  }
  major: boolean
  checks: { block?: boolean; msg: Text }[]
  passed: number
  blocked?: string
  companions: { image: string; catalog?: string }[]
  upgrade?: string
  release: string
}

function ManualRow({ a, i, running, onStarted }: { a: App; i: InstalledApp; running: boolean; onStarted: () => Promise<void> }) {
  const old = i.version !== a.version
  const [open, setOpen] = useState(false)
  const [bk, setBk] = useState(false)
  return (
    <li className="grid gap-3 py-2.5">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <Avatar tool={a} />
        <div className="grid min-w-0 flex-1 basis-48 gap-0.5">
          <span className="flex flex-wrap items-center gap-2 text-sm">
            <span className="font-semibold">{i.stack}</span>
            <Badge variant="outline">{tr('dipasang manual', 'installed manually')}</Badge>
            <span className="text-xs text-muted-foreground">
              {a.name} · {i.running}/{i.total} {tr('jalan', 'running')}
            </span>
          </span>
          <span className="flex flex-wrap items-center gap-x-1.5 font-mono text-xs text-muted-foreground">
            {old ? (
              <>
                {i.version || '?'} <ArrowUpCircle className="size-3.5 text-warn" aria-label={tr('ke', 'to')} /> <span className="text-foreground">{a.version}</span>
              </>
            ) : (
              <>
                <CheckIcon className="size-3.5" aria-hidden /> {i.version}
              </>
            )}
          </span>
          {!i.managed ? (
            <span className="text-xs text-muted-foreground">
              {tr('Untuk memperbarui dari sini, kelola dulu proyeknya: ', 'To update it from here, manage its project first: ')}
              <a href="#stack" className="underline">
                {tr('Stack → Akar stack', 'Stack → Stack roots')}
              </a>
              .
            </span>
          ) : null}
        </div>
        {i.managed ? (
          <>
            <a href="#stack" className="text-sm text-muted-foreground underline-offset-2 hover:text-foreground hover:underline">
              Stack
            </a>
            <Button size="sm" variant={open ? 'secondary' : 'outline'} onClick={() => setOpen(!open)} aria-expanded={open}>
              {old ? tr('Perbarui versi…', 'Update version…') : tr('Pembaruan…', 'Updates…')}
            </Button>
          </>
        ) : null}
        <BackupToggle open={bk} setOpen={setBk} />
      </div>
      {bk ? <AppBackup a={a} i={i} /> : null}
      {open ? <ManualUpdate a={a} i={i} running={running} onStarted={onStarted} /> : null}
    </li>
  )
}

function ManualUpdate({ a, i, running, onStarted }: { a: App; i: InstalledApp; running: boolean; onStarted: () => Promise<void> }) {
  const { act } = useAdmin()
  const [mp, setMp] = useState<ManualPlan | null>(null)
  const [err, setErr] = useState('')
  const [readOk, setReadOk] = useState(false)
  const [unsnapOk, setUnsnapOk] = useState(false)
  const load = async () => {
    try {
      const r = await getJSON<ManualPlan>(`api/v1/catalog/apps/manual?stack=${encodeURIComponent(i.stack)}&app=${encodeURIComponent(a.id)}`)
      if (r.error) setErr(r.error)
      else {
        setMp(r)
        setErr('')
      }
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  useEffect(() => {
    void load()
  }, [i.stack, i.version])
  const k = `app.manual-update ${i.stack}`
  const kr = `app.manual-rollback ${i.stack}`
  const run = async () => {
    await act(k, 'api/v1/catalog/apps/manual-update', { stack: i.stack, app: a.id, major_ok: readOk, unsnap_ok: unsnapOk })
    await onStarted()
    await load()
  }
  const rollback = async () => {
    const last = mp?.plan.last
    if (!last) return
    await act(kr, 'api/v1/catalog/apps/manual-rollback', { stack: i.stack }, {
      title: tr(`Kembalikan ${i.stack} ke ${last.from.join(', ')}?`, `Roll ${i.stack} back to ${last.from.join(', ')}?`),
      text: tr(
        `Stack dihentikan, dataset diputar balik ke snapshot sebelum pembaruan (${last.snapshots.join(', ') || 'tidak ada'}), dan berkas lama dikembalikan. Semua yang terjadi di app sejak ${last.at} hilang, termasuk snapshot yang dibuat sesudahnya.`,
        `The stack is stopped, datasets are rolled back to the pre-update snapshot (${last.snapshots.join(', ') || 'none'}), and the old files restored. Everything that happened in the app since ${last.at} is lost, including snapshots taken afterwards.`,
      ),
      okLabel: tr('Kembalikan', 'Roll back'),
    })
    await onStarted()
    await load()
  }
  if (err) return <Alert tone="warn">{err}</Alert>
  if (!mp) return <Note>{tr('Memeriksa compose…', 'Checking the compose file…')}</Note>
  const p = mp.plan
  const where = [
    ...Object.entries(p.env_edits ?? {}).map(([kk, v]) => `.env: ${kk}=${v}`),
    ...Object.entries(p.line_edits ?? {}).map(([n, img]) => `${p.file} ${tr('baris', 'line')} ${n}: ${img}`),
  ]
  return (
    <div className="grid gap-3 rounded-md border bg-muted/40 p-3 text-sm md:p-4">
      <p className="font-semibold">
        {p.changed ? `${p.from.join(', ')} → ${p.to}` : tr(`Sudah ${p.to}`, `Already ${p.to}`)}
        {mp.major ? <Badge variant="warn" className="ml-2">{tr('versi mayor', 'major version')}</Badge> : null}
      </p>

      {p.changed ? (
        <div className="grid gap-1">
          <p className="font-medium">{tr('Yang diubah — hanya ini:', 'What changes — only this:')}</p>
          {where.map((w) => (
            <p key={w} className="pl-3 font-mono text-xs">
              {w}
            </p>
          ))}
        </div>
      ) : null}

      <div className="grid gap-1">
        <p className="font-medium">{tr('Image', 'Images')}</p>
        {p.lines
          .filter((l) => l.own)
          .map((l) => (
            <p key={l.line} className="pl-3 font-mono text-xs">
              {l.repo}: {l.cur} → <span className="text-foreground">{l.new}</span>
            </p>
          ))}
        {mp.companions.map((c) => (
          <p key={c.image} className="pl-3 text-xs text-muted-foreground">
            <span className="font-mono">{c.image}</span> — {tr('tetap', 'unchanged')}
            {c.catalog ? tr(` (templat katalog memakai ${c.catalog}; yang terpasang dibiarkan)`, ` (the catalog template uses ${c.catalog}; the installed one is kept)`) : ''}
          </p>
        ))}
      </div>

      {mp.major || mp.checks.length ? (
        <div className="grid gap-1">
          <p className="font-medium">{mp.major ? tr('Pemeriksaan lompat versi mayor', 'Major version checks') : tr('Pemeriksaan', 'Checks')}</p>
          {mp.checks.map((c) => (
            <p key={c.msg.id} className={cn('pl-3 text-xs', c.block ? 'text-crit' : 'text-warn')}>
              {c.block ? '✗' : '!'} {t(c.msg)}
            </p>
          ))}
          {mp.passed ? <p className="pl-3 text-xs text-muted-foreground">✓ {tr(`${mp.passed} pemeriksaan lolos`, `${mp.passed} checks passed`)}</p> : null}
          {mp.upgrade ? (
            <p className="pl-3 text-xs">
              <a href={mp.upgrade} target="_blank" rel="noreferrer" className="inline-flex items-center gap-0.5 underline">
                {tr('Panduan upgrade resmi', 'Official upgrade guide')}
                <ExternalLink className="size-3" aria-hidden />
              </a>{' '}
              ·{' '}
              <a href={mp.release} target="_blank" rel="noreferrer" className="inline-flex items-center gap-0.5 underline">
                {tr('catatan rilis', 'release notes')}
                <ExternalLink className="size-3" aria-hidden />
              </a>
            </p>
          ) : null}
        </div>
      ) : null}

      <div className="grid gap-1">
        <p className="font-medium">{tr('Sebelum dinyalakan', 'Before it starts')}</p>
        <p className="pl-3 text-xs text-muted-foreground">
          {tr('Image baru ditarik dulu (gagal = tidak ada yang berubah), stack dihentikan, lalu snapshot:', 'New images are pulled first (failure = nothing changes), the stack is stopped, then snapshots:')}{' '}
          <span className="font-mono">{p.snapshots.length ? p.snapshots.join(', ') : tr('tidak ada dataset ZFS', 'no ZFS datasets')}</span>
        </p>
        {p.skipped?.length ? (
          <Alert tone="warn" className="grid gap-1.5">
            {p.skipped.map((x) => (
              <p key={x.dataset}>
                {tr('Tidak ikut snapshot', 'Not snapshotted')}: <span className="font-mono">{(x.paths ?? []).join(', ') || x.dataset}</span> —{' '}
                {tr(`ada di dataset ${x.dataset} (${x.why}).`, `it lives in dataset ${x.dataset} (${x.why}).`)}{' '}
                <a href={`#dataset/${x.dataset}`} className="underline">
                  {tr('Jadikan dataset sendiri', 'Make it its own dataset')}
                </a>{' '}
                {tr('dulu supaya ikut snapshot dan bisa dikembalikan.', 'first so it is snapshotted and can be rolled back.')}
              </p>
            ))}
          </Alert>
        ) : null}
        <p className="pl-3 text-xs text-muted-foreground">{tr('Berkas lama disalin (.issboard-pre-update-…), dan tombol Kembalikan muncul di sini.', 'Old files are copied (.issboard-pre-update-…), and a Roll back button appears here.')}</p>
      </div>

      {mp.blocked ? <Alert tone="warn">{mp.blocked}</Alert> : null}
      {p.last ? (
        <Alert tone="muted" className="grid gap-2 text-foreground">
          <p>
            {tr(`Pembaruan terakhir ${p.last.from.join(', ')} → ${p.last.to} (${p.last.at}).`, `Last update ${p.last.from.join(', ')} → ${p.last.to} (${p.last.at}).`)}
          </p>
          {p.last.gone?.length ? (
            <p className="text-muted-foreground">
              {tr(
                `Tidak bisa dikembalikan lagi: snapshot sebelum pembaruan sudah dihapus (${p.last.gone.join(', ')}), biasanya oleh aturan umur snapshot di Pengaturan. Kembali ke versi lama sekarang harus lewat backup.`,
                `Can no longer be rolled back: the pre-update snapshot was deleted (${p.last.gone.join(', ')}), usually by the snapshot age rule in Settings. Going back to the old version now needs a backup.`,
              )}
            </p>
          ) : !running ? (
            <BtnRow>
              <ActBtn root danger label={tr(`Kembalikan ke ${p.last.from.join(', ')}…`, `Roll back to ${p.last.from.join(', ')}…`)} k={kr} onClick={rollback} />
            </BtnRow>
          ) : null}
        </Alert>
      ) : null}

      {p.changed && !mp.blocked ? (
        <>
          {mp.major ? <Check label={tr('Saya sudah membaca panduan upgrade dan catatan rilisnya', 'I have read the upgrade guide and release notes')} checked={readOk} onChange={(e) => setReadOk(e.target.checked)} /> : null}
          {p.skipped?.length ? <Check label={tr('Lanjut walau data di atas tidak ikut snapshot (tidak bisa dikembalikan otomatis)', 'Continue even though the data above is not snapshotted (cannot be rolled back automatically)')} checked={unsnapOk} onChange={(e) => setUnsnapOk(e.target.checked)} /> : null}
          <BtnRow>
            {running ? (
              <Note>{tr('Pekerjaan stack lain sedang berjalan — tunggu selesai.', 'Another stack job is running — wait for it to finish.')}</Note>
            ) : (
              (mp.major && !readOk) || (!!p.skipped?.length && !unsnapOk) ? (
                <Button size="sm" disabled>
                  {tr(`Perbarui ke ${p.to}`, `Update to ${p.to}`)}
                </Button>
              ) : (
                <ActBtn root variant="default" label={tr(`Perbarui ke ${p.to}`, `Update to ${p.to}`)} k={k} onClick={run} />
              )
            )}
          </BtnRow>
        </>
      ) : null}
    </div>
  )
}

