import { LayoutDashboard, LogOut, Menu } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { AppHeader } from '@/components/AppHeader'
import { PageSkeleton } from '@/components/Skeleton'
import { IconButton } from '@/components/IconButton'
import { Alert } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Field, Input } from '@/components/ui/form'
import { getJSON, useNow, usePoll } from '@/lib/api'
import { cn, relTime } from '@/lib/format'
import type { Manage, Session, Status } from '@/lib/types'
import { AdminCtx, type HistoryItem, makeAct, useConfirm, useToasts } from './ctx'
import { SecDatasets } from './sec-dataset'
import { SecContainers, SecDisks, SecPools } from './sec-host'
import { SecSettings } from './sec-settings'
import { SecArc, SecHistory, SecSanoid, SecSchedule } from './sec-system'

const REFRESH_MS = 15000

/* Kelola — pola Settings / Configuration: navigasi bagian yang menempel di
   kiri, satu bagian terlihat pada satu waktu, dipilih lewat hash (bisa
   di-bookmark, tombol kembali bekerja). Halaman sendiri, bukan laci di atas
   dashboard: aksi butuh ruang untuk menjelaskan akibatnya. */
const SECTIONS = [
  ['container', 'Container', SecContainers],
  ['pool', 'Pool & scrub', SecPools],
  ['dataset', 'Dataset & snapshot', SecDatasets],
  ['disk', 'Disk SMART', SecDisks],
  ['arc', 'Memori ARC', SecArc],
  ['sanoid', 'Sanoid', SecSanoid],
  ['jadwal', 'Jadwal', SecSchedule],
  ['pengaturan', 'Pengaturan', SecSettings],
  ['riwayat', 'Riwayat aksi', SecHistory],
] as const

type SecId = (typeof SECTIONS)[number][0]

function useHash(): SecId {
  const read = () => {
    const h = location.hash.slice(1)
    return (SECTIONS.find(([id]) => id === h)?.[0] || 'container') as SecId
  }
  const [cur, setCur] = useState(read)
  useEffect(() => {
    const on = () => {
      setCur(read())
      window.scrollTo(0, 0)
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
        if (!s.authenticated) return 'masuk dulu'
        if (root && manage && manage.helper === false) return 'issboard-helper.socket belum aktif'
        return ''
      },
      guard: (key: string, root?: boolean) => {
        const w = !s.authenticated ? 'masuk dulu' : root && manage && manage.helper === false ? 'issboard-helper.socket belum aktif' : ''
        if (w) note(false, key, `Belum bisa dijalankan: ${w}.`)
        return !w
      },
      refresh: async () => {
        await Promise.all([loadStatus(), loadManage()])
      },
      act: makeAct(s, busy, setBusy, ask, note, async (code) => {
        if (code === 401) await loadSession()
        await Promise.all([loadStatus(), loadManage()])
      }),
    }
  }, [status, session, manage, busy, history, note, ask, loadStatus, loadManage, loadSession])

  const logout = async () => {
    await fetch('api/v1/logout', { method: 'POST' }).catch(() => {})
    await loadSession()
  }

  const updated = err ? `Gagal memuat: ${err}` : status ? `Diperbarui ${relTime(status.collected_at)}` : 'Memuat…'
  const Sec = SECTIONS.find(([id]) => id === cur)![2]

  return (
    <AdminCtx.Provider value={ctx}>
      <AppHeader crumb="Kelola" host={status?.host?.hostname} demo={status?.demo} updated={authed ? updated : undefined}>
        <a className={buttonVariants({ variant: 'outline', size: 'sm' })} href="./">
          <LayoutDashboard aria-hidden />
          Dashboard
        </a>
        {authed ? (
          <IconButton label={`Keluar (${session?.user || 'operator'})`} onClick={logout}>
            <LogOut />
          </IconButton>
        ) : null}
      </AppHeader>

      {!session ? (
        <p className="p-6 text-sm text-muted-foreground">Memuat…</p>
      ) : !authed ? (
        <Gate s={session} onIn={async () => {
          await loadSession()
          await Promise.all([loadStatus(), loadManage()])
        }} />
      ) : (
        <div className="mx-auto grid max-w-[1200px] gap-6 px-4 pb-16 pt-4 md:grid-cols-[13rem_minmax(0,1fr)] md:px-6 md:pt-8">
          <SideNav cur={cur} user={session.user} />
          <main className="min-w-0">
            {manage?.helper === false ? (
              <Alert tone="warn" className="mb-5">
                issboard-helper.socket belum aktif — aksi scrub, SMART, ARC, snapshot, dan dataset akan gagal. Periksa{' '}
                <code>systemctl status issboard-helper.socket</code>.
              </Alert>
            ) : null}
            {status ? <Sec /> : <PageSkeleton blocks={[240, 176]} />}
          </main>
        </div>
      )}
      {toastView}
      {dialog}
    </AdminCtx.Provider>
  )
}

