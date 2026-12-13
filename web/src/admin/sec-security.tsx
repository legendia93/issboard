import qrcode from 'qrcode-generator'
import { useMemo, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Field, Input, Select } from '@/components/ui/form'
import { getJSON, usePoll } from '@/lib/api'
import { useAdmin } from './ctx'
import { ActBtn, InlineFold, Note, SectionHead, SubmitBtn } from './ui'
import { tr } from '@/lib/i18n'

interface Sec {
  totp: boolean
  system_actions_from: 'any' | 'loopback+tailnet'
  client: string
  client_local: boolean
  demo?: boolean
}
interface Setup {
  secret: string
  uri: string
  token: string
}

/* Keamanan — TOTP (opsional) dan dari mana aksi sistem boleh datang. */
export function SecSecurity() {
  const { act, guard, note } = useAdmin()
  const [s, setS] = useState<Sec | null>(null)
  const [err, setErr] = useState('')
  const [setup, setSetup] = useState<Setup | null>(null)
  const [code, setCode] = useState('')
  const [from, setFrom] = useState('')
  const load = async () => {
    try {
      setS(await getJSON<Sec>('api/v1/security'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(load, 60000)

  const start = async () => {
    if (!guard('auth.totp.on')) return
    try {
      setSetup(await getJSON<Setup>('api/v1/security/totp/new'))
      setCode('')
    } catch (e) {
      note(false, 'auth.totp.on', (e as Error).message)
    }
  }
  const enable = async () => {
    if (!setup || !guard('auth.totp.on', true)) return
    if (await act('auth.totp.on', 'api/v1/security/totp/enable', { ...setup, code })) {
      setSetup(null)
      await load()
    } else setCode('')
  }
  const disable = async () => {
    if (!guard('auth.totp.off', true)) return
    await act('auth.totp.off', 'api/v1/security/totp/disable', {}, {
      title: tr('Matikan TOTP?', 'Turn off TOTP?'),
      text: tr('Masuk dan mode sudo kembali cukup dengan kata sandi.', 'Login and sudo mode go back to password only.'),
      okLabel: tr('Matikan', 'Turn off'),
      danger: true,
    })
    await load()
  }
  const saveFrom = async () => {
    const v = from || s?.system_actions_from
    if (!v || v === s?.system_actions_from || !guard('settings.from', true)) return
    if (await act('settings.from', 'api/v1/settings/app', { values: { system_actions_from: v === 'any' ? '' : v } })) {
      setFrom('')
      await load()
    }
  }

  return (
    <>
      <SectionHead title={tr('Keamanan', 'Security')}>{tr('Kode 6 digit (TOTP) dan dari mana aksi sistem boleh dijalankan.', '6-digit codes (TOTP) and where system actions may come from.')}</SectionHead>
      <div className="grid gap-4">
        {err ? <Alert tone="warn">{tr('Gagal memuat', 'Failed to load')}: {err}</Alert> : null}
        {s && !s.totp && s.system_actions_from === 'any' ? (
          <Alert tone="warn">
            {tr('TOTP mati dan aksi sistem boleh dari mana saja. Kalau issboard bisa dibuka dari internet (Cloudflare Tunnel), nyalakan TOTP.', 'TOTP is off and system actions are allowed from anywhere. If issboard is reachable from the internet (Cloudflare Tunnel), turn on TOTP.')}
          </Alert>
        ) : null}

        <Card className="grid gap-4 p-4 md:p-5">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-base font-semibold tracking-tight">TOTP</h2>
            {s ? <Badge variant={s.totp ? 'secondary' : 'outline'}>{s.totp ? tr('nyala', 'on') : tr('mati', 'off')}</Badge> : null}
            <span className="text-sm text-muted-foreground">{tr('opsional', 'optional')}</span>
          </div>
          <Note>{tr('Setelah nyala, masuk dan mode sudo meminta kode dari aplikasi authenticator (Aegis, 2FAS, Google Authenticator).', 'Once on, login and sudo mode ask for a code from an authenticator app (Aegis, 2FAS, Google Authenticator).')}</Note>
          {!s ? null : s.totp ? (
            <div>
              <ActBtn root danger label={tr('Matikan TOTP', 'Turn off TOTP')} k="auth.totp.off" onClick={() => void disable()} />
            </div>
          ) : setup ? (
            <TOTPSetup setup={setup} code={code} setCode={setCode} onSubmit={enable} onCancel={() => setSetup(null)} />
          ) : (
            <div>
              <Button onClick={() => void start()}>{tr('Aktifkan TOTP', 'Enable TOTP')}</Button>
            </div>
          )}
          <InlineFold label={tr('HP hilang?', 'Lost your phone?')}>
            <Note>
              {tr('Di host, jalankan', 'On the host, run')} <code>sudo issboard -totp-off</code>. {tr('Masuk kembali cukup dengan kata sandi, lalu aktifkan lagi dengan HP baru.', 'Log in with just your password, then enable it again with the new phone.')}
            </Note>
          </InlineFold>
        </Card>

        <Card className="grid gap-4 p-4 md:p-5">
          <h2 className="text-base font-semibold tracking-tight">{tr('Asal aksi sistem', 'Where system actions may come from')}</h2>
          <Note>
            {tr('Aksi sistem: memasang paket, jaringan, firewall, SSH, membuat atau menghapus pool. Dashboard dan aksi biasa tidak terpengaruh.', 'System actions: installing packages, network, firewall, SSH, creating or destroying pools. The dashboard and ordinary actions are not affected.')}
          </Note>
          {s ? (
            <form
              className="grid max-w-md gap-3"
              onSubmit={(e) => {
                e.preventDefault()
                void saveFrom()
              }}
            >
              <Field label={tr('Boleh dari', 'Allowed from')} htmlFor="from">
                <Select id="from" value={from || s.system_actions_from} onChange={(e) => setFrom(e.target.value)}>
                  <option value="any">{tr('mana saja (bawaan)', 'anywhere (default)')}</option>
                  <option value="loopback+tailnet">{tr('hanya localhost dan tailnet', 'localhost and tailnet only')}</option>
                </Select>
              </Field>
              <Note>
                {tr('Anda sekarang dari', 'You are now on')} <span className="font-mono">{s.client}</span> —{' '}
                {s.client_local ? tr('localhost/tailnet.', 'localhost/tailnet.') : tr('bukan localhost/tailnet; pilihan ini hanya bisa diubah dari sana.', 'not localhost/tailnet; this can only be changed from there.')}
              </Note>
              <SubmitBtn label={tr('Simpan', 'Save')} k="settings.from" />
            </form>
          ) : null}
        </Card>
      </div>
    </>
  )
}

function TOTPSetup({
  setup,
  code,
  setCode,
  onSubmit,
  onCancel,
}: {
  setup: Setup
  code: string
  setCode: (v: string) => void
  onSubmit: () => Promise<void>
  onCancel: () => void
}) {
  // Digambar sebagai <svg> dari matriks modul: CSP halaman (default-src
  // 'self') menolak gambar data:, dan itu sengaja dibiarkan begitu.
  const qr = useMemo(() => {
    const q = qrcode(0, 'M')
    q.addData(setup.uri)
    q.make()
    const n = q.getModuleCount()
    let d = ''
    for (let r = 0; r < n; r++) for (let c = 0; c < n; c++) if (q.isDark(r, c)) d += `M${c + 2} ${r + 2}h1v1h-1z`
    return { n: n + 4, d }
  }, [setup.uri])
  const grouped = setup.secret.replace(/(.{4})/g, '$1 ').trim()
  return (
    <form
      className="grid gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        void onSubmit()
      }}
    >
      <ol className="grid gap-4 text-sm">
        <li className="grid gap-2">
          <span className="font-medium">{tr('1. Tambahkan ke aplikasi authenticator', '1. Add to an authenticator app')}</span>
          <div className="flex flex-wrap items-start gap-4">
            <svg
              viewBox={`0 0 ${qr.n} ${qr.n}`}
              role="img"
              aria-label={tr('Kode QR TOTP', 'TOTP QR code')}
              shapeRendering="crispEdges"
              className="size-44 shrink-0 rounded-md border bg-white max-sm:hidden"
            >
              <path d={qr.d} fill="#000" />
            </svg>
            <div className="grid min-w-0 flex-1 gap-2">
              <a href={setup.uri} className="w-fit underline underline-offset-4 sm:hidden">
                {tr('Buka di aplikasi authenticator', 'Open in authenticator app')}
              </a>
              <span className="text-muted-foreground">{tr('Atau ketik kunci ini:', 'Or type this key:')}</span>
              <code className="break-words font-mono text-base tracking-wider">{grouped}</code>
            </div>
          </div>
        </li>
        <li className="grid gap-2">
          <span className="font-medium">{tr('2. Ketik kode yang tampil', '2. Type the code shown')}</span>
          <Field label={tr('Kode 6 digit', '6-digit code')} htmlFor="totp-code" className="max-w-48">
            <Input
              id="totp-code"
              inputMode="numeric"
              autoComplete="one-time-code"
              maxLength={7}
              required
              className="font-mono tracking-widest"
              value={code}
              onChange={(e) => setCode(e.target.value)}
            />
          </Field>
        </li>
      </ol>
      <div className="flex flex-wrap items-start gap-2">
        <SubmitBtn label={tr('Aktifkan', 'Enable')} k="auth.totp.on" />
        <Button type="button" variant="outline" onClick={onCancel}>
          {tr('Batal', 'Cancel')}
        </Button>
      </div>
    </form>
  )
}
