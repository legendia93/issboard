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
import { tr } from '@/lib/i18n'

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
  if (err) return <Alert tone="warn">{tr('Keadaan sistem gagal dimuat', 'Failed to load system state')}: {err}</Alert>
  if (!st) return <Note>{tr('Memuat…', 'Loading…')}</Note>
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
        <b>{ck.what}</b> — {left > 0 ? <>{tr('pulih sendiri dalam', 'reverts on its own in')} <b className="tabular-nums">{mmss}</b> {tr('kecuali dipertahankan.', 'unless kept.')}</> : tr('sedang dipulihkan…', 'reverting…')}
      </p>
      {ck.new_addr && location.hostname !== ck.new_addr ? (
        <p className="text-sm">
          {tr('Alamat baru:', 'New address:')}{' '}
          <a className="underline" href={`${location.protocol}//${ck.new_addr}${location.port ? ':' + location.port : ''}${location.pathname}${location.hash}`}>
            {ck.new_addr}
          </a>{' '}
          {tr('— kalau halaman ini dibuka lewat alamat lama di LAN, buka yang baru dan tekan Pertahankan di sana.', '— if this page was opened via the old LAN address, open the new one and press Keep there.')}
        </p>
      ) : null}
      <BtnRow>
        <ActBtn root variant="default" label={tr('Pertahankan', 'Keep')} k="sys.keep" onClick={async () => { await act('sys.keep', 'api/v1/system/keep', null); setCk(null) }} />
        <ActBtn root label={tr('Pulihkan sekarang', 'Revert now')} k="sys.revert" onClick={() => act('sys.revert', 'api/v1/system/revert', null)} />
      </BtnRow>
    </Alert>
  )
}

