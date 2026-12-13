import { LayoutGrid, ArrowLeftRight, BrickWall, Box, FolderTree, Languages, ListChecks, ShieldCheck, UserCog, CalendarClock, Clock, FileCode, KeyRound, Network, Package, Ship, Camera, Container, Database, DatabaseBackup, Eraser, HardDrive, History, Layers, Layers3, LayoutDashboard, MemoryStick, Power, Settings, Wrench } from 'lucide-react'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { AppHeader } from '@/components/AppHeader'
import { PageSkeleton } from '@/components/Skeleton'
import { Alert } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Field, Input } from '@/components/ui/form'
import { getJSON, useNow, usePoll } from '@/lib/api'
import { relTime } from '@/lib/format'
import { countBySection } from '@/lib/sections'
import type { Manage, Session, Status } from '@/lib/types'
import { AdminCtx, type HistoryItem, makeAct, useConfirm, useSudo, useToasts } from './ctx'
import { SecApt } from './sec-apt'
import { SecCatalog } from './sec-catalog'
import { CheckpointBanner, SecFirewall, SecIdentity, SecNetwork, SecSSH, SecUsers } from './sec-net'
import { SecLocale, SecSwap } from './sec-base'
import { SecSetup } from './sec-setup'
import { SecFolder } from './sec-folder'
import { SecSecurity } from './sec-security'
import { SecDockerSetup, SecStacks } from './sec-docker'
import { SecImages } from './sec-images'
import { SecDatasets } from './sec-dataset'
import { SecDB } from './sec-db'
import { SecCleaner } from './sec-clean'
import { SecReboot } from './sec-reboot'
import { AdminShell, type NavItem } from './Shell'
import { SecContainers, SecDisks, SecPools } from './sec-host'
import { SecSettings } from './sec-settings'
import { SecZfsSetup } from './sec-zfs'
import { SecZvols } from './sec-zvol'
import { SecArc, SecHistory, SecSanoid, SecSchedule } from './sec-system'
import { Dashboard } from '@/dashboard/Dashboard'
import { tr } from '@/lib/i18n'

const SecDashboard = () => <Dashboard embedded />

const REFRESH_MS = 15000

/* Kelola — pola Settings / Configuration: navigasi bagian yang menempel di
   kiri, satu bagian terlihat pada satu waktu, dipilih lewat hash (bisa
   di-bookmark, tombol kembali bekerja). Halaman sendiri, bukan laci di atas
   dashboard: aksi butuh ruang untuk menjelaskan akibatnya. */
