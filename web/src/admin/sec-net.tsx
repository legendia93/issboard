import { useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Check, Field, Input, Select, Textarea } from '@/components/ui/form'
import { getJSON, useNow, usePoll } from '@/lib/api'
import { useAdmin } from './ctx'
import { JobLog, useJob } from './steps'
import { ActBtn, BtnRow, KV, Note, SectionHead, SubmitBtn } from './ui'

interface Iface {
  name: string
  state: string
  mac?: string
  addrs: string[]
  dynamic: boolean
  backend: string
  method?: string
  writable: boolean
  note?: string
}
interface SSHKey {
  type: string
  fingerprint: string
  comment?: string
  options?: boolean
}
interface SSHUser {
  name: string
  sudo: boolean
  keys: SSHKey[]
}
interface FwPort {
  proto: 'tcp' | 'udp'
  port: number
}
interface Checkpoint {
  kind: string
  what: string
  created: string
  deadline: string
  iface?: string
  new_addr?: string
}
interface SysState {
  hostname: string
  timezone: string
  ntp: boolean
  ntp_synced: boolean
  can_ntp: boolean
  timezones?: string[]
  ifaces: Iface[]
  gateway?: string
  gateway_dev?: string
  dns: string[]
  dns_managed?: string
  ssh: { installed: boolean; password: boolean; root_login: string; ports: number[]; dropin: boolean; ours: boolean; users: SSHUser[] }
  firewall: { installed: boolean; active: boolean; config: { enabled: boolean; tailnet: boolean; ports: FwPort[] }; must: FwPort[]; other?: string }
  checkpoint?: Checkpoint
  sudo_installed?: boolean
  sudo_group?: string
  errors?: string[]
}