function NetJob({ job }: { job: ReturnType<typeof useJob>['job'] }) {
  return job && job.state !== 'none' ? (
    <Card className="p-4 md:p-5">
      <JobLog job={job} title={tr('Perubahan terakhir', 'Last change')} />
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
      <SectionHead title={tr('Nama & waktu', 'Name & time')}>{tr('Nama server, zona waktu, dan sinkron jam.', 'Server name, time zone and clock sync.')}</SectionHead>
      <div className="grid gap-4">
        <Loading err={err} st={st} />
        {st ? (
          <>
            <Card className="grid gap-4 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">{tr('Nama host', 'Hostname')}</h2>
              <form
                className="flex max-w-xl flex-wrap items-end gap-2"
                onSubmit={(e) => {
                  e.preventDefault()
                  if (name) void set('hostname', name)
                }}
              >
                <Field label={tr(`Sekarang: ${st.hostname}`, `Current: ${st.hostname}`)} htmlFor="hostname" className="min-w-48 flex-1">
                  <Input id="hostname" placeholder={st.hostname} autoCapitalize="off" spellCheck={false} value={name} onChange={(e) => setName(e.target.value.toLowerCase())} />
                </Field>
                <Button type="submit" variant="outline">
                  {tr('Ganti', 'Change')}
                </Button>
              </form>
              <Note>{tr("Huruf kecil, angka, dan '-'. Baris 127.0.1.1 di /etc/hosts ikut diperbarui.", "Lowercase letters, digits and '-'. The 127.0.1.1 line in /etc/hosts is updated too.")}</Note>
            </Card>
            <Card className="grid gap-4 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">{tr('Waktu', 'Time')}</h2>
              <form
                className="flex max-w-xl flex-wrap items-end gap-2"
                onSubmit={(e) => {
                  e.preventDefault()
                  if (tz && tz !== st.timezone) void set('timezone', tz)
                }}
              >
                <Field label={tr('Zona waktu', 'Time zone')} htmlFor="tz" className="min-w-48 flex-1">
                  <Select id="tz" value={tz || st.timezone} onChange={(e) => setTz(e.target.value)}>
                    {(st.timezones?.length ? st.timezones : [st.timezone]).map((z) => (
                      <option key={z} value={z}>
                        {z}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Button type="submit" variant="outline">
                  {tr('Simpan', 'Save')}
                </Button>
              </form>
              <div className="flex flex-wrap items-center gap-3 text-sm">
                <span>
                  {tr('Sinkron jam (NTP)', 'Clock sync (NTP)')}: {st.ntp ? (st.ntp_synced ? tr('nyala, tersinkron', 'on, synced') : tr('nyala, belum tersinkron', 'on, not synced yet')) : tr('mati', 'off')}
                </span>
                <ActBtn root label={st.ntp ? tr('Matikan', 'Turn off') : tr('Nyalakan', 'Turn on')} k="sys.ntp" onClick={() => set('ntp', st.ntp ? 'off' : 'on')} />
              </div>
              {!st.can_ntp ? (
                <Note>
                  {tr('Butuh paket systemd-timesyncd —', 'Needs the systemd-timesyncd package —')}{' '}
                  <a href="#katalog/cari" className="underline">
                    {tr('pasang lewat Katalog → Cari paket', 'install via Catalog → Find packages')}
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
      <SectionHead title={tr('Jaringan', 'Network')}>{tr('IP per antarmuka. Perubahan pulih sendiri dalam 2 menit kecuali Anda menekan Pertahankan.', 'IP per interface. Changes revert on their own after 2 minutes unless you press Keep.')}</SectionHead>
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
      title: tr(`Ubah ${i.name}?`, `Change ${i.name}?`),
      text:
        mode === 'static'
          ? tr(`${i.name} memakai ${address} lewat ${gw}. Kalau halaman ini tidak bisa menekan Pertahankan dalam 2 menit, config lama kembali sendiri.`, `${i.name} uses ${address} via ${gw}. If this page cannot press Keep within 2 minutes, the old config comes back on its own.`)
          : tr(`${i.name} meminta alamat lewat DHCP — alamatnya bisa berubah. Config lama kembali sendiri bila tidak dipertahankan dalam 2 menit.`, `${i.name} gets its address via DHCP — the address may change. The old config comes back on its own unless kept within 2 minutes.`),
      okLabel: tr('Terapkan', 'Apply'),
    })
    await onStart()
  }
  return (
    <Card className="grid gap-4 p-4 md:p-5">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="font-mono text-base font-semibold">{i.name}</h2>
        <Badge variant={i.state === 'up' ? 'secondary' : 'outline'}>{i.state}</Badge>
        <Badge variant="outline">{i.backend || tr('tidak diketahui', 'unknown')}{i.method ? ` · ${i.method}` : ''}</Badge>
      </div>
      <KV
        rows={[
          [tr('Alamat', 'Address'), i.addrs.length ? <span className="break-all font-mono text-xs">{i.addrs.join('  ')}</span> : '—'],
          ['MAC', <span className="font-mono text-xs">{i.mac || '—'}</span>],
        ]}
      />
      {i.note ? <Note>{i.note}</Note> : null}
      {i.writable && !busy ? (
        <form className="grid max-w-2xl gap-4" onSubmit={submit} noValidate>
          <div className="flex flex-wrap gap-2" role="radiogroup" aria-label={tr('Cara mendapat alamat', 'How to get an address')}>
            {(['dhcp', 'static'] as const).map((m) => (
              <Button key={m} type="button" size="sm" variant={mode === m ? 'default' : 'outline'} aria-pressed={mode === m} onClick={() => setMode(m)}>
                {m === 'dhcp' ? tr('DHCP (otomatis)', 'DHCP (automatic)') : tr('IP statis', 'Static IP')}
              </Button>
            ))}
          </div>
          {mode === 'static' ? (
            <div className="grid gap-4 sm:grid-cols-3">
              <Field label={tr('Alamat/prefix', 'Address/prefix')} htmlFor={`addr-${i.name}`} help={tr('mis. 192.168.1.10/24', 'e.g. 192.168.1.10/24')}>
                <Input id={`addr-${i.name}`} inputMode="decimal" spellCheck={false} value={address} onChange={(e) => setAddress(e.target.value)} />
              </Field>
              <Field label="Gateway" htmlFor={`gw-${i.name}`}>
                <Input id={`gw-${i.name}`} inputMode="decimal" spellCheck={false} value={gw} onChange={(e) => setGw(e.target.value)} />
              </Field>
              <Field label="DNS" htmlFor={`dns-${i.name}`} help={tr('pisahkan dengan koma', 'comma separated')}>
                <Input id={`dns-${i.name}`} inputMode="decimal" spellCheck={false} placeholder="1.1.1.1, 9.9.9.9" value={dns} onChange={(e) => setDns(e.target.value)} />
              </Field>
            </div>
          ) : null}
          <div className="grid gap-4 sm:grid-cols-3 sm:items-start">
            <Field label="IPv6" htmlFor={`v6-${i.name}`}>
              <Select id={`v6-${i.name}`} value={mode6} onChange={(e) => setMode6(e.target.value as '' | 'auto' | 'static')}>
                <option value="">{tr('Biarkan', 'Leave as is')}</option>
                <option value="auto">{tr('Otomatis (router)', 'Automatic (router)')}</option>
                <option value="static">{tr('Statis', 'Static')}</option>
              </Select>
            </Field>
            {mode6 === 'static' ? (
              <>
                <Field label={tr('Alamat IPv6/prefix', 'IPv6 address/prefix')} htmlFor={`addr6-${i.name}`} help={tr('mis. 2001:db8::10/64', 'e.g. 2001:db8::10/64')}>
                  <Input id={`addr6-${i.name}`} spellCheck={false} autoCapitalize="off" value={address6} onChange={(e) => setAddress6(e.target.value)} />
                </Field>
                <Field label="Gateway IPv6" htmlFor={`gw6-${i.name}`} help={tr('opsional, sering fe80::1', 'optional, often fe80::1')}>
                  <Input id={`gw6-${i.name}`} spellCheck={false} autoCapitalize="off" value={gw6} onChange={(e) => setGw6(e.target.value)} />
                </Field>
              </>
            ) : null}
          </div>
          <SubmitBtn label={tr('Terapkan', 'Apply')} k={`sys.net ${i.name}`} />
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
      title: tr('Terapkan pengaturan SSH?', 'Apply SSH settings?'),
      text: tr('Sesi SSH yang sedang terbuka tidak terputus. Coba masuk dari terminal BARU; kalau tidak dipertahankan dalam 2 menit, pengaturan lama kembali sendiri.', 'Open SSH sessions are not dropped. Try logging in from a NEW terminal; if not kept within 2 minutes, the old settings come back on their own.'),
      okLabel: tr('Terapkan', 'Apply'),
    })
    await reloadJob()
    await load()
  }

  return (
    <>
      <SectionHead title="SSH">{tr('Kunci untuk masuk, lalu matikan login dengan kata sandi.', 'Keys to log in, then turn off password login.')}</SectionHead>
      <div className="grid gap-4">
        <Loading err={err} st={st} />
        <NetJob job={job} />
        {ssh && !ssh.installed ? <Alert tone="warn">{tr('openssh-server tidak terpasang.', 'openssh-server is not installed.')}</Alert> : null}
        {ssh?.installed ? (
          <>
            <Card className="grid gap-4 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">{tr('Kunci yang boleh masuk', 'Authorized keys')}</h2>
              {ssh.users.map((u) => (
                <div key={u.name} className="grid gap-1.5">
                  <p className="flex items-center gap-2 text-sm font-medium">
                    <span className="font-mono">{u.name}</span>
                    {u.sudo && u.name !== 'root' ? <Badge variant="outline">sudo</Badge> : null}
                    <span className="text-muted-foreground">· {u.keys.length} {tr('kunci', 'keys')}</span>
                  </p>
                  {u.keys.map((k) => (
                    <div key={k.fingerprint} className="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-md border px-3 py-2 text-sm">
                      <span className="min-w-0 flex-1 basis-56">
                        <span className="block font-medium">{k.comment || k.type}</span>
                        <span className="block break-all font-mono text-xs text-muted-foreground">{k.fingerprint}</span>
                      </span>
                      {k.options ? <Badge variant="outline">{tr('ada opsi', 'has options')}</Badge> : null}
                      <ActBtn
                        root
                        danger
                        label={tr('Hapus', 'Delete')}
                        k={`sys.key.del ${k.fingerprint}`}
                        onClick={async () => {
                          await act(`sys.key.del ${k.fingerprint}`, 'api/v1/system/ssh/keys/remove', { user: u.name, fingerprint: k.fingerprint }, {
                            title: tr(`Hapus kunci ${k.comment || ''}?`, `Delete key ${k.comment || ''}?`),
                            text: tr(`Pemilik kunci ini tidak bisa masuk lagi sebagai ${u.name}.`, `The owner of this key can no longer log in as ${u.name}.`),
                            okLabel: tr('Hapus', 'Delete'),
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
                  <Field label={tr('Untuk pengguna', 'For user')} htmlFor="key-user">
                    <Select id="key-user" value={user || ssh.users[0]?.name} onChange={(e) => setUser(e.target.value)}>
                      {ssh.users.map((u) => (
                        <option key={u.name} value={u.name}>
                          {u.name}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  <Field label={tr('Kunci publik', 'Public key')} htmlFor="key-pub" help={tr('Isi berkas ~/.ssh/id_ed25519.pub di perangkat Anda.', 'The contents of ~/.ssh/id_ed25519.pub on your device.')}>
                    <Textarea id="key-pub" rows={3} spellCheck={false} autoComplete="off" placeholder={tr('ssh-ed25519 AAAA… nama@perangkat', 'ssh-ed25519 AAAA… name@device')} value={key} onChange={(e) => setKey(e.target.value)} />
                  </Field>
                </div>
                <SubmitBtn label={tr('Tambah kunci', 'Add key')} k="sys.key.add" />
              </form>
            </Card>

            <Card className="grid gap-4 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">{tr('Cara masuk', 'Login methods')}</h2>
              <Note>
                {tr('Sekarang: login sandi', 'Now: password login')} {ssh.password ? tr('nyala', 'on') : tr('mati', 'off')} · root {ssh.root_login} · port {ssh.ports.join(', ')}
              </Note>
              {!ssh.dropin ? (
                <Alert tone="warn">{tr('sshd_config tidak meng-include sshd_config.d — atur di berkas itu langsung.', 'sshd_config does not include sshd_config.d — edit that file directly.')}</Alert>
              ) : busy ? (
                <Note>{tr('Menunggu perubahan sebelumnya dipertahankan atau dipulihkan.', 'Waiting for the previous change to be kept or reverted.')}</Note>
              ) : (
                <form className="grid max-w-xl gap-3" onSubmit={harden}>
                  <Check
                    checked={!(pw ?? ssh.password)}
                    onChange={(e) => setPw(!e.target.checked)}
                    label={tr('Matikan login dengan kata sandi (hanya kunci)', 'Turn off password login (keys only)')}
                    disabled={!anyKey && ssh.password}
                  />
                  {!anyKey ? <Note>{tr('Tambahkan kunci dulu — tanpa kunci, mematikan kata sandi berarti tidak ada yang bisa masuk.', 'Add a key first — without one, turning off passwords means nobody can log in.')}</Note> : null}
                  <Field label={tr('Login sebagai root', 'Root login')} htmlFor="root-login">
                    <Select id="root-login" value={root || ssh.root_login} onChange={(e) => setRoot(e.target.value)}>
                      <option value="no">{tr('tidak boleh', 'not allowed')}</option>
                      <option value="prohibit-password">{tr('hanya dengan kunci', 'key only')}</option>
                      <option value="yes">{tr('boleh (kunci atau sandi)', 'allowed (key or password)')}</option>
                    </Select>
                  </Field>
                  <SubmitBtn label={tr('Terapkan', 'Apply')} k="sys.ssh" />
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
    if (badP) return setMiss(tr(`"${badP}" bukan port: tulis 443, tcp:443, atau udp:51820`, `"${badP}" is not a port: write 443, tcp:443 or udp:51820`))
    await act(k, 'api/v1/system/firewall', { enabled, tailnet: tailnet ?? fw.config.tailnet, ports: list }, enabled ? {
      title: tr('Nyalakan firewall?', 'Turn on the firewall?'),
      text: tr(`Semua koneksi masuk ditolak kecuali port SSH & issboard (${fw.must.map((p) => p.port).join(', ')})${list.length ? ' dan ' + list.join(', ') : ''}. Kalau tidak dipertahankan dalam 2 menit, aturan lama kembali sendiri.`, `All incoming connections are refused except the SSH & issboard ports (${fw.must.map((p) => p.port).join(', ')})${list.length ? ' and ' + list.join(', ') : ''}. If not kept within 2 minutes, the old rules come back on their own.`),
      okLabel: tr('Nyalakan', 'Turn on'),
    } : { title: tr('Matikan firewall issboard?', 'Turn off the issboard firewall?'), text: tr('Tabel inet issboard dilepas; aturan firewall lain (Docker, milik Anda) tidak disentuh.', 'The issboard inet table is removed; other firewall rules (Docker, your own) are not touched.'), okLabel: tr('Matikan', 'Turn off') })
    await reloadJob()
    await load()
  }
  return (
    <>
      <SectionHead title="Firewall">{tr('Tolak koneksi masuk kecuali port yang Anda buka. SSH dan issboard selalu terbuka.', 'Refuse incoming connections except the ports you open. SSH and issboard are always open.')}</SectionHead>
      <div className="grid gap-4">
        <Loading err={err} st={st} />
        <NetJob job={job} />
        {fw && !fw.installed ? (
          <Alert tone="warn">
            {tr('nftables belum terpasang —', 'nftables is not installed —')}{' '}
            <a href="#katalog/cari" className="underline">
              {tr('pasang lewat Katalog → Cari paket', 'install via Catalog → Find packages')}
            </a>
            .
          </Alert>
        ) : null}
        {fw?.other ? <Alert tone="warn">{fw.other} {tr('aktif — firewall diatur di sana; issboard tidak menimpanya.', 'is active — the firewall is managed there; issboard does not override it.')}</Alert> : null}
        {fw?.installed && !fw.other ? (
          <Card className="grid gap-4 p-4 md:p-5">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-base font-semibold tracking-tight">Firewall issboard</h2>
              <Badge variant={fw.active ? 'secondary' : 'outline'}>{fw.active ? tr('nyala', 'on') : tr('mati', 'off')}</Badge>
            </div>
            <Note>{tr('Selalu terbuka', 'Always open')}: {fw.must.map((p) => `${p.proto}:${p.port}`).join(', ')} ({tr('SSH dan issboard', 'SSH and issboard')}).</Note>
            {busy ? (
              <Note>{tr('Menunggu perubahan sebelumnya dipertahankan atau dipulihkan.', 'Waiting for the previous change to be kept or reverted.')}</Note>
            ) : (
              <form
                className="grid max-w-xl gap-3"
                onSubmit={(e) => {
                  e.preventDefault()
                  void apply(true)
                }}
                noValidate
              >
                <Field label={tr('Port lain yang dibuka', 'Other open ports')} htmlFor="fw-ports" help={tr('Satu per baris: 443, tcp:8443, udp:51820.', 'One per line: 443, tcp:8443, udp:51820.')}>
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
                <Check checked={tailnet ?? fw.config.tailnet} onChange={(e) => setTailnet(e.target.checked)} label={tr('Izinkan semua dari tailnet (tailscale0)', 'Allow everything from the tailnet (tailscale0)')} />
                <BtnRow>
                  <SubmitBtn label={fw.active ? tr('Terapkan', 'Apply') : tr('Nyalakan firewall', 'Turn on firewall')} k="sys.firewall" />
                </BtnRow>
                {fw.active ? (
                  <div>
                    <Button type="button" size="sm" variant="ghost" onClick={() => apply(false)}>
                      {tr('Matikan firewall', 'Turn off firewall')}
                    </Button>
                  </div>
                ) : null}
              </form>
            )}
            <Note>{tr('Port yang diterbitkan container Docker tidak disaring aturan ini — batasi di compose (mis. 127.0.0.1:8080:80).', 'Ports published by Docker containers are not filtered by these rules — restrict them in compose (e.g. 127.0.0.1:8080:80).')}</Note>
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
    if (f.pw !== f.pw2) return setMsg(tr('Kedua kata sandi tidak sama.', 'The passwords do not match.'))
    if (f.pw.length < 10) return setMsg(tr('Kata sandi minimal 10 karakter.', 'Password must be at least 10 characters.'))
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
      : { title: tr(`Cabut sudo ${user}?`, `Revoke sudo for ${user}?`), text: tr(`${user} tidak bisa lagi menjalankan perintah sebagai root.`, `${user} can no longer run commands as root.`), okLabel: tr('Cabut', 'Revoke'), danger: true })
    await load()
  }
  const installSudo = async () => {
    if (!guard('apt.run', true)) return
    if (await act('apt.run', 'api/v1/apt/run', { op: 'install', packages: ['sudo'] })) await load()
  }

  return (
    <>
      <SectionHead title={tr('Pengguna', 'Users')}>{tr('Pengguna yang bisa login ke server, dan siapa yang boleh sudo.', 'Users who can log in to the server, and who may sudo.')}</SectionHead>
      <div className="grid gap-4">
        <Loading err={err} st={st} />
        {st ? (
          <>
            {!canSudo ? (
              <Alert tone="warn">
                <span className="flex flex-wrap items-center gap-3">
                  {tr('Paket sudo belum terpasang — pengguna admin butuh sudo.', 'The sudo package is not installed — admin users need sudo.')}
                  <ActBtn root label={tr('Pasang sudo', 'Install sudo')} k="apt.run" onClick={() => void installSudo()} />
                </span>
              </Alert>
            ) : null}
            <Card className="grid gap-3 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">{tr('Pengguna login', 'Login users')}</h2>
              <ul className="divide-y">
                {users.map((u) => (
                  <li key={u.name} className="flex flex-wrap items-center gap-2 py-2.5">
                    <span className="font-mono text-sm font-semibold">{u.name}</span>
                    {u.name === 'root' ? <Badge variant="outline">root</Badge> : u.sudo ? <Badge variant="secondary">admin · sudo</Badge> : null}
                    <span className="text-sm text-muted-foreground">· {u.keys.length} {tr('kunci SSH', 'SSH keys')}</span>
                    {u.name !== 'root' && canSudo ? (
                      <span className="ml-auto">
                        <ActBtn
                          root
                          danger={u.sudo}
                          label={u.sudo ? tr('Cabut sudo', 'Revoke sudo') : tr('Jadikan admin', 'Make admin')}
                          k={'sys.sudo.' + u.name}
                          onClick={() => void setSudo(u.name, !u.sudo)}
                        />
                      </span>
                    ) : null}
                  </li>
                ))}
              </ul>
              {!users.some((u) => u.name !== 'root' && u.sudo) ? (
                <Note>{tr('Belum ada pengguna admin selain root. Buat satu di bawah, lalu login SSH sebagai pengguna itu, bukan root.', 'No admin users besides root yet. Create one below, then log in over SSH as that user, not root.')}</Note>
              ) : null}
            </Card>

            <Card className="grid gap-4 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">{tr('Buat pengguna', 'Create user')}</h2>
              <form
                className="grid max-w-xl gap-3"
                onSubmit={(e) => {
                  e.preventDefault()
                  void add()
                }}
              >
                <Field label={tr('Nama', 'Name')} htmlFor="u-name">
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
                  <Field label={tr('Kata sandi (untuk sudo)', 'Password (for sudo)')} htmlFor="u-pw">
                    <Input id="u-pw" type="password" autoComplete="new-password" required value={f.pw} onChange={(e) => setF((x) => ({ ...x, pw: e.target.value }))} />
                  </Field>
                  <Field label={tr('Ulangi', 'Repeat')} htmlFor="u-pw2">
                    <Input id="u-pw2" type="password" autoComplete="new-password" required value={f.pw2} onChange={(e) => setF((x) => ({ ...x, pw2: e.target.value }))} />
                  </Field>
                </div>
                <Field label={tr('Kunci SSH (opsional)', 'SSH key (optional)')} htmlFor="u-key" help={tr('Isi berkas ~/.ssh/id_ed25519.pub di perangkat Anda.', 'The contents of ~/.ssh/id_ed25519.pub on your device.')}>
                  <Textarea
                    id="u-key"
                    rows={3}
                    className="font-mono text-xs"
                    placeholder={tr('ssh-ed25519 AAAA… nama@perangkat', 'ssh-ed25519 AAAA… name@device')}
                    value={f.key}
                    onChange={(e) => setF((x) => ({ ...x, key: e.target.value }))}
                  />
                </Field>
                <Check checked={f.sudo && canSudo} disabled={!canSudo} onChange={(e) => setF((x) => ({ ...x, sudo: e.target.checked }))} label={tr('Admin — boleh sudo', 'Admin — may sudo')} />
                {msg ? <p className="text-sm text-crit">{msg}</p> : null}
                <SubmitBtn label={tr('Buat pengguna', 'Create user')} k="sys.user.add" />
              </form>
            </Card>
          </>
        ) : null}
      </div>
    </>
  )
}