const SECTIONS = [
  // Pintu masuk kelola: gambaran yang sama dengan dashboard, tanpa pindah halaman.
  { id: 'dashboard', title: 'Dashboard', icon: LayoutDashboard, group: tr('Ringkasan', 'Overview'), Sec: SecDashboard },
  { id: 'penyiapan', title: tr('Penyiapan', 'Setup'), icon: ListChecks, group: tr('Ringkasan', 'Overview'), Sec: SecSetup },
  { id: 'docker', title: tr('Siapkan Docker', 'Set up Docker'), icon: Ship, group: 'Docker', Sec: SecDockerSetup },
  { id: 'container', title: 'Container', icon: Container, group: 'Docker', Sec: SecContainers },
  { id: 'stack', title: 'Stack', icon: FileCode, group: 'Docker', Sec: SecStacks },
  { id: 'image', title: 'Image', icon: Layers3, group: 'Docker', Sec: SecImages },
  { id: 'db', title: tr('Database & backup', 'Database & backup'), icon: DatabaseBackup, group: 'Docker', Sec: SecDB },
  { id: 'zfs', title: tr('Siapkan ZFS', 'Set up ZFS'), icon: Wrench, group: 'ZFS & disk', Sec: SecZfsSetup },
  { id: 'pool', title: 'Pool & scrub', icon: Database, group: 'ZFS & disk', Sec: SecPools },
  { id: 'dataset', title: 'Dataset & snapshot', icon: Layers, group: 'ZFS & disk', Sec: SecDatasets },
  { id: 'zvol', title: 'Zvol', icon: Box, group: 'ZFS & disk', Sec: SecZvols },
  { id: 'sanoid', title: 'Sanoid', icon: Camera, group: 'ZFS & disk', Sec: SecSanoid },
  { id: 'arc', title: tr('Memori ARC', 'ARC memory'), icon: MemoryStick, group: 'ZFS & disk', Sec: SecArc },
  { id: 'disk', title: 'Disk SMART', icon: HardDrive, group: 'ZFS & disk', Sec: SecDisks },
  { id: 'folder', title: tr('Disk & folder', 'Disks & folders'), icon: FolderTree, group: 'ZFS & disk', Sec: SecFolder },
  // Fase 10: menyiapkan sistem dari nol (jaringan menyusul di kelompok ini).
  // Fase 12A: alat sistem pilihan; memasang lewat job APT yang sama.
  { id: 'katalog', title: tr('Katalog', 'Catalog'), icon: LayoutGrid, group: tr('Sistem', 'System'), Sec: SecCatalog },
  { id: 'apt', title: tr('Paket (APT)', 'Packages (APT)'), icon: Package, group: tr('Sistem', 'System'), Sec: SecApt },
  { id: 'nama', title: tr('Nama & waktu', 'Name & time'), icon: Clock, group: tr('Sistem', 'System'), Sec: SecIdentity },
  { id: 'jaringan', title: tr('Jaringan', 'Network'), icon: Network, group: tr('Sistem', 'System'), Sec: SecNetwork },
  { id: 'ssh', title: 'SSH', icon: KeyRound, group: tr('Sistem', 'System'), Sec: SecSSH },
  { id: 'pengguna', title: tr('Pengguna', 'Users'), icon: UserCog, group: tr('Sistem', 'System'), Sec: SecUsers },
  { id: 'firewall', title: 'Firewall', icon: BrickWall, group: tr('Sistem', 'System'), Sec: SecFirewall },
  { id: 'swap', title: 'Swap', icon: ArrowLeftRight, group: tr('Sistem', 'System'), Sec: SecSwap },
  { id: 'locale', title: 'Locale', icon: Languages, group: tr('Sistem', 'System'), Sec: SecLocale },
  { id: 'jadwal', title: tr('Jadwal', 'Schedules'), icon: CalendarClock, group: 'Host', Sec: SecSchedule },
  { id: 'pembersih', title: tr('Pembersih', 'Cleaner'), icon: Eraser, group: 'Host', Sec: SecCleaner },
  { id: 'reboot', title: 'Reboot', icon: Power, group: 'Host', Sec: SecReboot },
  { id: 'pengaturan', title: tr('Pengaturan', 'Settings'), icon: Settings, group: 'issboard', Sec: SecSettings },
  { id: 'keamanan', title: tr('Keamanan', 'Security'), icon: ShieldCheck, group: 'issboard', Sec: SecSecurity },
  { id: 'riwayat', title: tr('Riwayat aksi', 'Action history'), icon: History, group: 'issboard', Sec: SecHistory },
] as const

type SecId = (typeof SECTIONS)[number]['id']

/* Menu yang tidak berarti tanpa komponennya. Belum terpasang: hanya
   "Siapkan …" yang tersisa. Tidak dipakai: seluruh kelompoknya hilang. */
const NEEDS: Record<'zfs' | 'docker', SecId[]> = {
  zfs: ['pool', 'dataset', 'zvol', 'sanoid', 'arc'],
  // db tidak ikut: backup folder tetap jalan tanpa Docker (restic dari apt).
  docker: ['container', 'stack', 'image'],
}
function hiddenSections(c?: Status['components']): Set<string> {
  const h = new Set<string>()
  for (const k of ['zfs', 'docker'] as const) {
    if (!c || c[k] === 'on') continue
    NEEDS[k].forEach((id) => h.add(id))
    if (c[k] === 'off') h.add(k)
  }
  return h
}

