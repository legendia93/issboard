import { useEffect, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Field, Input, Select, Textarea } from '@/components/ui/form'
import { getJSON, usePoll } from '@/lib/api'
import { useAdmin } from './ctx'
import { JobLog, StepCard, useJob } from './steps'
import { ActBtn, BtnRow, Fold, FoldBody, InlineFold, KV, Note, SectionHead, SubmitBtn } from './ui'

interface DockerState {
  installed: boolean
  active: boolean
  version?: string
  compose?: 'plugin' | 'v1' | ''
  compose_version?: string
  source?: 'debian' | 'docker'
  data_root?: string
  log_driver?: string
  log_bounded: boolean
  group: boolean
  distro: string
  supported: boolean
  compose_note?: string
  pools: string[]
  busy?: string
}
interface Stack {
  name: string
  dir: string
  file: string
  pool?: string
  running: number
  total: number
  extra?: boolean
}
interface StackList {
  stacks: Stack[]
  external: { name: string; dir?: string; running: number; total: number }[]
  roots: { pool?: string; dir: string }[]
  pools: string[]
  docker: boolean
  error?: string
}

const SOURCE_LABEL = { debian: 'paket distro (docker.io)', docker: 'repo resmi Docker (docker-ce)' }

/* Siapkan Docker — pasang Docker Engine dengan pengaturan aman untuk server
   (log dibatasi, data boleh di dataset ZFS), lalu periksa hasilnya. */
