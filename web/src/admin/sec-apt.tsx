import { Search } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Check, Input } from '@/components/ui/form'
import { getJSON, usePoll } from '@/lib/api'
import { relTime } from '@/lib/format'
import { useAdmin } from './ctx'
import { useJob } from './steps'
import { ActBtn, BtnRow, InlineFold, Note } from './ui'
import { tr } from '@/lib/i18n'

export interface Pkg {
  name: string
  from?: string
  to?: string
  security?: boolean
}
interface AptState {
  distro: string
  debian: boolean
  updated?: string
  upgradable: Pkg[]
  new: Pkg[]
  kept?: string[]
  security: number
  reboot: boolean
  reboot_pkgs?: string[]
  unattended: { installed: boolean; enabled: boolean; mode?: string }
  components?: { name: string; on: boolean }[]
  busy?: string
  errors?: string[]
}
export interface Plan {
  op: string
  packages?: string[]
  install: Pkg[]
  upgrade: Pkg[]
  remove: Pkg[]
  kept?: string[]
  blocked?: string[]
  download?: string
  space?: string
}
interface Hit {
  name: string
  desc: string
  installed?: string
  candidate?: string
}
export type PlanReq = { op: string; pkgs: string[]; where: string }

export const OP_LABEL: Record<string, string> = { upgrade: 'Upgrade', 'full-upgrade': 'Full-upgrade', 'upgrade-some': tr('Upgrade pilihan', 'Selected upgrade'), install: tr('Pasang', 'Install'), remove: tr('Hapus', 'Remove') }

/* Paket (APT) — fase 10A; sejak 13 Desember 2026 bagian dari Katalog (tab
   Pembaruan dan Cari paket). Semua yang mengubah paket disimulasikan dulu dan
   rencananya ditampilkan; tombol Jalankan baru muncul setelah itu. Satu job
   apt pada satu waktu — useApt memegang keadaan, rencana, dan job itu untuk
   seluruh Katalog (alat sistem memakai jalur yang sama). */
export type AptCtl = ReturnType<typeof useApt>

