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
import { tr } from '@/lib/i18n'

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
interface StackRoot {
  pool?: string
  dir: string
  dataset?: string
  custom?: boolean
  db_dir?: string
}
interface StackList {
  stacks: Stack[]
  external: { name: string; dir?: string; running: number; total: number }[]
  roots: StackRoot[]
  pools: string[]
  candidates?: string[]
  docker: boolean
  error?: string
}

const SOURCE_LABEL = { debian: tr('paket distro (docker.io)', 'distro package (docker.io)'), docker: tr('repo resmi Docker (docker-ce)', 'official Docker repo (docker-ce)') }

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
      title: tr('Pasang Docker?', 'Install Docker?'),
      text: tr(`Docker Engine dari ${SOURCE_LABEL[source]}, data di ${pool ? `dataset ${pool}/docker` : '/var/lib/docker'}, log container dibatasi. issboard dinyalakan ulang sesaat di akhir.`, `Docker Engine from ${SOURCE_LABEL[source]}, data in ${pool ? `dataset ${pool}/docker` : '/var/lib/docker'}, container logs capped. issboard restarts briefly at the end.`),
      okLabel: tr('Pasang', 'Install'),
    })
    await reloadJob()
  }

  return (
    <>
      <SectionHead title={tr('Siapkan Docker', 'Set up Docker')}>{tr('Pasang Docker Engine dengan pengaturan yang aman untuk server, lalu buat app di Stack.', 'Install Docker Engine with server-safe settings, then create apps under Stacks.')}</SectionHead>
      <div className="grid gap-4">
        {err ? <Alert tone="warn">{tr('Keadaan Docker gagal dimuat', 'Failed to load Docker state')}: {err}</Alert> : !st ? <Note>{tr('Memuat…', 'Loading…')}</Note> : null}
        {st ? (
          <>
            <StepCard
              n={1}
              title={tr('Pasang Docker', 'Install Docker')}
              done={st.installed}
              hint={st.installed ? tr(`Docker ${st.version || ''} terpasang dari ${st.source ? SOURCE_LABEL[st.source] : 'sumber lain'}.`, `Docker ${st.version || ''} installed from ${st.source ? SOURCE_LABEL[st.source] : 'another source'}.`) : tr('Sekali saja, beberapa menit.', 'Once only, a few minutes.')}
            >
              {!st.installed && !running ? (
                st.supported ? (
                  <form className="grid max-w-xl gap-4" onSubmit={install}>
                    <Field
                      label={tr('Sumber', 'Source')}
                      htmlFor="docker-src"
                      help={source === 'debian' ? tr('Ditandatangani distro, tanpa repo luar.', 'Signed by the distro, no external repo.') : tr('Versi terbaru; kunci repo dicocokkan dengan sidik jari resmi Docker.', "Latest version; the repo key is checked against Docker's official fingerprint.")}
                    >
                      <Select id="docker-src" value={source} onChange={(e) => setSource(e.target.value as 'debian' | 'docker')}>
                        <option value="debian">{tr('Paket distro (bawaan)', 'Distro package (default)')}</option>
                        <option value="docker">{tr('Repo resmi Docker', 'Official Docker repo')}</option>
                      </Select>
                    </Field>
                    {st.compose_note && source === 'debian' ? <Alert tone="warn">{st.compose_note}</Alert> : null}
                    <Field label={tr('Tempat data Docker', 'Docker data location')} htmlFor="docker-root" help={tr('Image dan volume. Hanya bisa dipilih sekarang; memindahkannya nanti merepotkan.', 'Images and volumes. Only chosen now; moving it later is painful.')}>
                      <Select id="docker-root" value={pool} onChange={(e) => setPool(e.target.value)}>
                        <option value="">{tr('/var/lib/docker (disk sistem)', '/var/lib/docker (system disk)')}</option>
                        {st.pools.map((p) => (
                          <option key={p} value={p}>
                            {tr('dataset', 'dataset')} {p}/docker
                          </option>
                        ))}
                      </Select>
                    </Field>
                    {st.busy ? <Note>{st.busy} — {tr('tunggu sampai selesai.', 'wait until it finishes.')}</Note> : null}
                    <SubmitBtn label={tr('Pasang Docker', 'Install Docker')} k="docker.install" />
                  </form>
                ) : (
                  <Note>{tr('Pemasang otomatis hanya untuk Debian dan Ubuntu', 'The automatic installer only supports Debian and Ubuntu')} ({st.distro}).</Note>
                )
              ) : null}
              {job && job.state !== 'none' ? <JobLog job={job} title={tr('Pekerjaan Docker', 'Docker job')} /> : null}
            </StepCard>

            {st.installed ? (
              <StepCard n={2} title={tr('Periksa', 'Check')} done={st.active && !!st.compose && st.log_bounded && st.group} hint={tr('Yang perlu benar sebelum app dijalankan.', 'What must be right before running apps.')}>
                <KV
                  rows={[
                    [tr('Layanan', 'Service'), st.active ? tr('docker.service jalan', 'docker.service running') : <span className="text-crit">{tr('docker.service tidak jalan', 'docker.service not running')}</span>],
                    ['Compose', st.compose ? `${st.compose === 'plugin' ? 'docker compose' : 'docker-compose (v1)'} ${st.compose_version || ''}` : <span className="text-crit">{tr('belum terpasang', 'not installed')}</span>],
                    ['Data', <span className="break-all font-mono text-xs">{st.data_root || '—'}</span>],
                    [
                      tr('Log container', 'Container logs'),
                      st.log_bounded ? (
                        tr(`${st.log_driver}, ukurannya dibatasi`, `${st.log_driver}, size capped`)
                      ) : (
                        <span className="text-warn">{st.log_driver || 'json-file'} {tr('tanpa batas ukuran — bisa memenuhi disk', 'with no size cap — can fill the disk')}</span>
                      ),
                    ],
                    ['issboard', st.group ? tr('anggota grup docker', 'member of the docker group') : <span className="text-crit">{tr('bukan anggota grup docker — container tidak terbaca', 'not in the docker group — containers cannot be read')}</span>],
                  ]}
                />
                {!st.log_bounded && !running ? (
                  <div className="grid gap-1.5">
                    <div>
                      <ActBtn
                        root
                        label={tr('Batasi log', 'Cap logs')}
                        k="docker.logs"
                        onClick={async () => {
                          await act('docker.logs', 'api/v1/docker/logs', null, {
                            title: tr('Batasi log container?', 'Cap container logs?'),
                            text: tr('daemon.json diberi batas 20 MB × 5 per container, lalu Docker di-restart: container berhenti sebentar dan yang tadi jalan dinyalakan lagi. Berlaku untuk container yang dibuat ulang sesudahnya.', 'daemon.json gets a 20 MB × 5 cap per container, then Docker restarts: containers stop briefly and the ones that were running start again. Applies to containers recreated afterwards.'),
                            okLabel: tr('Batasi', 'Cap'),
                          })
                          await reloadJob()
                        }}
                      />
                    </div>
                    <Note>{tr('Container lama memakai batas baru setelah dibuat ulang (Stack → Perbarui image).', 'Existing containers use the new cap after they are recreated (Stacks → Update images).')}</Note>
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
      <SectionHead title="Stack">{tr('Satu app compose per folder: tulis compose.yaml, simpan, lalu jalankan.', 'One compose app per folder: write compose.yaml, save, then run.')}</SectionHead>
      <div className="grid gap-4">
        {job && job.state !== 'none' ? (
          <Card className="p-4 md:p-5">
            <JobLog job={job} title={tr('Pekerjaan stack', 'Stack job')} />
          </Card>
        ) : null}
        {err ? <Alert tone="warn">{tr('Daftar stack gagal dimuat', 'Failed to load stacks')}: {err}</Alert> : !d ? <Note>{tr('Memuat…', 'Loading…')}</Note> : null}
        {d && !d.docker ? (
          <Alert tone="warn">
            {tr('Docker belum terpasang.', 'Docker is not installed.')}{' '}
            <a href="#docker" className="underline">
              {tr('Pasang dulu', 'Install it first')}
            </a>
            .
          </Alert>
        ) : null}
        {d?.error ? <Alert tone="warn">{d.error}</Alert> : null}
        {d?.stacks.map((s) => (
          <StackFold key={s.name} s={s} running={running} onDone={after} />
        ))}
        {d && !d.stacks.length && d.docker ? <Note>{tr('Belum ada stack di', 'No stacks yet in')} {d.roots.map((r) => r.dir).join(tr(' atau ', ' or '))}.</Note> : null}
        {d?.docker ? <NewStack pools={d.pools} roots={d.roots.filter((r) => r.custom)} taken={d.stacks.map((s) => s.name)} onDone={after} /> : null}
        {d?.external.length ? (
          <InlineFold label={tr(`${d.external.length} proyek compose dari folder lain`, `${d.external.length} compose projects from other folders`)}>
            <Card className="p-4">
              <Note>{tr('Dijalankan dari folder lain. Kelola dari sini supaya bisa dijalankan, diperbarui, dan dilihat lognya; folder dan berkasnya tetap di tempatnya.', 'Run from another folder. Manage it here to run, update and view its logs; the folder and files stay where they are.')}</Note>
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
                          label={tr('Kelola dari sini', 'Manage here')}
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
        {d?.docker ? <StackRoots d={d} onDone={load} /> : null}
      </div>
    </>
  )
}

/* Akar stack: tempat issboard mencari dan membuat stack. <pool>/stacks dan
   /srv/stacks selalu; dataset lain (mis. tank/prod) bisa ditambah supaya
   app baru ikut pola host. Anak "db" di akar itu jadi tempat database. */
function StackRoots({ d, onDone }: { d: StackList; onDone: () => Promise<void> }) {
  const { act } = useAdmin()
  const cands = d.candidates ?? []
  const [pick, setPick] = useState('')
  const sel = pick || cands[0] || ''
  const custom = d.roots.filter((r) => r.custom)
  return (
    <InlineFold label={tr(`Akar stack (${d.roots.length})`, `Stack roots (${d.roots.length})`)}>
      <Card className="grid gap-3 p-4">
        <Note>
          {tr(
            'Folder tempat stack dicari dan dibuat. Tambah dataset seperti tank/prod supaya app baru jadi tank/prod/<app>; bila ada tank/prod/db, database app masuk ke tank/prod/db/<app>.',
            'Folders where stacks are found and created. Add a dataset such as tank/prod so new apps become tank/prod/<app>; if tank/prod/db exists, app databases go to tank/prod/db/<app>.',
          )}
        </Note>
        <ul className="divide-y text-sm">
          {d.roots.map((r) => (
            <li key={r.dataset || r.dir} className="flex flex-wrap items-center gap-x-2 gap-y-1 py-2">
              <span className="font-mono font-medium">{r.dataset || r.dir}</span>
              <span className="min-w-0 break-all font-mono text-xs text-muted-foreground">{r.dataset ? r.dir : tr('folder biasa', 'plain folder')}</span>
              {r.db_dir ? <span className="text-xs text-muted-foreground">· DB → {r.dataset}/db/&lt;app&gt;</span> : null}
              {r.custom ? (
                <span className="ml-auto">
                  <ActBtn
                    root
                    variant="outline"
                    label={tr('Lepas', 'Remove')}
                    k={`stack.root ${r.dataset}`}
                    onClick={async () => {
                      await act(`stack.root ${r.dataset}`, 'api/v1/stacks/roots', { dataset: r.dataset, on: false }, {
                        title: tr(`Lepas akar ${r.dataset}?`, `Remove root ${r.dataset}?`),
                        text: tr('Stack di dalamnya tetap jalan dan tidak disentuh, hanya tidak tampil lagi di sini.', 'Stacks inside keep running and are untouched; they just no longer show here.'),
                        okLabel: tr('Lepas', 'Remove'),
                      })
                      await onDone()
                    }}
                  />
                </span>
              ) : null}
            </li>
          ))}
        </ul>
        {cands.length && custom.length < 8 ? (
          <div className="flex flex-wrap items-end gap-2">
            <Field label={tr('Tambah dataset sebagai akar', 'Add a dataset as a root')} htmlFor="stack-root-pick">
              <Select id="stack-root-pick" value={sel} onChange={(e) => setPick(e.target.value)}>
                {cands.map((c) => (
                  <option key={c} value={c}>
                    {c}
                  </option>
                ))}
              </Select>
            </Field>
            <ActBtn
              root
              label={tr('Jadikan akar stack', 'Make it a stack root')}
              k={`stack.root ${sel}`}
              onClick={async () => {
                await act(`stack.root ${sel}`, 'api/v1/stacks/roots', { dataset: sel, on: true })
                setPick('')
                await onDone()
              }}
            />
          </div>
        ) : null}
      </Card>
    </InlineFold>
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
          {s.extra ? tr('folder sendiri · ', 'own folder · ') : ''}
          {s.dir}
        </span>
      }
      aside={<Badge variant={s.running ? 'secondary' : 'outline'}>{s.total ? tr(`${s.running}/${s.total} jalan`, `${s.running}/${s.total} running`) : tr('belum dijalankan', 'not started')}</Badge>}
    >
      <FoldBody>
        {running ? (
          <Note>{tr('Menunggu pekerjaan stack yang sedang berjalan.', 'Waiting for the running stack job.')}</Note>
        ) : (
          <BtnRow>
            <ActBtn root variant="default" label={tr('Jalankan', 'Run')} k={`stack.up ${s.name}`} onClick={() => op('up')} />
            <ActBtn root label={tr('Perbarui image', 'Update images')} k={`stack.pull ${s.name}`} onClick={() => op('pull')} />
            {s.total ? <ActBtn root label="Restart" k={`stack.restart ${s.name}`} onClick={() => op('restart')} /> : null}
            {s.total ? (
              <ActBtn
                root
                label={tr('Hentikan', 'Stop')}
                k={`stack.down ${s.name}`}
                onClick={() =>
                  op('down', { title: tr(`Hentikan ${s.name}?`, `Stop ${s.name}?`), text: tr('Container dihentikan dan dilepas. Volume dan berkas tetap ada; Jalankan untuk menyalakan lagi.', 'Containers are stopped and removed. Volumes and files remain; Run starts them again.'), okLabel: tr('Hentikan', 'Stop') })
                }
              />
            ) : null}
            {s.extra ? (
              <ActBtn
                root
                label={tr('Lepas dari issboard', 'Release from issboard')}
                k={`stack.adopt ${s.dir}`}
                onClick={async () => {
                  await act(`stack.adopt ${s.dir}`, 'api/v1/stacks/adopt', { dir: s.dir, on: false }, {
                    title: tr(`Lepas ${s.name}?`, `Release ${s.name}?`),
                    text: tr('Hanya berhenti dikelola dari sini. Container tetap jalan; folder dan berkasnya tidak disentuh.', 'It just stops being managed here. Containers keep running; the folder and files are untouched.'),
                    okLabel: tr('Lepas', 'Release'),
                  })
                  await onDone()
                }}
              />
            ) : (
              <ActBtn
                root
                danger
                label={tr('Hapus stack', 'Delete stack')}
                k={`stack.remove ${s.name}`}
                onClick={() =>
                  op('remove', {
                    title: tr(`Hapus stack ${s.name}?`, `Delete stack ${s.name}?`),
                    text: tr(`Container dihentikan dan stack hilang dari daftar. Folder ${s.dir}, volume, dan dataset-nya TIDAK dihapus — berkas compose diganti nama, bisa dikembalikan.`, `Containers are stopped and the stack leaves the list. Folder ${s.dir}, its volumes and dataset are NOT deleted — the compose file is renamed and can be restored.`),
                    typeName: s.name,
                    okLabel: tr('Hapus stack', 'Delete stack'),
                    danger: true,
                  })
                }
              />
            )}
          </BtnRow>
        )}
        <InlineFold label={tr('Sunting compose.yaml & .env', 'Edit compose.yaml & .env')}>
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
  if (compose === null) return <Note>{tr('Memuat…', 'Loading…')}</Note>
  return (
    <form className="grid gap-4" onSubmit={save}>
      <Field label={s.file} htmlFor={`compose-${s.name}`}>
        <Textarea id={`compose-${s.name}`} rows={14} spellCheck={false} value={compose} onChange={(e) => setCompose(e.target.value)} />
      </Field>
      {env === null ? (
        <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
          {hasEnv ? tr('.env ada (biasanya memuat kata sandi) dan tetap dipakai saat disimpan.', '.env exists (usually holds passwords) and is kept when saving.') : tr('Belum ada .env.', 'No .env yet.')}
          <Button type="button" size="sm" variant="outline" onClick={hasEnv ? showEnv : () => setEnv('')}>
            {hasEnv ? tr('Tampilkan & sunting .env', 'Show & edit .env') : tr('Buat .env', 'Create .env')}
          </Button>
        </div>
      ) : (
        <Field label=".env" htmlFor={`env-${s.name}`} help={tr('Dikosongkan = .env dihapus.', 'Empty = .env is deleted.')}>
          <Textarea id={`env-${s.name}`} rows={6} spellCheck={false} autoComplete="off" value={env} onChange={(e) => setEnv(e.target.value)} />
        </Field>
      )}
      <SubmitBtn label={tr('Simpan', 'Save')} k={`stack.save ${s.name}`} />
      <Note>{tr('Disimpan setelah lolos docker compose config; yang lama dicadangkan sebagai', 'Saved after passing docker compose config; the old one is kept as')} {s.file}.issboard-bak. {tr('Klik Jalankan untuk menerapkan.', 'Click Run to apply.')}</Note>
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
          {log === null ? tr('Muat 200 baris terakhir', 'Load last 200 lines') : tr('Muat ulang', 'Reload')}
        </Button>
      </div>
      {err ? <p className="text-sm text-warn">{err}</p> : null}
      {log !== null ? (
        <pre className="max-h-96 overflow-auto rounded-md border bg-muted/60 px-3 py-2.5 font-mono text-xs leading-relaxed">{log || '(kosong)'}</pre>
      ) : null}
    </div>
  )
}

function NewStack({ pools, roots, taken, onDone }: { pools: string[]; roots: StackRoot[]; taken: string[]; onDone: () => Promise<void> }) {
  const { act, guard } = useAdmin()
  const [name, setName] = useState('')
  const [pool, setPool] = useState(roots[0]?.dataset || pools[0] || '')
  const [compose, setCompose] = useState(TEMPLATE)
  const [env, setEnv] = useState('')
  const [miss, setMiss] = useState('')
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const k = 'stack.save baru'
    if (!guard(k, true)) return
    if (!/^[a-z0-9][a-z0-9_-]{0,47}$/.test(name) || name === 'stacks') return setMiss(tr('Huruf kecil, angka, - _ saja; diawali huruf atau angka.', 'Lowercase letters, digits, - _ only; must start with a letter or digit.'))
    if (taken.includes(name)) return setMiss(tr('Sudah ada stack dengan nama itu.', 'A stack with that name already exists.'))
    const ok = await act(k, 'api/v1/stacks', { name, pool, compose, env })
    if (ok) {
      setName('')
      setCompose(TEMPLATE)
      setEnv('')
      await onDone()
    }
  }
  return (
    <Fold title={tr('Stack baru', 'New stack')} open={!taken.length}>
      <FoldBody>
        <form className="grid max-w-3xl gap-4" onSubmit={submit} noValidate>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label={tr('Nama', 'Name')} htmlFor="stack-name" help={tr('Juga nama proyek compose dan folder.', 'Also the compose project and folder name.')}>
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
            <Field label={tr('Tempat', 'Location')} htmlFor="stack-pool" help={pool ? tr('Dataset sendiri: bisa di-snapshot per app.', 'Own dataset: can be snapshotted per app.') : tr('Folder biasa di disk sistem.', 'Plain folder on the system disk.')}>
              <Select id="stack-pool" value={pool} onChange={(e) => setPool(e.target.value)}>
                {roots.map((r) => (
                  <option key={r.dataset} value={r.dataset}>
                    {r.dataset}/{name || tr('<nama>', '<name>')}
                  </option>
                ))}
                {pools.map((p) => (
                  <option key={p} value={p}>
                    {p}/stacks/{name || tr('<nama>', '<name>')}
                  </option>
                ))}
                <option value="">/srv/stacks/{name || tr('<nama>', '<name>')}</option>
              </Select>
            </Field>
          </div>
          {miss ? <p className="text-sm text-crit">{miss}</p> : null}
          <Field label="compose.yaml" htmlFor="stack-compose">
            <Textarea id="stack-compose" rows={12} spellCheck={false} value={compose} onChange={(e) => setCompose(e.target.value)} />
          </Field>
          <Field label={tr('.env (opsional)', '.env (optional)')} htmlFor="stack-env" help={tr('Kata sandi dan pengaturan; disimpan 0600, tidak ditampilkan lagi tanpa kata sandi.', 'Passwords and settings; stored 0600, not shown again without your password.')}>
            <Textarea id="stack-env" rows={4} spellCheck={false} autoComplete="off" value={env} onChange={(e) => setEnv(e.target.value)} />
          </Field>
          <SubmitBtn label={tr('Buat stack', 'Create stack')} k="stack.save baru" />
        </form>
      </FoldBody>
    </Fold>
  )
}
