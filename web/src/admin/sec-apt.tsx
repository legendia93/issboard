import { Search } from 'lucide-react'
import { useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/form'
import { getJSON, usePoll } from '@/lib/api'
import { relTime } from '@/lib/format'
import { useAdmin } from './ctx'
import { JobLog, useJob } from './steps'
import { ActBtn, BtnRow, InlineFold, Note, SectionHead } from './ui'

interface Pkg {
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
interface Plan {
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
type PlanReq = { op: string; pkgs: string[]; where: 'upgrade' | 'pkg' }

const OP_LABEL: Record<string, string> = { upgrade: 'Upgrade', 'full-upgrade': 'Full-upgrade', install: 'Pasang', remove: 'Hapus' }

/* Paket (APT) — fase 10A. Semua yang mengubah paket disimulasikan dulu dan
   rencananya ditampilkan; tombol Jalankan baru muncul setelah itu. Satu job
   apt pada satu waktu; lognya tampil di atas selama/sesudah berjalan. */
export function SecApt() {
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
  const update = async () => {
    await act('apt.update', 'api/v1/apt/update', null)
    await reloadJob()
  }

  const planView = (where: PlanReq['where']) =>
    preq?.where === where ? <PlanPanel req={preq} plan={plan} err={planErr} onRun={run} onClose={close} /> : null

  return (
    <>
      <SectionHead title="Paket (APT)">Perbarui, pasang, dan hapus paket. Tiap perubahan disimulasikan dulu, lalu dijalankan setelah Anda melihat rencananya.</SectionHead>
      <div className="grid gap-4">
        {job && job.state !== 'none' ? (
          <Card className="p-4 md:p-5">
            <JobLog job={job} title="Pekerjaan APT" />
          </Card>
        ) : null}
        {st?.busy && !running ? <Alert tone="warn">{st.busy} — tombol APT menunggu sampai selesai.</Alert> : null}
        {err ? <Alert tone="warn">Keadaan APT gagal dimuat: {err}</Alert> : !st ? <Note>Memuat…</Note> : null}
        {st?.errors?.map((e) => (
          <Alert key={e} tone="warn">
            {e}
          </Alert>
        ))}

        {st ? (
          <>
            <Card className="grid gap-4 p-4 md:p-5">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="grid gap-0.5">
                  <h2 className="text-base font-semibold tracking-tight">Pembaruan</h2>
                  <p className="text-sm text-muted-foreground">
                    {st.distro} · daftar paket {st.updated ? `diperbarui ${relTime(st.updated)}` : 'belum pernah diperbarui'}
                  </p>
                </div>
                <ActBtn root label="Perbarui daftar" k="apt.update" onClick={update} />
              </div>
              {st.reboot ? (
                <Alert tone="warn">
                  Server perlu reboot{st.reboot_pkgs?.length ? ` (${st.reboot_pkgs.join(', ')})` : ''}.{' '}
                  <a href="#reboot" className="underline">
                    Jadwalkan reboot
                  </a>
                </Alert>
              ) : null}
              {st.upgradable.length ? (
                <>
                  <p className="text-sm">
                    <b>{st.upgradable.length}</b> paket bisa di-upgrade
                    {st.security ? (
                      <>
                        {' '}
                        · <Badge variant="warn">{st.security} keamanan</Badge>
                      </>
                    ) : null}
                    {st.new.length ? ` · ${st.new.length} paket baru ikut terpasang` : ''}
                  </p>
                  <PkgList pkgs={st.upgradable} />
                </>
              ) : (
                <Note>Semua paket sudah versi terbaru dari daftar yang ada. Perbarui daftar untuk memeriksa lagi.</Note>
              )}
              {st.kept?.length ? (
                <Note>
                  Ditahan (butuh full-upgrade karena menambah/menghapus paket lain): <span className="font-mono">{st.kept.join(' ')}</span>
                </Note>
              ) : null}
              {!running && (st.upgradable.length || st.kept?.length) ? (
                <BtnRow>
                  {st.upgradable.length ? (
                    <ActBtn root variant="default" label="Upgrade…" k="apt upgrade" onClick={() => ask({ op: 'upgrade', pkgs: [], where: 'upgrade' })} />
                  ) : null}
                  {st.kept?.length ? (
                    <ActBtn root label="Full-upgrade…" k="apt full-upgrade" onClick={() => ask({ op: 'full-upgrade', pkgs: [], where: 'upgrade' })} />
                  ) : null}
                </BtnRow>
              ) : null}
              {planView('upgrade')}
            </Card>

            <PkgSearch onPlan={(op, name) => ask({ op, pkgs: [name], where: 'pkg' })} disabled={running}>
              {planView('pkg')}
            </PkgSearch>

            <AutoUpdate st={st} running={running} onStart={reloadJob} />

            {st.components?.length ? <Components st={st} running={running} onStart={reloadJob} /> : null}
          </>
        ) : null}
      </div>
    </>
  )
}

function PkgList({ pkgs }: { pkgs: Pkg[] }) {
  const row = (p: Pkg) => (
    <li key={p.name} className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5 py-1.5 text-sm">
      <span className="font-mono font-medium">{p.name}</span>
      {p.security ? <Badge variant="warn">keamanan</Badge> : null}
      <span className="min-w-0 break-all font-mono text-xs text-muted-foreground">
        {p.from ? `${p.from} → ` : ''}
        {p.to}
      </span>
    </li>
  )
  // Keamanan dulu: yang paling perlu dilihat.
  const sorted = [...pkgs].sort((a, b) => Number(!!b.security) - Number(!!a.security))
  const head = sorted.slice(0, 8)
  const rest = sorted.slice(8)
  return (
    <div>
      <ul className="divide-y">{head.map(row)}</ul>
      {rest.length ? (
        <InlineFold label={`${rest.length} lainnya`}>
          <ul className="divide-y">{rest.map(row)}</ul>
        </InlineFold>
      ) : null}
    </div>
  )
}

/* Rencana hasil simulasi: apa yang dipasang, di-upgrade, dan DIHAPUS. Paket
   yang terlindung membuat rencana ditolak — tanpa tombol Jalankan. */
function PlanPanel({ req, plan, err, onRun, onClose }: { req: PlanReq; plan: Plan | null; err: string; onRun: () => void; onClose: () => void }) {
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
            Tutup
          </Button>
        </div>
      </Alert>
    )
  if (!plan) return <Note>Menyimulasikan {what}…</Note>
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
      <p className="text-sm font-semibold">Rencana: {what}</p>
      {empty ? <Note>Tidak ada yang berubah.</Note> : null}
      {group('Dihapus', plan.remove, 'crit')}
      {group('Dipasang baru', plan.install)}
      {group('Di-upgrade', plan.upgrade)}
      {plan.kept?.length ? <Note>Tetap ditahan: {plan.kept.join(' ')}</Note> : null}
      {plan.download || plan.space ? (
        <Note>
          {plan.download ? `Unduh ${plan.download}. ` : ''}
          {plan.space ? `Sesudahnya: ${plan.space}.` : ''}
        </Note>
      ) : null}
      {plan.blocked?.length ? (
        <Alert tone="crit">
          Ditolak — paket ini tidak dihapus dari halaman ini: {plan.blocked.join('; ')}.
        </Alert>
      ) : null}
      <BtnRow>
        {!plan.blocked?.length && !empty ? (
          <ActBtn root variant={plan.remove.length ? undefined : 'default'} danger={plan.remove.length > 0} label={`Jalankan ${OP_LABEL[req.op].toLowerCase()}`} k={`apt ${req.op}`} onClick={onRun} />
        ) : null}
        <Button size="sm" variant="ghost" onClick={onClose} disabled={busy.has(`apt ${req.op}`)}>
          Batal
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
    if (v.length < 2) return setErr('Ketik minimal 2 huruf.')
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
        <h2 className="text-base font-semibold tracking-tight">Cari & pasang paket</h2>
        <p className="text-sm text-muted-foreground">Dari repositori yang aktif di host ini. Paket penting sistem (SSH, ZFS, Docker, kernel yang berjalan) tidak bisa dihapus dari sini.</p>
      </div>
      <form className="flex max-w-xl gap-2" onSubmit={submit} role="search">
        <Input
          aria-label="Nama atau kata kunci paket"
          placeholder="mis. htop, restic, nginx"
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
          Cari
        </Button>
      </form>
      {err ? <p className="text-sm text-crit">{err}</p> : null}
      {hits && !hits.length ? <Note>Tidak ada paket yang cocok.</Note> : null}
      {hits?.length ? (
        <ul className="divide-y rounded-md border">
          {hits.map((h) => (
            <li key={h.name} className="flex flex-wrap items-center gap-x-3 gap-y-1.5 px-3 py-2 text-sm">
              <div className="grid min-w-0 flex-1 basis-56 gap-0.5">
                <span className="flex flex-wrap items-center gap-2">
                  <span className="font-mono font-medium">{h.name}</span>
                  {h.installed ? <Badge variant="secondary">terpasang {h.installed}</Badge> : h.candidate ? <Badge>{h.candidate}</Badge> : null}
                </span>
                <span className="text-xs text-muted-foreground">{h.desc}</span>
              </div>
              {disabled ? null : h.installed ? (
                <ActBtn root danger label="Hapus…" k={`apt remove ${h.name}`} onClick={() => onPlan('remove', h.name)} />
              ) : h.candidate ? (
                <ActBtn root label="Pasang…" k={`apt install ${h.name}`} onClick={() => onPlan('install', h.name)} />
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {more ? <Note>Hasil dipotong — perjelas kata kuncinya.</Note> : null}
      {children}
    </Card>
  )
}

const MODES = [
  { id: 'off', label: 'Mati' },
  { id: 'security', label: 'Keamanan saja' },
  { id: 'all', label: 'Semua pembaruan stabil' },
] as const

function AutoUpdate({ st, running, onStart }: { st: AptState; running: boolean; onStart: () => Promise<void> }) {
  const { act } = useAdmin()
  const u = st.unattended
  const cur = !u.installed || !u.enabled ? 'off' : u.mode || ''
  const now = !u.installed
    ? 'Belum terpasang — memilih mode akan memasangnya.'
    : !u.enabled
      ? 'Mati.'
      : u.mode === 'security'
        ? 'Nyala: pembaruan keamanan saja.'
        : u.mode === 'all'
          ? 'Nyala: semua pembaruan stabil.'
          : 'Nyala dengan aturan bawaan distro.'
  const set = async (mode: string) => {
    await act(`apt.unattended ${mode}`, 'api/v1/apt/unattended', { mode })
    await onStart()
  }
  return (
    <Card className="grid gap-3 p-4 md:p-5">
      <div className="grid gap-0.5">
        <h2 className="text-base font-semibold tracking-tight">Pembaruan otomatis</h2>
        <p className="text-sm text-muted-foreground">unattended-upgrades memasang pembaruan tiap hari tanpa reboot. {now}</p>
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
  contrib: 'tempat ZFS di Debian',
  'non-free-firmware': 'firmware kartu jaringan, CPU, GPU',
  'non-free': 'driver & aplikasi berlisensi tertutup',
}

function Components({ st, running, onStart }: { st: AptState; running: boolean; onStart: () => Promise<void> }) {
  const { act } = useAdmin()
  const on = async (c: string) => {
    await act(`apt.component ${c}`, 'api/v1/apt/component', { component: c }, {
      title: `Nyalakan ${c}?`,
      text: `Komponen ${c} ditambahkan ke sumber Debian (berkas lama dicadangkan), lalu daftar paket diperbarui.`,
      okLabel: 'Nyalakan',
    })
    await onStart()
  }
  return (
    <Card className="grid gap-3 p-4 md:p-5">
      <div className="grid gap-0.5">
        <h2 className="text-base font-semibold tracking-tight">Komponen repositori Debian</h2>
        <p className="text-sm text-muted-foreground">Hanya komponen resmi Debian — bukan alamat repo bebas.</p>
      </div>
      <ul className="divide-y">
        {st.components!.map((c) => (
          <li key={c.name} className="flex items-center gap-3 py-2 text-sm">
            <span className="grid min-w-0 flex-1 gap-0.5">
              <span className="font-mono font-medium">{c.name}</span>
              <span className="text-xs text-muted-foreground">{COMP_HINT[c.name]}</span>
            </span>
            {c.on ? <Badge variant="secondary">aktif</Badge> : running ? null : <ActBtn root label="Nyalakan" k={`apt.component ${c.name}`} onClick={() => on(c.name)} />}
          </li>
        ))}
      </ul>
    </Card>
  )
}