/* Navigasi bagian. Layar lebar: daftar menempel di kiri. HP: satu tombol menu
   yang membuka daftar yang sama (sidebar 200px di layar 375px tidak lolos). */
function SideNav({ cur, user }: { cur: SecId; user?: string }) {
  const label = SECTIONS.find(([id]) => id === cur)![1]
  const links = (
    <ul className="grid gap-0.5">
      {SECTIONS.map(([id, name]) => (
        <li key={id}>
          <a
            href={'#' + id}
            aria-current={id === cur ? 'page' : undefined}
            className={cn(
              'flex min-h-11 items-center rounded-md px-3 text-sm font-medium text-muted-foreground hover:bg-accent hover:text-foreground md:min-h-9',
              id === cur && 'bg-accent text-foreground',
            )}
          >
            {name}
          </a>
        </li>
      ))}
    </ul>
  )
  return (
    <>
      <details className="group md:hidden" key={cur}>
        <summary className={cn(buttonVariants({ variant: 'outline' }), 'w-full cursor-pointer list-none justify-between [&::-webkit-details-marker]:hidden')}>
          <span className="flex items-center gap-2">
            <Menu aria-hidden />
            {label}
          </span>
          <span className="text-xs text-muted-foreground">Bagian lain</span>
        </summary>
        <Card className="mt-2 p-2">
          <nav aria-label="Bagian kelola">{links}</nav>
        </Card>
      </details>
      <aside className="hidden md:block">
        <div className="sticky top-20 grid gap-4">
          <nav aria-label="Bagian kelola">{links}</nav>
          {user ? (
            <p className="px-3 text-xs text-muted-foreground">
              Masuk sebagai <span className="font-medium text-foreground">{user}</span>
            </p>
          ) : null}
        </div>
      </aside>
    </>
  )
}

/* Layar masuk — pola Form (auth): kartu di tengah, tanpa navigasi. Bagian
   baca tetap bisa dilihat di dashboard tanpa masuk. */
function Gate({ s, onIn }: { s: Session; onIn: () => Promise<void> }) {
  const [user, setUser] = useState(s.demo ? 'demo' : 'admin')
  const [pw, setPw] = useState('')
  const [err, setErr] = useState('')
  const [sending, setSending] = useState(false)

  let info: React.ReactNode
  if (s.error) info = <Alert tone="crit">Berkas kredensial bermasalah: {s.error}</Alert>
  else if (!s.configured)
    info = (
      <Alert tone="warn">
        Kata sandi operator belum diatur. Di host, jalankan <code>sudo issboard -set-password</code>, lalu muat ulang halaman
        ini. Dashboard tetap bisa dibuka seperti biasa.
      </Alert>
    )
  else if (s.demo) info = <Alert>Mode demo: masuk dengan demo / demo. Aksinya pura-pura.</Alert>
  else info = <p className="text-sm text-muted-foreground">Setiap aksi di halaman ini dicatat di journal host, beserta nama dan alamat Anda.</p>

  return (
    <main className="mx-auto grid min-h-[70vh] max-w-md place-items-center px-4 py-10">
      <Card className="w-full p-6">
        <h1 className="text-xl font-semibold tracking-tight">Masuk untuk mengelola host</h1>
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
                  body: JSON.stringify({ user, password: pw }),
                })
                const b = await r.json().catch(() => ({ ok: false, error: `server issboard menjawab galat ${r.status}` }))
                setPw('')
                if (!b.ok) setErr(b.error || 'Masuk belum berhasil. Periksa nama dan kata sandi, lalu coba lagi.')
                else await onIn()
              } catch (x) {
                setErr((x as Error).message)
              } finally {
                setSending(false)
              }
            }}
          >
            <Field label="Nama" htmlFor="login-user">
              <Input id="login-user" autoComplete="username" required value={user} onChange={(e) => setUser(e.target.value)} />
            </Field>
            <Field label="Kata sandi" htmlFor="login-pw">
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
            {err ? (
              <p role="alert" className="text-sm text-crit">
                {err}
              </p>
            ) : null}
            <Button type="submit" aria-busy={sending || undefined}>
              {sending ? 'Memeriksa…' : 'Masuk'}
            </Button>
          </form>
        ) : null}
        <p className="mt-5 text-sm">
          <a href="./" className="underline underline-offset-4">
            Kembali ke dashboard
          </a>
        </p>
      </Card>
    </main>
  )
}