/* Satu sumber keadaan untuk empat bagian Sistem. */
function useSys() {
  const [st, setSt] = useState<SysState | null>(null)
  const [err, setErr] = useState('')
  const load = async () => {
    try {
      setSt(await getJSON<SysState>('api/v1/system'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(load, 60000)
  const { job, reload: reloadJob } = useJob('net', load)
  return { st, err, load, job, reloadJob }
}

function Loading({ err, st }: { err: string; st: SysState | null }) {
  if (err) return <Alert tone="warn">Keadaan sistem gagal dimuat: {err}</Alert>
  if (!st) return <Note>Memuat…</Note>
  return (
    <>
      {st.errors?.map((e) => (
        <Alert key={e} tone="warn">
          {e}
        </Alert>
      ))}
    </>
  )
}

/* ---------- Banner Pertahankan (global) ----------
   Selama ada checkpoint, banner ini tampil di bagian mana pun. Hitung
   mundurnya dari deadline server; tidak ada yang menekan = pulih sendiri. */
export function CheckpointBanner() {
  const { act } = useAdmin()
  const [ck, setCk] = useState<Checkpoint | null>(null)
  const [skew, setSkew] = useState(0)
  const now = useNow(1000)
  usePoll(
    async () => {
      try {
        const r = await getJSON<{ checkpoint: Checkpoint | null; now?: string }>('api/v1/system/checkpoint')
        setCk(r.checkpoint)
        if (r.now) setSkew(Date.now() - Date.parse(r.now))
      } catch {
        /* sedang tidak terjangkau — justru saat itulah banner lama tetap berguna */
      }
    },
    ck ? 3000 : 15000,
  )
  if (!ck) return null
  const left = Math.max(0, Math.round((Date.parse(ck.deadline) + skew - now) / 1000))
  const mmss = `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`
  return (
    <Alert tone="warn" className="mb-5 grid gap-2">
      <p>
        <b>{ck.what}</b> — {left > 0 ? <>pulih sendiri dalam <b className="tabular-nums">{mmss}</b> kecuali dipertahankan.</> : 'sedang dipulihkan…'}
      </p>
      {ck.new_addr && location.hostname !== ck.new_addr ? (
        <p className="text-sm">
          Alamat baru:{' '}
          <a className="underline" href={`${location.protocol}//${ck.new_addr}${location.port ? ':' + location.port : ''}${location.pathname}${location.hash}`}>
            {ck.new_addr}
          </a>{' '}
          — kalau halaman ini dibuka lewat alamat lama di LAN, buka yang baru dan tekan Pertahankan di sana.
        </p>
      ) : null}
      <BtnRow>
        <ActBtn root variant="default" label="Pertahankan" k="sys.keep" onClick={async () => { await act('sys.keep', 'api/v1/system/keep', null); setCk(null) }} />
        <ActBtn root label="Pulihkan sekarang" k="sys.revert" onClick={() => act('sys.revert', 'api/v1/system/revert', null)} />
      </BtnRow>
    </Alert>
  )
}

function NetJob({ job }: { job: ReturnType<typeof useJob>['job'] }) {
  return job && job.state !== 'none' ? (
    <Card className="p-4 md:p-5">
      <JobLog job={job} title="Perubahan terakhir" />
    </Card>
  ) : null
}

/* ---------- Nama & waktu ---------- */
export function SecIdentity() {
  const { act, guard } = useAdmin()
  const { st, err, load } = useSys()
  const [name, setName] = useState('')
  const [tz, setTz] = useState('')
  const set = async (what: string, value: string) => {
    if (!guard(`sys.${what}`, true)) return
    await act(`sys.${what}`, 'api/v1/system/identity', { what, value })
    await load()
  }
  return (
    <>
      <SectionHead title="Nama & waktu">Nama server, zona waktu, dan sinkron jam.</SectionHead>
      <div className="grid gap-4">
        <Loading err={err} st={st} />
        {st ? (
          <>
            <Card className="grid gap-4 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">Nama host</h2>
              <form
                className="flex max-w-xl flex-wrap items-end gap-2"
                onSubmit={(e) => {
                  e.preventDefault()
                  if (name) void set('hostname', name)
                }}
              >
                <Field label={`Sekarang: ${st.hostname}`} htmlFor="hostname" className="min-w-48 flex-1">
                  <Input id="hostname" placeholder={st.hostname} autoCapitalize="off" spellCheck={false} value={name} onChange={(e) => setName(e.target.value.toLowerCase())} />
                </Field>
                <Button type="submit" variant="outline">
                  Ganti
                </Button>
              </form>
              <Note>Huruf kecil, angka, dan '-'. Baris 127.0.1.1 di /etc/hosts ikut diperbarui.</Note>
            </Card>
            <Card className="grid gap-4 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">Waktu</h2>
              <form
                className="flex max-w-xl flex-wrap items-end gap-2"
                onSubmit={(e) => {
                  e.preventDefault()
                  if (tz && tz !== st.timezone) void set('timezone', tz)
                }}
              >
                <Field label="Zona waktu" htmlFor="tz" className="min-w-48 flex-1">
                  <Select id="tz" value={tz || st.timezone} onChange={(e) => setTz(e.target.value)}>
                    {(st.timezones?.length ? st.timezones : [st.timezone]).map((z) => (
                      <option key={z} value={z}>
                        {z}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Button type="submit" variant="outline">
                  Simpan
                </Button>
              </form>
              <div className="flex flex-wrap items-center gap-3 text-sm">
                <span>
                  Sinkron jam (NTP): {st.ntp ? (st.ntp_synced ? 'nyala, tersinkron' : 'nyala, belum tersinkron') : 'mati'}
                </span>
                <ActBtn root label={st.ntp ? 'Matikan' : 'Nyalakan'} k="sys.ntp" onClick={() => set('ntp', st.ntp ? 'off' : 'on')} />
              </div>
              {!st.can_ntp ? (
                <Note>
                  Butuh paket systemd-timesyncd —{' '}
                  <a href="#apt" className="underline">
                    pasang lewat Paket
                  </a>
                  .
                </Note>
              ) : null}
            </Card>
          </>
        ) : null}
      </div>
    </>
  )
}

/* ---------- Jaringan ---------- */
export function SecNetwork() {
  const { st, err, job, reloadJob, load } = useSys()
  const running = job?.state === 'running'
  return (
    <>
      <SectionHead title="Jaringan">IP per antarmuka. Perubahan pulih sendiri dalam 2 menit kecuali Anda menekan Pertahankan.</SectionHead>
      <div className="grid gap-4">
        <Loading err={err} st={st} />
        <NetJob job={job} />
        {st ? (
          <>
            <Card className="p-4 md:p-5">
              <KV
                rows={[
                  ['Gateway', st.gateway ? `${st.gateway} (${st.gateway_dev})` : '—'],
                  ['DNS', st.dns.length ? st.dns.join(', ') : '—'],
                  ...(st.dns_managed ? ([['', <span className="text-xs text-muted-foreground">resolv.conf → {st.dns_managed}</span>]] as [string, React.ReactNode][]) : []),
                ]}
              />
            </Card>
            {st.ifaces.map((i) => (
              <IfaceCard key={i.name} i={i} gateway={st.gateway} busy={running || !!st.checkpoint} onStart={async () => { await reloadJob(); await load() }} />
            ))}
          </>
        ) : null}
      </div>
    </>
  )
}

function IfaceCard({ i, gateway, busy, onStart }: { i: Iface; gateway?: string; busy: boolean; onStart: () => Promise<void> }) {
  const { act, guard } = useAdmin()
  const cur4 = i.addrs.find((a) => !a.includes(':')) || ''
  const [mode, setMode] = useState<'dhcp' | 'static'>(i.method === 'static' ? 'static' : 'dhcp')
  const [address, setAddress] = useState(cur4)
  const [gw, setGw] = useState(gateway || '')
  const [dns, setDns] = useState('')
  const cur6 = i.addrs.find((a) => a.includes(':')) || ''
  const [mode6, setMode6] = useState<'' | 'auto' | 'static'>('')
  const [address6, setAddress6] = useState(cur6)
  const [gw6, setGw6] = useState('')
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const k = `sys.net ${i.name}`
    if (!guard(k, true)) return
    await act(k, 'api/v1/system/net', { iface: i.name, mode, address, gateway: gw, dns, mode6, address6, gateway6: gw6 }, {
      title: `Ubah ${i.name}?`,
      text:
        mode === 'static'
          ? `${i.name} memakai ${address} lewat ${gw}. Kalau halaman ini tidak bisa menekan Pertahankan dalam 2 menit, config lama kembali sendiri.`
          : `${i.name} meminta alamat lewat DHCP — alamatnya bisa berubah. Config lama kembali sendiri bila tidak dipertahankan dalam 2 menit.`,
      okLabel: 'Terapkan',
    })
    await onStart()
  }
  return (
    <Card className="grid gap-4 p-4 md:p-5">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="font-mono text-base font-semibold">{i.name}</h2>
        <Badge variant={i.state === 'up' ? 'secondary' : 'outline'}>{i.state}</Badge>
        <Badge variant="outline">{i.backend || 'tidak diketahui'}{i.method ? ` · ${i.method}` : ''}</Badge>
      </div>
      <KV
        rows={[
          ['Alamat', i.addrs.length ? <span className="break-all font-mono text-xs">{i.addrs.join('  ')}</span> : '—'],
          ['MAC', <span className="font-mono text-xs">{i.mac || '—'}</span>],
        ]}
      />
      {i.note ? <Note>{i.note}</Note> : null}
      {i.writable && !busy ? (
        <form className="grid max-w-2xl gap-4" onSubmit={submit} noValidate>
          <div className="flex flex-wrap gap-2" role="radiogroup" aria-label="Cara mendapat alamat">
            {(['dhcp', 'static'] as const).map((m) => (
              <Button key={m} type="button" size="sm" variant={mode === m ? 'default' : 'outline'} aria-pressed={mode === m} onClick={() => setMode(m)}>
                {m === 'dhcp' ? 'DHCP (otomatis)' : 'IP statis'}
              </Button>
            ))}
          </div>
          {mode === 'static' ? (
            <div className="grid gap-4 sm:grid-cols-3">
              <Field label="Alamat/prefix" htmlFor={`addr-${i.name}`} help="mis. 192.168.1.10/24">
                <Input id={`addr-${i.name}`} inputMode="decimal" spellCheck={false} value={address} onChange={(e) => setAddress(e.target.value)} />
              </Field>
              <Field label="Gateway" htmlFor={`gw-${i.name}`}>
                <Input id={`gw-${i.name}`} inputMode="decimal" spellCheck={false} value={gw} onChange={(e) => setGw(e.target.value)} />
              </Field>
              <Field label="DNS" htmlFor={`dns-${i.name}`} help="pisahkan dengan koma">
                <Input id={`dns-${i.name}`} inputMode="decimal" spellCheck={false} placeholder="1.1.1.1, 9.9.9.9" value={dns} onChange={(e) => setDns(e.target.value)} />
              </Field>
            </div>
          ) : null}
          <div className="grid gap-4 sm:grid-cols-3 sm:items-start">
            <Field label="IPv6" htmlFor={`v6-${i.name}`}>
              <Select id={`v6-${i.name}`} value={mode6} onChange={(e) => setMode6(e.target.value as '' | 'auto' | 'static')}>
                <option value="">Biarkan</option>
                <option value="auto">Otomatis (router)</option>
                <option value="static">Statis</option>
              </Select>
            </Field>
            {mode6 === 'static' ? (
              <>
                <Field label="Alamat IPv6/prefix" htmlFor={`addr6-${i.name}`} help="mis. 2001:db8::10/64">
                  <Input id={`addr6-${i.name}`} spellCheck={false} autoCapitalize="off" value={address6} onChange={(e) => setAddress6(e.target.value)} />
                </Field>
                <Field label="Gateway IPv6" htmlFor={`gw6-${i.name}`} help="opsional, sering fe80::1">
                  <Input id={`gw6-${i.name}`} spellCheck={false} autoCapitalize="off" value={gw6} onChange={(e) => setGw6(e.target.value)} />
                </Field>
              </>
            ) : null}
          </div>
          <SubmitBtn label="Terapkan" k={`sys.net ${i.name}`} />
        </form>
      ) : null}
    </Card>
  )
}

/* ---------- SSH ---------- */
export function SecSSH() {
  const { act, guard } = useAdmin()
  const { st, err, job, reloadJob, load } = useSys()
  const busy = job?.state === 'running' || !!st?.checkpoint
  const ssh = st?.ssh
  const [user, setUser] = useState('')
  const [key, setKey] = useState('')
  const [pw, setPw] = useState<boolean | null>(null)
  const [root, setRoot] = useState('')
  const anyKey = !!ssh?.users.some((u) => u.keys.length)

  const addKey = async (e: React.FormEvent) => {
    e.preventDefault()
    const u = user || ssh?.users[0]?.name || ''
    if (!guard('sys.key.add', true) || !key.trim()) return
    if (await act('sys.key.add', 'api/v1/system/ssh/keys', { user: u, key })) setKey('')
    await load()
  }
  const harden = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!guard('sys.ssh', true) || !ssh) return
    const password = pw ?? ssh.password
    const root_login = root || ssh.root_login
    await act('sys.ssh', 'api/v1/system/ssh', { password, root_login }, {
      title: 'Terapkan pengaturan SSH?',
      text: 'Sesi SSH yang sedang terbuka tidak terputus. Coba masuk dari terminal BARU; kalau tidak dipertahankan dalam 2 menit, pengaturan lama kembali sendiri.',
      okLabel: 'Terapkan',
    })
    await reloadJob()
    await load()
  }

  return (
    <>
      <SectionHead title="SSH">Kunci untuk masuk, lalu matikan login dengan kata sandi.</SectionHead>
      <div className="grid gap-4">
        <Loading err={err} st={st} />
        <NetJob job={job} />
        {ssh && !ssh.installed ? <Alert tone="warn">openssh-server tidak terpasang.</Alert> : null}
        {ssh?.installed ? (
          <>
            <Card className="grid gap-4 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">Kunci yang boleh masuk</h2>
              {ssh.users.map((u) => (
                <div key={u.name} className="grid gap-1.5">
                  <p className="flex items-center gap-2 text-sm font-medium">
                    <span className="font-mono">{u.name}</span>
                    {u.sudo && u.name !== 'root' ? <Badge variant="outline">sudo</Badge> : null}
                    <span className="text-muted-foreground">· {u.keys.length} kunci</span>
                  </p>
                  {u.keys.map((k) => (
                    <div key={k.fingerprint} className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border px-3 py-2 text-sm">
                      <span className="min-w-0 flex-1 basis-56">
                        <span className="block font-medium">{k.comment || k.type}</span>
                        <span className="block break-all font-mono text-xs text-muted-foreground">{k.fingerprint}</span>
                      </span>
                      {k.options ? <Badge variant="outline">ada opsi</Badge> : null}
                      <ActBtn
                        root
                        danger
                        label="Hapus"
                        k={`sys.key.del ${k.fingerprint}`}
                        onClick={async () => {
                          await act(`sys.key.del ${k.fingerprint}`, 'api/v1/system/ssh/keys/remove', { user: u.name, fingerprint: k.fingerprint }, {
                            title: `Hapus kunci ${k.comment || ''}?`,
                            text: `Pemilik kunci ini tidak bisa masuk lagi sebagai ${u.name}.`,
                            okLabel: 'Hapus',
                            danger: true,
                          })
                          await load()
                        }}
                      />
                    </div>
                  ))}
                </div>
              ))}
              <form className="grid max-w-2xl gap-3 border-t pt-4" onSubmit={addKey}>
                <div className="grid gap-3 sm:grid-cols-[12rem_1fr] sm:items-start">
                  <Field label="Untuk pengguna" htmlFor="key-user">
                    <Select id="key-user" value={user || ssh.users[0]?.name} onChange={(e) => setUser(e.target.value)}>
                      {ssh.users.map((u) => (
                        <option key={u.name} value={u.name}>
                          {u.name}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  <Field label="Kunci publik" htmlFor="key-pub" help="Isi berkas ~/.ssh/id_ed25519.pub di perangkat Anda.">
                    <Textarea id="key-pub" rows={3} spellCheck={false} autoComplete="off" placeholder="ssh-ed25519 AAAA… nama@perangkat" value={key} onChange={(e) => setKey(e.target.value)} />
                  </Field>
                </div>
                <SubmitBtn label="Tambah kunci" k="sys.key.add" />
              </form>
            </Card>

            <Card className="grid gap-4 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">Cara masuk</h2>
              <Note>
                Sekarang: login sandi {ssh.password ? 'nyala' : 'mati'} · root {ssh.root_login} · port {ssh.ports.join(', ')}
              </Note>
              {!ssh.dropin ? (
                <Alert tone="warn">sshd_config tidak meng-include sshd_config.d — atur di berkas itu langsung.</Alert>
              ) : busy ? (
                <Note>Menunggu perubahan sebelumnya dipertahankan atau dipulihkan.</Note>
              ) : (
                <form className="grid max-w-xl gap-3" onSubmit={harden}>
                  <Check
                    checked={!(pw ?? ssh.password)}
                    onChange={(e) => setPw(!e.target.checked)}
                    label="Matikan login dengan kata sandi (hanya kunci)"
                    disabled={!anyKey && ssh.password}
                  />
                  {!anyKey ? <Note>Tambahkan kunci dulu — tanpa kunci, mematikan kata sandi berarti tidak ada yang bisa masuk.</Note> : null}
                  <Field label="Login sebagai root" htmlFor="root-login">
                    <Select id="root-login" value={root || ssh.root_login} onChange={(e) => setRoot(e.target.value)}>
                      <option value="no">tidak boleh</option>
                      <option value="prohibit-password">hanya dengan kunci</option>
                      <option value="yes">boleh (kunci atau sandi)</option>
                    </Select>
                  </Field>
                  <SubmitBtn label="Terapkan" k="sys.ssh" />
                </form>
              )}
            </Card>
          </>
        ) : null}
      </div>
    </>
  )
}

/* ---------- Firewall ---------- */
export function SecFirewall() {
  const { act, guard } = useAdmin()
  const { st, err, job, reloadJob, load } = useSys()
  const fw = st?.firewall
  const busy = job?.state === 'running' || !!st?.checkpoint
  const [ports, setPorts] = useState<string | null>(null)
  const [tailnet, setTailnet] = useState<boolean | null>(null)
  const [miss, setMiss] = useState('')
  const portText = ports ?? (fw?.config.ports || []).map((p) => `${p.proto}:${p.port}`).join('\n')
  const apply = async (enabled: boolean) => {
    const k = 'sys.firewall'
    if (!guard(k, true) || !fw) return
    const list = portText.split(/[\s,]+/).filter(Boolean).map((p) => (/^\d+$/.test(p) ? `tcp:${p}` : p))
    const badP = list.find((p) => !/^(tcp|udp):\d{1,5}$/.test(p))
    if (badP) return setMiss(`"${badP}" bukan port: tulis 443, tcp:443, atau udp:51820`)
    await act(k, 'api/v1/system/firewall', { enabled, tailnet: tailnet ?? fw.config.tailnet, ports: list }, enabled ? {
      title: 'Nyalakan firewall?',
      text: `Semua koneksi masuk ditolak kecuali port SSH & issboard (${fw.must.map((p) => p.port).join(', ')})${list.length ? ' dan ' + list.join(', ') : ''}. Kalau tidak dipertahankan dalam 2 menit, aturan lama kembali sendiri.`,
      okLabel: 'Nyalakan',
    } : { title: 'Matikan firewall issboard?', text: 'Tabel inet issboard dilepas; aturan firewall lain (Docker, milik Anda) tidak disentuh.', okLabel: 'Matikan' })
    await reloadJob()
    await load()
  }
  return (
    <>
      <SectionHead title="Firewall">Tolak koneksi masuk kecuali port yang Anda buka. SSH dan issboard selalu terbuka.</SectionHead>
      <div className="grid gap-4">
        <Loading err={err} st={st} />
        <NetJob job={job} />
        {fw && !fw.installed ? (
          <Alert tone="warn">
            nftables belum terpasang —{' '}
            <a href="#apt" className="underline">
              pasang lewat Paket
            </a>
            .
          </Alert>
        ) : null}
        {fw?.other ? <Alert tone="warn">{fw.other} aktif — firewall diatur di sana; issboard tidak menimpanya.</Alert> : null}
        {fw?.installed && !fw.other ? (
          <Card className="grid gap-4 p-4 md:p-5">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-base font-semibold tracking-tight">Firewall issboard</h2>
              <Badge variant={fw.active ? 'secondary' : 'outline'}>{fw.active ? 'nyala' : 'mati'}</Badge>
            </div>
            <Note>Selalu terbuka: {fw.must.map((p) => `${p.proto}:${p.port}`).join(', ')} (SSH dan issboard).</Note>
            {busy ? (
              <Note>Menunggu perubahan sebelumnya dipertahankan atau dipulihkan.</Note>
            ) : (
              <form
                className="grid max-w-xl gap-3"
                onSubmit={(e) => {
                  e.preventDefault()
                  void apply(true)
                }}
                noValidate
              >
                <Field label="Port lain yang dibuka" htmlFor="fw-ports" help="Satu per baris: 443, tcp:8443, udp:51820.">
                  <Textarea
                    id="fw-ports"
                    rows={4}
                    spellCheck={false}
                    value={portText}
                    aria-invalid={!!miss || undefined}
                    onChange={(e) => {
                      setPorts(e.target.value)
                      setMiss('')
                    }}
                  />
                </Field>
                {miss ? <p className="text-sm text-crit">{miss}</p> : null}
                <Check checked={tailnet ?? fw.config.tailnet} onChange={(e) => setTailnet(e.target.checked)} label="Izinkan semua dari tailnet (tailscale0)" />
                <BtnRow>
                  <SubmitBtn label={fw.active ? 'Terapkan' : 'Nyalakan firewall'} k="sys.firewall" />
                </BtnRow>
                {fw.active ? (
                  <div>
                    <Button type="button" size="sm" variant="ghost" onClick={() => apply(false)}>
                      Matikan firewall
                    </Button>
                  </div>
                ) : null}
              </form>
            )}
            <Note>Port yang diterbitkan container Docker tidak disaring aturan ini — batasi di compose (mis. 127.0.0.1:8080:80).</Note>
          </Card>
        ) : null}
      </div>
    </>
  )
}

/* ---------- Pengguna & sudo ----------
   Membuat pengguna admin (boleh sudo) dan mengatur siapa yang boleh sudo.
   Menghapus pengguna sengaja tidak ada di sini. */
export function SecUsers() {
  const { act, guard } = useAdmin()
  const { st, err, load } = useSys()
  const [f, setF] = useState({ name: '', pw: '', pw2: '', sudo: true, key: '' })
  const [msg, setMsg] = useState('')
  const users = st?.ssh.users || []
  const canSudo = !!st?.sudo_installed && !!st?.sudo_group

  const add = async () => {
    setMsg('')
    if (f.pw !== f.pw2) return setMsg('Kedua kata sandi tidak sama.')
    if (f.pw.length < 10) return setMsg('Kata sandi minimal 10 karakter.')
    if (!guard('sys.user.add', true)) return
    if (await act('sys.user.add', 'api/v1/system/users', { name: f.name, password: f.pw, sudo: f.sudo && canSudo, key: f.key })) {
      setF({ name: '', pw: '', pw2: '', sudo: true, key: '' })
      await load()
    } else setF((x) => ({ ...x, pw: '', pw2: '' }))
  }
  const setSudo = async (user: string, on: boolean) => {
    if (!guard('sys.sudo.' + user, true)) return
    await act('sys.sudo.' + user, 'api/v1/system/users/sudo', { user, sudo: on }, on
      ? undefined
      : { title: `Cabut sudo ${user}?`, text: `${user} tidak bisa lagi menjalankan perintah sebagai root.`, okLabel: 'Cabut', danger: true })
    await load()
  }
  const installSudo = async () => {
    if (!guard('apt.run', true)) return
    if (await act('apt.run', 'api/v1/apt/run', { op: 'install', packages: ['sudo'] })) await load()
  }

  return (
    <>
      <SectionHead title="Pengguna">Pengguna yang bisa login ke server, dan siapa yang boleh sudo.</SectionHead>
      <div className="grid gap-4">
        <Loading err={err} st={st} />
        {st ? (
          <>
            {!canSudo ? (
              <Alert tone="warn">
                <span className="flex flex-wrap items-center gap-3">
                  Paket sudo belum terpasang — pengguna admin butuh sudo.
                  <ActBtn root label="Pasang sudo" k="apt.run" onClick={() => void installSudo()} />
                </span>
              </Alert>
            ) : null}
            <Card className="grid gap-3 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">Pengguna login</h2>
              <ul className="divide-y">
                {users.map((u) => (
                  <li key={u.name} className="flex flex-wrap items-center gap-2 py-2.5">
                    <span className="font-mono text-sm font-semibold">{u.name}</span>
                    {u.name === 'root' ? <Badge variant="outline">root</Badge> : u.sudo ? <Badge variant="secondary">admin · sudo</Badge> : null}
                    <span className="text-sm text-muted-foreground">· {u.keys.length} kunci SSH</span>
                    {u.name !== 'root' && canSudo ? (
                      <span className="ml-auto">
                        <ActBtn
                          root
                          danger={u.sudo}
                          label={u.sudo ? 'Cabut sudo' : 'Jadikan admin'}
                          k={'sys.sudo.' + u.name}
                          onClick={() => void setSudo(u.name, !u.sudo)}
                        />
                      </span>
                    ) : null}
                  </li>
                ))}
              </ul>
              {!users.some((u) => u.name !== 'root' && u.sudo) ? (
                <Note>Belum ada pengguna admin selain root. Buat satu di bawah, lalu login SSH sebagai pengguna itu, bukan root.</Note>
              ) : null}
            </Card>

            <Card className="grid gap-4 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">Buat pengguna</h2>
              <form
                className="grid max-w-xl gap-3"
                onSubmit={(e) => {
                  e.preventDefault()
                  void add()
                }}
              >
                <Field label="Nama" htmlFor="u-name">
                  <Input
                    id="u-name"
                    required
                    autoCapitalize="off"
                    spellCheck={false}
                    placeholder="admin"
                    value={f.name}
                    onChange={(e) => setF((x) => ({ ...x, name: e.target.value.toLowerCase() }))}
                  />
                </Field>
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label="Kata sandi (untuk sudo)" htmlFor="u-pw">
                    <Input id="u-pw" type="password" autoComplete="new-password" required value={f.pw} onChange={(e) => setF((x) => ({ ...x, pw: e.target.value }))} />
                  </Field>
                  <Field label="Ulangi" htmlFor="u-pw2">
                    <Input id="u-pw2" type="password" autoComplete="new-password" required value={f.pw2} onChange={(e) => setF((x) => ({ ...x, pw2: e.target.value }))} />
                  </Field>
                </div>
                <Field label="Kunci SSH (opsional)" htmlFor="u-key" help="Isi berkas ~/.ssh/id_ed25519.pub di perangkat Anda.">
                  <Textarea
                    id="u-key"
                    rows={3}
                    className="font-mono text-xs"
                    placeholder="ssh-ed25519 AAAA… nama@perangkat"
                    value={f.key}
                    onChange={(e) => setF((x) => ({ ...x, key: e.target.value }))}
                  />
                </Field>
                <Check checked={f.sudo && canSudo} disabled={!canSudo} onChange={(e) => setF((x) => ({ ...x, sudo: e.target.checked }))} label="Admin — boleh sudo" />
                {msg ? <p className="text-sm text-crit">{msg}</p> : null}
                <SubmitBtn label="Buat pengguna" k="sys.user.add" />
              </form>
            </Card>
          </>
        ) : null}
      </div>
    </>
  )
}