export function useApt(onDone?: () => void) {
  const { act } = useAdmin()
  const [st, setSt] = useState<AptState | null>(null)
  const [err, setErr] = useState('')
  const [preq, setPreq] = useState<PlanReq | null>(null)
  const [plan, setPlan] = useState<Plan | null>(null)
  const [planErr, setPlanErr] = useState('')

  const load = async () => {
    try {
      setSt(await getJSON<AptState>('api/v1/apt'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(load, 60000)
  const { job, reload: reloadJob } = useJob('apt', () => {
    void load()
    onDone?.()
  })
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
  const planView = (where: string) => (preq?.where === where ? <PlanPanel req={preq} plan={plan} err={planErr} onRun={run} onClose={close} /> : null)
  return { st, err, load, job, reloadJob, running, ask, close, planView }
}

/* Tab Pembaruan: daftar upgrade (dicentang), pembaruan otomatis, komponen repo. */
export function AptUpdates({ a }: { a: AptCtl }) {
  const { act } = useAdmin()
  const { st, err, running, ask, planView, reloadJob } = a
  // Upgrade pilihan: bawaan semua tercentang. Daftar baru (sesudah update
  // atau upgrade) = centang ulang semua.
  const [sel, setSel] = useState<Set<string>>(new Set())
  const upKey = st?.upgradable.map((p) => p.name).join(' ') ?? ''
  useEffect(() => setSel(new Set(upKey ? upKey.split(' ') : [])), [upKey])
  const update = async () => {
    await act('apt.update', 'api/v1/apt/update', null)
    await reloadJob()
  }
  return (
    <>
      <AptAlerts a={a} />
      {err || !st ? null : (
        <>
            <Card className="grid gap-4 p-4 md:p-5">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="grid gap-0.5">
                  <h2 className="text-base font-semibold tracking-tight">{tr('Pembaruan', 'Updates')}</h2>
                  <p className="text-sm text-muted-foreground">
                    {st.distro} · {tr('daftar paket', 'package list')} {st.updated ? tr(`diperbarui ${relTime(st.updated)}`, `refreshed ${relTime(st.updated)}`) : tr('belum pernah diperbarui', 'never refreshed')}
                  </p>
                </div>
                <ActBtn root label={tr('Perbarui daftar', 'Refresh list')} k="apt.update" onClick={update} />
              </div>
              {st.reboot ? (
                <Alert tone="warn">
                  {tr('Server perlu reboot', 'Server needs a reboot')}{st.reboot_pkgs?.length ? ` (${st.reboot_pkgs.join(', ')})` : ''}.{' '}
                  <a href="#reboot" className="underline">
                    {tr('Jadwalkan reboot', 'Schedule reboot')}
                  </a>
                </Alert>
              ) : null}
              {st.upgradable.length ? (
                <>
                  <p className="text-sm">
                    <b>{st.upgradable.length}</b> {tr('paket bisa di-upgrade', 'packages can be upgraded')}
                    {st.security ? (
                      <>
                        {' '}
                        · <Badge variant="warn">{st.security} {tr('keamanan', 'security')}</Badge>
                      </>
                    ) : null}
                    {st.new.length ? tr(` · ${st.new.length} paket baru ikut terpasang`, ` · ${st.new.length} new packages pulled in`) : ''}
                  </p>
                  <PkgList pkgs={st.upgradable} sel={running ? undefined : sel} onSel={setSel} />
                </>
              ) : (
                <Note>{tr('Semua paket sudah versi terbaru dari daftar yang ada. Perbarui daftar untuk memeriksa lagi.', 'All packages are at the latest version in the current list. Refresh the list to check again.')}</Note>
              )}
              {st.kept?.length ? (
                <Note>
                  {tr('Ditahan (butuh full-upgrade karena menambah/menghapus paket lain):', 'Held back (needs full-upgrade because it adds/removes other packages):')} <span className="font-mono">{st.kept.join(' ')}</span>
                </Note>
              ) : null}
              {!running && (st.upgradable.length || st.kept?.length) ? (
                <BtnRow>
                  {st.upgradable.length && sel.size === st.upgradable.length ? (
                    <ActBtn root variant="default" label="Upgrade…" k="apt upgrade" onClick={() => ask({ op: 'upgrade', pkgs: [], where: 'upgrade' })} />
                  ) : st.upgradable.length && sel.size ? (
                    <ActBtn
                      root
                      variant="default"
                      label={tr(`Upgrade ${sel.size} terpilih…`, `Upgrade ${sel.size} selected…`)}
                      k="apt upgrade-some"
                      onClick={() => ask({ op: 'upgrade-some', pkgs: st.upgradable.map((p) => p.name).filter((n) => sel.has(n)), where: 'upgrade' })}
                    />
                  ) : st.upgradable.length ? (
                    <Note>{tr('Centang paket yang mau di-upgrade.', 'Tick the packages to upgrade.')}</Note>
                  ) : null}
                  {st.kept?.length ? (
                    <ActBtn root label="Full-upgrade…" k="apt full-upgrade" onClick={() => ask({ op: 'full-upgrade', pkgs: [], where: 'upgrade' })} />
                  ) : null}
                </BtnRow>
              ) : null}
              {planView('upgrade')}
            </Card>

            <AutoUpdate st={st} running={running} onStart={reloadJob} />

            {st.components?.length ? <Components st={st} running={running} onStart={reloadJob} /> : null}
        </>
      )}
    </>
  )
}

/* Tab Cari paket: paket di luar rak Alat sistem. */
export function AptSearch({ a }: { a: AptCtl }) {
  return (
    <>
      <AptAlerts a={a} />
      <PkgSearch onPlan={(op, name) => a.ask({ op, pkgs: [name], where: 'pkg' })} disabled={a.running}>
        {a.planView('pkg')}
      </PkgSearch>
    </>
  )
}

function AptAlerts({ a }: { a: AptCtl }) {
  const { st, err, running } = a
  return (
    <>
      {st?.busy && !running ? <Alert tone="warn">{st.busy} — {tr('tombol APT menunggu sampai selesai.', 'APT buttons wait until it finishes.')}</Alert> : null}
      {err ? <Alert tone="warn">{tr('Keadaan APT gagal dimuat', 'Failed to load APT state')}: {err}</Alert> : !st ? <Note>{tr('Memuat…', 'Loading…')}</Note> : null}
      {st?.errors?.map((e) => (
        <Alert key={e} tone="warn">
          {e}
        </Alert>
      ))}
    </>
  )
}

function PkgList({ pkgs, sel, onSel }: { pkgs: Pkg[]; sel?: Set<string>; onSel?: (s: Set<string>) => void }) {
  const toggle = (n: string, on: boolean) => {
    if (!sel || !onSel) return
    const next = new Set(sel)
    if (on) next.add(n)
    else next.delete(n)
    onSel(next)
  }
  const text = (p: Pkg) => (
    <span className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5">
      <span className="font-mono font-medium">{p.name}</span>
      {p.security ? <Badge variant="warn">{tr('keamanan', 'security')}</Badge> : null}
      <span className="min-w-0 break-all font-mono text-xs text-muted-foreground">
        {p.from ? `${p.from} → ` : ''}
        {p.to}
      </span>
    </span>
  )
  const row = (p: Pkg) => (
    <li key={p.name} className="py-1 text-sm">
      {sel ? <Check label={text(p)} checked={sel.has(p.name)} onChange={(e) => toggle(p.name, e.target.checked)} /> : <span className="block py-0.5">{text(p)}</span>}
    </li>
  )
  const all = sel && sel.size === pkgs.length
  const secOnly = pkgs.filter((p) => p.security).map((p) => p.name)
  // Keamanan dulu: yang paling perlu dilihat.
  const sorted = [...pkgs].sort((a, b) => Number(!!b.security) - Number(!!a.security))
  const head = sorted.slice(0, 8)
  const rest = sorted.slice(8)
  return (
    <div>
      {sel && onSel && pkgs.length > 1 ? (
        <div className="flex flex-wrap gap-x-3 gap-y-1 pb-1 text-xs">
          <button type="button" className="text-muted-foreground underline-offset-2 hover:text-foreground hover:underline" onClick={() => onSel(all ? new Set() : new Set(pkgs.map((p) => p.name)))}>
            {all ? tr('Kosongkan', 'Clear all') : tr('Pilih semua', 'Select all')}
          </button>
          {secOnly.length && secOnly.length < pkgs.length ? (
            <button type="button" className="text-muted-foreground underline-offset-2 hover:text-foreground hover:underline" onClick={() => onSel(new Set(secOnly))}>
              {tr('Keamanan saja', 'Security only')}
            </button>
          ) : null}
        </div>
      ) : null}
      <ul className="divide-y">{head.map(row)}</ul>
      {rest.length ? (
        <InlineFold label={tr(`${rest.length} lainnya`, `${rest.length} more`)}>
          <ul className="divide-y">{rest.map(row)}</ul>
        </InlineFold>
      ) : null}
    </div>
  )
}

/* Rencana hasil simulasi: apa yang dipasang, di-upgrade, dan DIHAPUS. Paket
   yang terlindung membuat rencana ditolak — tanpa tombol Jalankan. */
export function PlanPanel({ req, plan, err, onRun, onClose }: { req: PlanReq; plan: Plan | null; err: string; onRun: () => void; onClose: () => void }) {
  const { busy } = useAdmin()
  const what = `${OP_LABEL[req.op]}${req.pkgs.length ? ' ' + req.pkgs.join(' ') : ''}`
  if (err)
    return (
      <Alert tone="warn" className="grid gap-2">
        <p>
          {what}: {err}
        </p>
        <div>
          <Button size="sm" variant="outline" onClick={onClose}>
            {tr('Tutup', 'Close')}
          </Button>
        </div>
      </Alert>
    )
  if (!plan) return <Note>{tr('Menyimulasikan', 'Simulating')} {what}…</Note>
  const empty = !plan.install.length && !plan.upgrade.length && !plan.remove.length
  const group = (title: string, pkgs: Pkg[], tone?: 'crit') =>
    pkgs.length ? (
      <div className="grid gap-1">
        <p className={tone ? 'text-sm font-medium text-crit' : 'text-sm font-medium'}>
          {title} ({pkgs.length})
        </p>
        <p className="break-words font-mono text-xs text-muted-foreground">{pkgs.map((p) => p.name).join('  ')}</p>
      </div>
    ) : null
  return (
    <div className="grid gap-3 rounded-md border bg-muted/40 p-3 md:p-4">
      <p className="text-sm font-semibold">{tr('Rencana', 'Plan')}: {what}</p>
      {empty ? <Note>{tr('Tidak ada yang berubah.', 'Nothing changes.')}</Note> : null}
      {group(tr('Dihapus', 'Removed'), plan.remove, 'crit')}
      {group(tr('Dipasang baru', 'Newly installed'), plan.install)}
      {group(tr('Di-upgrade', 'Upgraded'), plan.upgrade)}
      {plan.kept?.length ? <Note>{tr('Tetap ditahan', 'Still held back')}: {plan.kept.join(' ')}</Note> : null}
      {plan.download || plan.space ? (
        <Note>
          {plan.download ? tr(`Unduh ${plan.download}. `, `Download ${plan.download}. `) : ''}
          {plan.space ? tr(`Sesudahnya: ${plan.space}.`, `Afterwards: ${plan.space}.`) : ''}
        </Note>
      ) : null}
      {plan.blocked?.length ? (
        <Alert tone="crit">
          {tr('Ditolak — paket ini tidak dihapus dari halaman ini', 'Refused — these packages are not removed from this page')}: {plan.blocked.join('; ')}.
        </Alert>
      ) : null}
      <BtnRow>
        {!plan.blocked?.length && !empty ? (
          <ActBtn root variant={plan.remove.length ? undefined : 'default'} danger={plan.remove.length > 0} label={`${tr('Jalankan', 'Run')} ${OP_LABEL[req.op].toLowerCase()}`} k={`apt ${req.op}`} onClick={onRun} />
        ) : null}
        <Button size="sm" variant="ghost" onClick={onClose} disabled={busy.has(`apt ${req.op}`)}>
          {tr('Batal', 'Cancel')}
        </Button>
      </BtnRow>
    </div>
  )
}

function PkgSearch({ onPlan, disabled, children }: { onPlan: (op: 'install' | 'remove', name: string) => void; disabled: boolean; children: React.ReactNode }) {
  const [q, setQ] = useState('')
  const [hits, setHits] = useState<Hit[] | null>(null)
  const [more, setMore] = useState(false)
  const [err, setErr] = useState('')
  const [loading, setLoading] = useState(false)
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const v = q.trim().toLowerCase()
    if (v.length < 2) return setErr(tr('Ketik minimal 2 huruf.', 'Type at least 2 letters.'))
    setLoading(true)
    setErr('')
    try {
      const r = await getJSON<{ hits: Hit[]; more?: boolean }>('api/v1/apt/search?q=' + encodeURIComponent(v))
      setHits(r.hits)
      setMore(!!r.more)
    } catch (x) {
      setErr((x as Error).message)
      setHits(null)
    } finally {
      setLoading(false)
    }
  }
  return (
    <Card className="grid gap-4 p-4 md:p-5">
      <div className="grid gap-0.5">
        <h2 className="text-base font-semibold tracking-tight">{tr('Cari & pasang paket', 'Search & install packages')}</h2>
        <p className="text-sm text-muted-foreground">{tr('Dari repositori yang aktif di host ini. Paket penting sistem (SSH, ZFS, Docker, kernel yang berjalan) tidak bisa dihapus dari sini.', 'From the repositories enabled on this host. Essential system packages (SSH, ZFS, Docker, the running kernel) cannot be removed here.')}</p>
      </div>
      <form className="flex max-w-xl gap-2" onSubmit={submit} role="search">
        <Input
          aria-label={tr('Nama atau kata kunci paket', 'Package name or keyword')}
          placeholder={tr('mis. htop, restic, nginx', 'e.g. htop, restic, nginx')}
          autoCapitalize="off"
          autoComplete="off"
          spellCheck={false}
          value={q}
          onChange={(e) => {
            setQ(e.target.value)
            setErr('')
          }}
        />
        <Button type="submit" variant="outline" aria-busy={loading || undefined}>
          <Search aria-hidden />
          {tr('Cari', 'Search')}
        </Button>
      </form>
      {err ? <p className="text-sm text-crit">{err}</p> : null}
      {hits && !hits.length ? <Note>{tr('Tidak ada paket yang cocok.', 'No matching packages.')}</Note> : null}
      {hits?.length ? (
        <ul className="divide-y rounded-md border">
          {hits.map((h) => (
            <li key={h.name} className="flex flex-wrap items-center gap-x-3 gap-y-1.5 px-3 py-2 text-sm">
              <div className="grid min-w-0 flex-1 basis-56 gap-0.5">
                <span className="flex flex-wrap items-center gap-2">
                  <span className="font-mono font-medium">{h.name}</span>
                  {h.installed ? <Badge variant="secondary">{tr('terpasang', 'installed')} {h.installed}</Badge> : h.candidate ? <Badge>{h.candidate}</Badge> : null}
                </span>
                <span className="text-xs text-muted-foreground">{h.desc}</span>
              </div>
              {disabled ? null : h.installed ? (
                <ActBtn root danger label={tr('Hapus…', 'Remove…')} k={`apt remove ${h.name}`} onClick={() => onPlan('remove', h.name)} />
              ) : h.candidate ? (
                <ActBtn root label={tr('Pasang…', 'Install…')} k={`apt install ${h.name}`} onClick={() => onPlan('install', h.name)} />
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {more ? <Note>{tr('Hasil dipotong — perjelas kata kuncinya.', 'Results truncated — refine the keyword.')}</Note> : null}
      {children}
    </Card>
  )
}

const MODES = [
  { id: 'off', label: tr('Mati', 'Off') },
  { id: 'security', label: tr('Keamanan saja', 'Security only') },
  { id: 'all', label: tr('Semua pembaruan stabil', 'All stable updates') },
] as const

function AutoUpdate({ st, running, onStart }: { st: AptState; running: boolean; onStart: () => Promise<void> }) {
  const { act } = useAdmin()
  const u = st.unattended
  const cur = !u.installed || !u.enabled ? 'off' : u.mode || ''
  const now = !u.installed
    ? tr('Belum terpasang — memilih mode akan memasangnya.', 'Not installed — choosing a mode installs it.')
    : !u.enabled
      ? tr('Mati.', 'Off.')
      : u.mode === 'security'
        ? tr('Nyala: pembaruan keamanan saja.', 'On: security updates only.')
        : u.mode === 'all'
          ? tr('Nyala: semua pembaruan stabil.', 'On: all stable updates.')
          : tr('Nyala dengan aturan bawaan distro.', "On with the distro's default rules.")
  const set = async (mode: string) => {
    await act(`apt.unattended ${mode}`, 'api/v1/apt/unattended', { mode })
    await onStart()
  }
  return (
    <Card className="grid gap-3 p-4 md:p-5">
      <div className="grid gap-0.5">
        <h2 className="text-base font-semibold tracking-tight">{tr('Pembaruan otomatis', 'Automatic updates')}</h2>
        <p className="text-sm text-muted-foreground">{tr('unattended-upgrades memasang pembaruan tiap hari tanpa reboot.', 'unattended-upgrades installs updates daily without rebooting.')} {now}</p>
      </div>
      {running ? null : (
        <BtnRow>
          {MODES.map((m) => (
            <ActBtn key={m.id} root variant={cur === m.id ? 'default' : 'outline'} label={m.label} k={`apt.unattended ${m.id}`} onClick={() => set(m.id)} />
          ))}
        </BtnRow>
      )}
    </Card>
  )
}

const COMP_HINT: Record<string, string> = {
  contrib: tr('tempat ZFS di Debian', 'where ZFS lives on Debian'),
  'non-free-firmware': tr('firmware kartu jaringan, CPU, GPU', 'firmware for network cards, CPU, GPU'),
  'non-free': tr('driver & aplikasi berlisensi tertutup', 'closed-licence drivers & apps'),
}

function Components({ st, running, onStart }: { st: AptState; running: boolean; onStart: () => Promise<void> }) {
  const { act } = useAdmin()
  const on = async (c: string) => {
    await act(`apt.component ${c}`, 'api/v1/apt/component', { component: c }, {
      title: tr(`Nyalakan ${c}?`, `Enable ${c}?`),
      text: tr(`Komponen ${c} ditambahkan ke sumber Debian (berkas lama dicadangkan), lalu daftar paket diperbarui.`, `Component ${c} is added to the Debian sources (the old file is backed up), then the package list is refreshed.`),
      okLabel: tr('Nyalakan', 'Enable'),
    })
    await onStart()
  }
  return (
    <Card className="grid gap-3 p-4 md:p-5">
      <div className="grid gap-0.5">
        <h2 className="text-base font-semibold tracking-tight">{tr('Komponen repositori Debian', 'Debian repository components')}</h2>
        <p className="text-sm text-muted-foreground">{tr('Hanya komponen resmi Debian — bukan alamat repo bebas.', 'Official Debian components only — not arbitrary repo URLs.')}</p>
      </div>
      <ul className="divide-y">
        {st.components!.map((c) => (
          <li key={c.name} className="flex items-center gap-3 py-2 text-sm">
            <span className="grid min-w-0 flex-1 gap-0.5">
              <span className="font-mono font-medium">{c.name}</span>
              <span className="text-xs text-muted-foreground">{COMP_HINT[c.name]}</span>
            </span>
            {c.on ? <Badge variant="secondary">{tr('aktif', 'enabled')}</Badge> : running ? null : <ActBtn root label={tr('Nyalakan', 'Enable')} k={`apt.component ${c.name}`} onClick={() => on(c.name)} />}
          </li>
        ))}
      </ul>
    </Card>
  )
}
