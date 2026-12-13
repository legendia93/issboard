import { ArrowUpCircle, Check as CheckIcon, X } from 'lucide-react'
import { useRef, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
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
interface Catalog {
  categories: { id: string; title: Text }[]
  tools: Tool[]
  error?: string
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
  const [tab, setTab] = useState<'tools' | 'installed'>('tools')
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

  return (
    <>
      <SectionHead title={tr('Katalog', 'Catalog')}>
        {tr('Alat sistem pilihan yang tinggal dipasang. Tiap pemasangan disimulasikan dulu, sama seperti menu Paket (APT).', 'Hand-picked system tools, ready to install. Every install is simulated first, just like the Packages (APT) menu.')}
      </SectionHead>
      <div className="grid gap-4">
        {job && job.state !== 'none' ? (
          <Card className="p-4 md:p-5">
            <JobLog job={job} title={tr('Pekerjaan APT', 'APT job')} />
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
              <TabBtn on={tab === 'installed'} onClick={() => setTab('installed')}>
                {tr('Terpasang', 'Installed')}
                <span className="ml-1.5 tabular-nums text-muted-foreground">{installed.length}</span>
                {updates.length ? <span className="ml-1.5 inline-block size-2 rounded-full bg-warn" aria-label={tr(`${updates.length} pembaruan`, `${updates.length} updates`)} /> : null}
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
            ) : (
              <Installed tools={installed} updates={updates} running={running} onAsk={ask} catTitle={catTitle}>
                {planView('installed')}
              </Installed>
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
function Avatar({ tool, big }: { tool: Tool; big?: boolean }) {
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