export function SecDockerSetup() {
  const { act, guard } = useAdmin()
  const [st, setSt] = useState<DockerState | null>(null)
  const [err, setErr] = useState('')
  const [source, setSource] = useState<'debian' | 'docker'>('debian')
  const [pool, setPool] = useState('')
  const load = async () => {
    try {
      setSt(await getJSON<DockerState>('api/v1/docker'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(load, 60000)
  const { job, reload: reloadJob } = useJob('docker-install', load)
  const running = job?.state === 'running'

  const install = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!guard('docker.install', true)) return
    await act('docker.install', 'api/v1/docker/install', { source, pool }, {
      title: 'Pasang Docker?',
      text: `Docker Engine dari ${SOURCE_LABEL[source]}, data di ${pool ? `dataset ${pool}/docker` : '/var/lib/docker'}, log container dibatasi. issboard dinyalakan ulang sesaat di akhir.`,
      okLabel: 'Pasang',
    })
    await reloadJob()
  }

  return (
    <>
      <SectionHead title="Siapkan Docker">Pasang Docker Engine dengan pengaturan yang aman untuk server, lalu buat app di Stack.</SectionHead>
      <div className="grid gap-4">
        {err ? <Alert tone="warn">Keadaan Docker gagal dimuat: {err}</Alert> : !st ? <Note>Memuat…</Note> : null}
        {st ? (
          <>
            <StepCard
              n={1}
              title="Pasang Docker"
              done={st.installed}
              hint={st.installed ? `Docker ${st.version || ''} terpasang dari ${st.source ? SOURCE_LABEL[st.source] : 'sumber lain'}.` : 'Sekali saja, beberapa menit.'}
            >
              {!st.installed && !running ? (
                st.supported ? (
                  <form className="grid max-w-xl gap-4" onSubmit={install}>
                    <Field
                      label="Sumber"
                      htmlFor="docker-src"
                      help={source === 'debian' ? 'Ditandatangani distro, tanpa repo luar.' : 'Versi terbaru; kunci repo dicocokkan dengan sidik jari resmi Docker.'}
                    >
                      <Select id="docker-src" value={source} onChange={(e) => setSource(e.target.value as 'debian' | 'docker')}>
                        <option value="debian">Paket distro (bawaan)</option>
                        <option value="docker">Repo resmi Docker</option>
                      </Select>
                    </Field>
                    {st.compose_note && source === 'debian' ? <Alert tone="warn">{st.compose_note}</Alert> : null}
                    <Field label="Tempat data Docker" htmlFor="docker-root" help="Image dan volume. Hanya bisa dipilih sekarang; memindahkannya nanti merepotkan.">
                      <Select id="docker-root" value={pool} onChange={(e) => setPool(e.target.value)}>
                        <option value="">/var/lib/docker (disk sistem)</option>
                        {st.pools.map((p) => (
                          <option key={p} value={p}>
                            dataset {p}/docker
                          </option>
                        ))}
                      </Select>
                    </Field>
                    {st.busy ? <Note>{st.busy} — tunggu sampai selesai.</Note> : null}
                    <SubmitBtn label="Pasang Docker" k="docker.install" />
                  </form>
                ) : (
                  <Note>Pemasang otomatis hanya untuk Debian dan Ubuntu ({st.distro}).</Note>
                )
              ) : null}
              {job && job.state !== 'none' ? <JobLog job={job} title="Pekerjaan Docker" /> : null}
            </StepCard>

            {st.installed ? (
              <StepCard n={2} title="Periksa" done={st.active && !!st.compose && st.log_bounded && st.group} hint="Yang perlu benar sebelum app dijalankan.">
                <KV
                  rows={[
                    ['Layanan', st.active ? 'docker.service jalan' : <span className="text-crit">docker.service tidak jalan</span>],
                    ['Compose', st.compose ? `${st.compose === 'plugin' ? 'docker compose' : 'docker-compose (v1)'} ${st.compose_version || ''}` : <span className="text-crit">belum terpasang</span>],
                    ['Data', <span className="break-all font-mono text-xs">{st.data_root || '—'}</span>],
                    [
                      'Log container',
                      st.log_bounded ? (
                        `${st.log_driver}, ukurannya dibatasi`
                      ) : (
                        <span className="text-warn">{st.log_driver || 'json-file'} tanpa batas ukuran — bisa memenuhi disk</span>
                      ),
                    ],
                    ['issboard', st.group ? 'anggota grup docker' : <span className="text-crit">bukan anggota grup docker — container tidak terbaca</span>],
                  ]}
                />
                {!st.log_bounded && !running ? (
                  <div className="grid gap-1.5">
                    <div>
                      <ActBtn
                        root
                        label="Batasi log"
                        k="docker.logs"
                        onClick={async () => {
                          await act('docker.logs', 'api/v1/docker/logs', null, {
                            title: 'Batasi log container?',
                            text: 'daemon.json diberi batas 20 MB × 5 per container, lalu Docker di-restart: container berhenti sebentar dan yang tadi jalan dinyalakan lagi. Berlaku untuk container yang dibuat ulang sesudahnya.',
                            okLabel: 'Batasi',
                          })
                          await reloadJob()
                        }}
                      />
                    </div>
                    <Note>Container lama memakai batas baru setelah dibuat ulang (Stack → Perbarui image).</Note>
                  </div>
                ) : null}
                <Note>
                  Lanjut:{' '}
                  <a href="#stack" className="underline">
                    buat stack
                  </a>
                  .
                </Note>
              </StepCard>
            ) : null}
          </>
        ) : null}
      </div>
    </>
  )
}

const TEMPLATE = `services:
  app:
    image: nginx:stable
    restart: unless-stopped
    ports:
      - "127.0.0.1:8080:80"
`

/* Stack — satu app compose per folder. Simpan selalu divalidasi
   `docker compose config`; up/pull/hapus meminta kata sandi diketik ulang. */
export function SecStacks() {
  const { act } = useAdmin()
  const [d, setD] = useState<StackList | null>(null)
  const [err, setErr] = useState('')
  const load = async () => {
    try {
      setD(await getJSON<StackList>('api/v1/stacks'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(load, 30000)
  const { job, reload: reloadJob } = useJob('stack', load)
  const running = job?.state === 'running'
  const after = async () => {
    await reloadJob()
    await load()
  }

  return (
    <>
      <SectionHead title="Stack">Satu app compose per folder: tulis compose.yaml, simpan, lalu jalankan.</SectionHead>
      <div className="grid gap-4">
        {job && job.state !== 'none' ? (
          <Card className="p-4 md:p-5">
            <JobLog job={job} title="Pekerjaan stack" />
          </Card>
        ) : null}
        {err ? <Alert tone="warn">Daftar stack gagal dimuat: {err}</Alert> : !d ? <Note>Memuat…</Note> : null}
        {d && !d.docker ? (
          <Alert tone="warn">
            Docker belum terpasang.{' '}
            <a href="#docker" className="underline">
              Pasang dulu
            </a>
            .
          </Alert>
        ) : null}
        {d?.error ? <Alert tone="warn">{d.error}</Alert> : null}
        {d?.stacks.map((s) => (
          <StackFold key={s.name} s={s} running={running} onDone={after} />
        ))}
        {d && !d.stacks.length && d.docker ? <Note>Belum ada stack di {d.roots.map((r) => r.dir).join(' atau ')}.</Note> : null}
        {d?.docker ? <NewStack pools={d.pools} taken={d.stacks.map((s) => s.name)} onDone={after} /> : null}
        {d?.external.length ? (
          <InlineFold label={`${d.external.length} proyek compose dari folder lain`}>
            <Card className="p-4">
              <Note>Dijalankan dari folder lain. Kelola dari sini supaya bisa dijalankan, diperbarui, dan dilihat lognya; folder dan berkasnya tetap di tempatnya.</Note>
              <ul className="mt-2 divide-y text-sm">
                {d.external.map((x) => (
                  <li key={x.name} className="flex flex-wrap items-center gap-x-2 gap-y-1 py-2">
                    <span className="font-mono font-medium">{x.name}</span>
                    <span className="text-xs text-muted-foreground">
                      {x.running}/{x.total} jalan
                    </span>
                    {x.dir ? <span className="min-w-0 break-all font-mono text-xs text-muted-foreground">{x.dir}</span> : null}
                    {x.dir ? (
                      <span className="ml-auto">
                        <ActBtn
                          root
                          label="Kelola dari sini"
                          k={`stack.adopt ${x.dir}`}
                          onClick={async () => {
                            await act(`stack.adopt ${x.dir}`, 'api/v1/stacks/adopt', { dir: x.dir, on: true })
                            await load()
                          }}
                        />
                      </span>
                    ) : null}
                  </li>
                ))}
              </ul>
            </Card>
          </InlineFold>
        ) : null}
      </div>
    </>
  )
}

function StackFold({ s, running, onDone }: { s: Stack; running: boolean; onDone: () => Promise<void> }) {
  const { act } = useAdmin()
  const level = s.total === 0 ? 'off' : s.running === s.total ? 'ok' : s.running === 0 ? 'off' : 'warn'
  const op = async (o: string, confirm?: Parameters<typeof act>[3]) => {
    await act(`stack.${o} ${s.name}`, `api/v1/stacks/${s.name}/${o}`, null, confirm)
    await onDone()
  }
  return (
    <Fold
      level={level}
      title={s.name}
      mono
      sub={
        <span className="truncate font-mono text-xs text-muted-foreground">
          {s.extra ? 'folder sendiri · ' : ''}
          {s.dir}
        </span>
      }
      aside={<Badge variant={s.running ? 'secondary' : 'outline'}>{s.total ? `${s.running}/${s.total} jalan` : 'belum dijalankan'}</Badge>}
    >
      <FoldBody>
        {running ? (
          <Note>Menunggu pekerjaan stack yang sedang berjalan.</Note>
        ) : (
          <BtnRow>
            <ActBtn root variant="default" label="Jalankan" k={`stack.up ${s.name}`} onClick={() => op('up')} />
            <ActBtn root label="Perbarui image" k={`stack.pull ${s.name}`} onClick={() => op('pull')} />
            {s.total ? <ActBtn root label="Restart" k={`stack.restart ${s.name}`} onClick={() => op('restart')} /> : null}
            {s.total ? (
              <ActBtn
                root
                label="Hentikan"
                k={`stack.down ${s.name}`}
                onClick={() =>
                  op('down', { title: `Hentikan ${s.name}?`, text: 'Container dihentikan dan dilepas. Volume dan berkas tetap ada; Jalankan untuk menyalakan lagi.', okLabel: 'Hentikan' })
                }
              />
            ) : null}
            {s.extra ? (
              <ActBtn
                root
                label="Lepas dari issboard"
                k={`stack.adopt ${s.dir}`}
                onClick={async () => {
                  await act(`stack.adopt ${s.dir}`, 'api/v1/stacks/adopt', { dir: s.dir, on: false }, {
                    title: `Lepas ${s.name}?`,
                    text: 'Hanya berhenti dikelola dari sini. Container tetap jalan; folder dan berkasnya tidak disentuh.',
                    okLabel: 'Lepas',
                  })
                  await onDone()
                }}
              />
            ) : (
              <ActBtn
                root
                danger
                label="Hapus stack"
                k={`stack.remove ${s.name}`}
                onClick={() =>
                  op('remove', {
                    title: `Hapus stack ${s.name}?`,
                    text: `Container dihentikan dan stack hilang dari daftar. Folder ${s.dir}, volume, dan dataset-nya TIDAK dihapus — berkas compose diganti nama, bisa dikembalikan.`,
                    typeName: s.name,
                    okLabel: 'Hapus stack',
                    danger: true,
                  })
                }
              />
            )}
          </BtnRow>
        )}
        <InlineFold label="Sunting compose.yaml & .env">
          <StackEditor s={s} onDone={onDone} />
        </InlineFold>
        <InlineFold label="Log">
          <StackLogs name={s.name} />
        </InlineFold>
      </FoldBody>
    </Fold>
  )
}

function StackEditor({ s, onDone }: { s: Stack; onDone: () => Promise<void> }) {
  const { act, guard } = useAdmin()
  const [compose, setCompose] = useState<string | null>(null)
  const [hasEnv, setHasEnv] = useState(false)
  const [env, setEnv] = useState<string | null>(null)
  const [err, setErr] = useState('')
  // Dimuat sekali per stack (isi <details> ikut dirender walau terlipat);
  // tidak dipoll — suntingan yang sedang diketik tidak boleh tertimpa.
  useEffect(() => {
    getJSON<{ compose: string; has_env: boolean }>(`api/v1/stacks/${s.name}`)
      .then((r) => {
        setCompose(r.compose)
        setHasEnv(r.has_env)
      })
      .catch((e) => setErr((e as Error).message))
  }, [s.name])
  const showEnv = () => act(`stack.env ${s.name}`, `api/v1/stacks/${s.name}/env`, null, undefined, (out) => setEnv(out))
  const save = async (e: React.FormEvent) => {
    e.preventDefault()
    const k = `stack.save ${s.name}`
    if (!guard(k, true) || compose === null) return
    const ok = await act(k, 'api/v1/stacks', { name: s.name, compose, env: env ?? '', keep_env: env === null })
    if (ok) await onDone()
  }
  if (err) return <p className="text-sm text-warn">{err}</p>
  if (compose === null) return <Note>Memuat…</Note>
  return (
    <form className="grid gap-4" onSubmit={save}>
      <Field label={s.file} htmlFor={`compose-${s.name}`}>
        <Textarea id={`compose-${s.name}`} rows={14} spellCheck={false} value={compose} onChange={(e) => setCompose(e.target.value)} />
      </Field>
      {env === null ? (
        <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
          {hasEnv ? '.env ada (biasanya memuat kata sandi) dan tetap dipakai saat disimpan.' : 'Belum ada .env.'}
          <Button type="button" size="sm" variant="outline" onClick={hasEnv ? showEnv : () => setEnv('')}>
            {hasEnv ? 'Tampilkan & sunting .env' : 'Buat .env'}
          </Button>
        </div>
      ) : (
        <Field label=".env" htmlFor={`env-${s.name}`} help="Dikosongkan = .env dihapus.">
          <Textarea id={`env-${s.name}`} rows={6} spellCheck={false} autoComplete="off" value={env} onChange={(e) => setEnv(e.target.value)} />
        </Field>
      )}
      <SubmitBtn label="Simpan" k={`stack.save ${s.name}`} />
      <Note>Disimpan setelah lolos docker compose config; yang lama dicadangkan sebagai {s.file}.issboard-bak. Klik Jalankan untuk menerapkan.</Note>
    </form>
  )
}

function StackLogs({ name }: { name: string }) {
  const [log, setLog] = useState<string | null>(null)
  const [err, setErr] = useState('')
  const [loading, setLoading] = useState(false)
  const load = async () => {
    setLoading(true)
    try {
      setLog((await getJSON<{ log: string }>(`api/v1/stacks/${name}/logs?tail=200`)).log)
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    } finally {
      setLoading(false)
    }
  }
  return (
    <div className="grid gap-2">
      <div>
        <Button size="sm" variant="outline" onClick={load} aria-busy={loading || undefined}>
          {log === null ? 'Muat 200 baris terakhir' : 'Muat ulang'}
        </Button>
      </div>
      {err ? <p className="text-sm text-warn">{err}</p> : null}
      {log !== null ? (
        <pre className="max-h-96 overflow-auto rounded-md border bg-muted/60 px-3 py-2.5 font-mono text-xs leading-relaxed">{log || '(kosong)'}</pre>
      ) : null}
    </div>
  )
}

function NewStack({ pools, taken, onDone }: { pools: string[]; taken: string[]; onDone: () => Promise<void> }) {
  const { act, guard } = useAdmin()
  const [name, setName] = useState('')
  const [pool, setPool] = useState(pools[0] || '')
  const [compose, setCompose] = useState(TEMPLATE)
  const [env, setEnv] = useState('')
  const [miss, setMiss] = useState('')
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const k = 'stack.save baru'
    if (!guard(k, true)) return
    if (!/^[a-z0-9][a-z0-9_-]{0,47}$/.test(name) || name === 'stacks') return setMiss('Huruf kecil, angka, - _ saja; diawali huruf atau angka.')
    if (taken.includes(name)) return setMiss('Sudah ada stack dengan nama itu.')
    const ok = await act(k, 'api/v1/stacks', { name, pool, compose, env })
    if (ok) {
      setName('')
      setCompose(TEMPLATE)
      setEnv('')
      await onDone()
    }
  }
  return (
    <Fold title="Stack baru" open={!taken.length}>
      <FoldBody>
        <form className="grid max-w-3xl gap-4" onSubmit={submit} noValidate>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Nama" htmlFor="stack-name" help="Juga nama proyek compose dan folder.">
              <Input
                id="stack-name"
                autoCapitalize="off"
                autoComplete="off"
                spellCheck={false}
                value={name}
                aria-invalid={!!miss || undefined}
                onChange={(e) => {
                  setName(e.target.value.toLowerCase())
                  setMiss('')
                }}
              />
            </Field>
            <Field label="Tempat" htmlFor="stack-pool" help={pool ? 'Dataset sendiri: bisa di-snapshot per app.' : 'Folder biasa di disk sistem.'}>
              <Select id="stack-pool" value={pool} onChange={(e) => setPool(e.target.value)}>
                {pools.map((p) => (
                  <option key={p} value={p}>
                    {p}/stacks/{name || '<nama>'}
                  </option>
                ))}
                <option value="">/srv/stacks/{name || '<nama>'}</option>
              </Select>
            </Field>
          </div>
          {miss ? <p className="text-sm text-crit">{miss}</p> : null}
          <Field label="compose.yaml" htmlFor="stack-compose">
            <Textarea id="stack-compose" rows={12} spellCheck={false} value={compose} onChange={(e) => setCompose(e.target.value)} />
          </Field>
          <Field label=".env (opsional)" htmlFor="stack-env" help="Kata sandi dan pengaturan; disimpan 0600, tidak ditampilkan lagi tanpa kata sandi.">
            <Textarea id="stack-env" rows={4} spellCheck={false} autoComplete="off" value={env} onChange={(e) => setEnv(e.target.value)} />
          </Field>
          <SubmitBtn label="Buat stack" k="stack.save baru" />
        </form>
      </FoldBody>
    </Fold>
  )
}