function useHash(): SecId {
  const read = () => {
    // #dataset/kolam/prod → bagian "dataset"; sisanya milik bagian itu.
    const h = location.hash.slice(1).split('/')[0]
    return (SECTIONS.find((x) => x.id === h)?.id || 'dashboard') as SecId
  }
  const [cur, setCur] = useState(read)
  useEffect(() => {
    let prev = read()
    const on = () => {
      const next = read()
      setCur(next)
      // Pindah di dalam bagian yang sama (mis. pilih dataset di desktop) tidak menggulung ke atas.
      if (next !== prev || window.innerWidth < 1024) window.scrollTo(0, 0)
      prev = next
    }
    window.addEventListener('hashchange', on)
    return () => window.removeEventListener('hashchange', on)
  }, [])
  return cur
}

export function Admin() {
  const [status, setStatus] = useState<Status | null>(null)
  const [session, setSession] = useState<Session | null>(null)
  const [manage, setManage] = useState<Manage | null>(null)
  const [busy, setBusy] = useState<Set<string>>(new Set())
  const [history, setHistory] = useState<HistoryItem[]>([])
  const [err, setErr] = useState('')
  const cur = useHash()
  const { ask, dialog } = useConfirm()
  const csrfRef = useRef('')
  csrfRef.current = session?.csrf || ''
  const totpRef = useRef(false)
  totpRef.current = !!session?.totp
  const { askSudo, sudoDialog } = useSudo(
    useCallback(() => csrfRef.current, []),
    useCallback(() => totpRef.current, []),
  )
  const { push: pushToast, view: toastView } = useToasts()
  useNow(5000)

  const loadSession = useCallback(async () => {
    try {
      setSession(await getJSON<Session>('api/v1/session'))
    } catch (e) {
      setSession({ configured: false, authenticated: false, error: (e as Error).message })
    }
  }, [])
  const loadStatus = useCallback(async () => {
    try {
      setStatus(await getJSON<Status>('api/v1/status'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }, [])
  const loadManage = useCallback(async () => {
    try {
      setManage(await getJSON<Manage>('api/v1/manage'))
    } catch (e) {
      setManage({ error: (e as Error).message })
    }
  }, [])

  const authed = !!session?.authenticated
  usePoll(loadStatus, REFRESH_MS)
  usePoll(loadSession, 60000)
  // Jadwal dan ARC jarang berubah; setengah kecepatan status sudah cukup.
  usePoll(loadManage, 2 * REFRESH_MS, authed)

  const note = useCallback(
    (ok: boolean, key: string, text: string) => {
      const item = { ok, key, text, at: new Date() }
      setHistory((h) => [item, ...h].slice(0, 100))
      pushToast(item)
    },
    [pushToast],
  )

  const ctx = useMemo(() => {
    const s = session || { configured: false, authenticated: false }
    return {
      status,
      session: s,
      manage,
      busy,
      history,
      note,
      why: (root?: boolean) => {
        if (!s.authenticated) return tr('masuk dulu', 'sign in first')
        if (root && manage && manage.helper === false) return tr('issboard-helper.socket belum aktif', 'issboard-helper.socket is not active')
        return ''
      },
      guard: (key: string, root?: boolean) => {
        const w = !s.authenticated ? tr('masuk dulu', 'sign in first') : root && manage && manage.helper === false ? tr('issboard-helper.socket belum aktif', 'issboard-helper.socket is not active') : ''
        if (w) note(false, key, tr(`Belum bisa dijalankan: ${w}.`, `Can't run yet: ${w}.`))
        return !w
      },
      refresh: async () => {
        await Promise.all([loadStatus(), loadManage()])
      },
      act: makeAct(s, busy, setBusy, ask, note, async (code) => {
        if (code === 401) await loadSession()
        await Promise.all([loadStatus(), loadManage()])
      }, askSudo),
    }
  }, [status, session, manage, busy, history, note, ask, askSudo, loadStatus, loadManage, loadSession])

  const logout = async () => {
    await fetch('api/v1/logout', { method: 'POST' }).catch(() => {})
    await loadSession()
  }

  const updated = err ? tr(`Gagal memuat: ${err}`, `Failed to load: ${err}`) : status ? tr(`Diperbarui ${relTime(status.collected_at)}`, `Updated ${relTime(status.collected_at)}`) : tr('Memuat…', 'Loading…')
  const Sec = SECTIONS.find((x) => x.id === cur)!.Sec
  const badges = useMemo(() => countBySection(status?.findings || []), [status])
  const hidden = useMemo(() => hiddenSections(status?.components), [status])

  return (
    <AdminCtx.Provider value={ctx}>
      {!session || !authed ? (
        <>
          <AppHeader crumb={tr('Kelola', 'Manage')} host={status?.host?.hostname} demo={status?.demo}>
            <a className={buttonVariants({ variant: 'outline', size: 'sm' })} href="./">
              <LayoutDashboard aria-hidden />
              Dashboard
            </a>
          </AppHeader>
          {!session ? (
            <p className="p-6 text-sm text-muted-foreground">{tr('Memuat…', 'Loading…')}</p>
          ) : (
            <Gate
              s={session}
              onIn={async () => {
                await loadSession()
                await Promise.all([loadStatus(), loadManage()])
              }}
            />
          )}
        </>
      ) : (
        <AdminShell
          items={
            SECTIONS.filter((x) => !hidden.has(x.id)).map((x) =>
              // Tanpa Docker, kelompok Docker hilang; backup pindah ke kelompok Host.
              x.id === 'db' && status?.components?.docker !== 'on' ? { ...x, title: 'Backup', group: 'Host' } : x,
            ) as unknown as NavItem[]
          }
          cur={cur}
          badges={badges}
          user={session.user}
          host={status?.host?.hostname}
          demo={status?.demo}
          build={status?.issboard}
          updated={updated}
          wide={cur === 'dashboard'}
          onLogout={logout}
        >
          {manage?.helper === false ? (
            <Alert tone="warn" className="mb-5">
              {tr(
                'issboard-helper.socket belum aktif — aksi scrub, SMART, ARC, snapshot, dan dataset akan gagal. Periksa',
                'issboard-helper.socket is not active — scrub, SMART, ARC, snapshot and dataset actions will fail. Check',
              )}{' '}
              <code>systemctl status issboard-helper.socket</code>.
            </Alert>
          ) : null}
          <CheckpointBanner />
          {status ? <Sec /> : <PageSkeleton blocks={[240, 176]} />}
        </AdminShell>
      )}
      {toastView}
      {dialog}
      {sudoDialog}
    </AdminCtx.Provider>
  )
}

/* Layar masuk — pola Form (auth): kartu di tengah, tanpa navigasi. Bagian
   baca tetap bisa dilihat di dashboard tanpa masuk. */
function Gate({ s, onIn }: { s: Session; onIn: () => Promise<void> }) {
  const [user, setUser] = useState(s.demo ? 'demo' : 'admin')
  const [pw, setPw] = useState('')
  const [code, setCode] = useState('')
  // TOTP (opsional): kata sandi benar → langkah kedua meminta kode.
  const [needCode, setNeedCode] = useState(false)
  const [err, setErr] = useState('')
  const [sending, setSending] = useState(false)

  let info: React.ReactNode
  if (s.error) info = <Alert tone="crit">{tr('Berkas kredensial bermasalah', 'Credentials file problem')}: {s.error}</Alert>
  else if (!s.configured)
    info = (
      <Alert tone="warn">
        {tr(
          <>
            Kata sandi operator belum diatur. Di host, jalankan <code>sudo issboard -set-password</code>, lalu muat ulang halaman ini. Dashboard
            tetap bisa dibuka seperti biasa.
          </>,
          <>
            No operator password is set yet. On the host, run <code>sudo issboard -set-password</code>, then reload this page. The dashboard still
            works as usual.
          </>,
        )}
      </Alert>
    )
  else if (s.demo) info = <Alert>{tr('Mode demo: masuk dengan demo / demo. Aksinya pura-pura.', 'Demo mode: sign in with demo / demo. Actions are simulated.')}</Alert>
  else info = <p className="text-sm text-muted-foreground">{tr('Setiap aksi di halaman ini dicatat di journal host, beserta nama dan alamat Anda.', 'Every action on this page is logged in the host journal, with your name and address.')}</p>

  return (
    <main className="mx-auto grid min-h-[70vh] max-w-md place-items-center px-4 py-10">
      <Card className="w-full p-6">
        <h1 className="text-xl font-semibold tracking-tight">{tr('Masuk untuk mengelola host', 'Sign in to manage this host')}</h1>
        <div className="mt-3">{info}</div>
        {s.configured && !s.error ? (
          <form
            className="mt-5 grid gap-4"
            onSubmit={async (e) => {
              e.preventDefault()
              if (sending) return
              setSending(true)
              setErr('')
              try {
                const r = await fetch('api/v1/login', {
                  method: 'POST',
                  headers: { 'Content-Type': 'application/json' },
                  body: JSON.stringify({ user, password: pw, code }),
                })
                const b = await r.json().catch(() => ({ ok: false, error: tr(`server issboard menjawab galat ${r.status}`, `issboard server returned error ${r.status}`) }))
                setCode('')
                if (b.totp && !b.ok) {
                  // Kata sandi disimpan untuk langkah kedua; kosong lagi kalau batal.
                  if (needCode) setErr(b.error)
                  setNeedCode(true)
                  return
                }
                setPw('')
                setNeedCode(false)
                if (!b.ok) setErr(b.error || tr('Masuk belum berhasil. Periksa nama dan kata sandi, lalu coba lagi.', 'Sign-in failed. Check the name and password, then try again.'))
                else await onIn()
              } catch (x) {
                setErr((x as Error).message)
              } finally {
                setSending(false)
              }
            }}
          >
            <Field label={tr('Nama', 'Name')} htmlFor="login-user">
              <Input id="login-user" autoComplete="username" required value={user} onChange={(e) => setUser(e.target.value)} />
            </Field>
            <Field label={tr('Kata sandi', 'Password')} htmlFor="login-pw">
              <Input
                id="login-pw"
                type="password"
                autoComplete="current-password"
                required
                value={pw}
                onChange={(e) => {
                  setPw(e.target.value)
                  setErr('')
                }}
              />
            </Field>
            {needCode ? (
              <Field label={tr('Kode 6 digit dari aplikasi authenticator', '6-digit code from your authenticator app')} htmlFor="login-code">
                <Input
                  id="login-code"
                  inputMode="numeric"
                  autoComplete="one-time-code"
                  pattern="[0-9 ]*"
                  maxLength={7}
                  autoFocus
                  required
                  className="font-mono tracking-widest"
                  value={code}
                  onChange={(e) => {
                    setCode(e.target.value)
                    setErr('')
                  }}
                />
              </Field>
            ) : null}
            {err ? (
              <p role="alert" className="text-sm text-crit">
                {err}
              </p>
            ) : null}
            <Button type="submit" aria-busy={sending || undefined}>
              {sending ? tr('Memeriksa…', 'Checking…') : needCode ? tr('Periksa kode', 'Verify code') : tr('Masuk', 'Sign in')}
            </Button>
          </form>
        ) : null}
        <p className="mt-5 text-sm">
          <a href="./" className="underline underline-offset-4">
            {tr('Kembali ke dashboard', 'Back to dashboard')}
          </a>
        </p>
      </Card>
    </main>
  )
}
