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
      title: 'Matikan TOTP?',
      text: 'Masuk dan mode sudo kembali cukup dengan kata sandi.',
      okLabel: 'Matikan',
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
      <SectionHead title="Keamanan">Kode 6 digit (TOTP) dan dari mana aksi sistem boleh dijalankan.</SectionHead>
      <div className="grid gap-4">
        {err ? <Alert tone="warn">Gagal memuat: {err}</Alert> : null}
        {s && !s.totp && s.system_actions_from === 'any' ? (
          <Alert tone="warn">
            TOTP mati dan aksi sistem boleh dari mana saja. Kalau issboard bisa dibuka dari internet (Cloudflare Tunnel), nyalakan TOTP.
          </Alert>
        ) : null}

        <Card className="grid gap-4 p-4 md:p-5">
          <div className="flex flex-wrap items-center gap-2">
            <h2 className="text-base font-semibold tracking-tight">TOTP</h2>
            {s ? <Badge variant={s.totp ? 'secondary' : 'outline'}>{s.totp ? 'nyala' : 'mati'}</Badge> : null}
            <span className="text-sm text-muted-foreground">opsional</span>
          </div>
          <Note>Setelah nyala, masuk dan mode sudo meminta kode dari aplikasi authenticator (Aegis, 2FAS, Google Authenticator).</Note>
          {!s ? null : s.totp ? (
            <div>
              <ActBtn root danger label="Matikan TOTP" k="auth.totp.off" onClick={() => void disable()} />
            </div>
          ) : setup ? (
            <TOTPSetup setup={setup} code={code} setCode={setCode} onSubmit={enable} onCancel={() => setSetup(null)} />
          ) : (
            <div>
              <Button onClick={() => void start()}>Aktifkan TOTP</Button>
            </div>
          )}
          <InlineFold label="HP hilang?">
            <Note>
              Di host, jalankan <code>sudo issboard -totp-off</code>. Masuk kembali cukup dengan kata sandi, lalu aktifkan lagi dengan HP baru.
            </Note>
          </InlineFold>
        </Card>

        <Card className="grid gap-4 p-4 md:p-5">
          <h2 className="text-base font-semibold tracking-tight">Asal aksi sistem</h2>
          <Note>
            Aksi sistem: memasang paket, jaringan, firewall, SSH, membuat atau menghapus pool. Dashboard dan aksi biasa tidak terpengaruh.
          </Note>
          {s ? (
            <form
              className="grid max-w-md gap-3"
              onSubmit={(e) => {
                e.preventDefault()
                void saveFrom()
              }}
            >
              <Field label="Boleh dari" htmlFor="from">
                <Select id="from" value={from || s.system_actions_from} onChange={(e) => setFrom(e.target.value)}>
                  <option value="any">mana saja (bawaan)</option>
                  <option value="loopback+tailnet">hanya localhost dan tailnet</option>
                </Select>
              </Field>
              <Note>
                Anda sekarang dari <span className="font-mono">{s.client}</span> —{' '}
                {s.client_local ? 'localhost/tailnet.' : 'bukan localhost/tailnet; pilihan ini hanya bisa diubah dari sana.'}
              </Note>
              <SubmitBtn label="Simpan" k="settings.from" />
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
          <span className="font-medium">1. Tambahkan ke aplikasi authenticator</span>
          <div className="flex flex-wrap items-start gap-4">
            <svg
              viewBox={`0 0 ${qr.n} ${qr.n}`}
              role="img"
              aria-label="Kode QR TOTP"
              shapeRendering="crispEdges"
              className="size-44 shrink-0 rounded-md border bg-white max-sm:hidden"
            >
              <path d={qr.d} fill="#000" />
            </svg>
            <div className="grid min-w-0 flex-1 gap-2">
              <a href={setup.uri} className="w-fit underline underline-offset-4 sm:hidden">
                Buka di aplikasi authenticator
              </a>
              <span className="text-muted-foreground">Atau ketik kunci ini:</span>
              <code className="break-words font-mono text-base tracking-wider">{grouped}</code>
            </div>
          </div>
        </li>
        <li className="grid gap-2">
          <span className="font-medium">2. Ketik kode yang tampil</span>
          <Field label="Kode 6 digit" htmlFor="totp-code" className="max-w-48">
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
        <SubmitBtn label="Aktifkan" k="auth.totp.on" />
        <Button type="button" variant="outline" onClick={onCancel}>
          Batal
        </Button>
      </div>
    </form>
  )
}
