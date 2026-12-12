import { Check, Loader2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Check as CheckBox, Field, Input } from '@/components/ui/form'
import { getJSON, usePoll } from '@/lib/api'
import { bytes, cn } from '@/lib/format'
import { useAdmin } from './ctx'
import { ActBtn, InlineFold, KV, Note, SectionHead, SubmitBtn } from './ui'

export interface Disk {
  name: string
  size_bytes: number
  rotational: boolean
  removable?: boolean
  model?: string
  ids: string[]
  pool?: string
  pool_name?: string
  in_use?: string
  parts?: number
}
interface Disks {
  disks: Disk[]
  zfs: boolean
  error?: string
  demo?: boolean
}
interface Job {
  state: 'none' | 'running' | 'ok' | 'failed'
  log: string
}
interface Importable {
  name: string
  id: string
  state: string
}

/* Nomor seri dari nama by-id (ata-MODEL_SERIAL → SERIAL): yang tercetak di
   label fisik disk, dan yang diketik untuk mengosongkan — bukan sdX, yang bisa
   menunjuk disk lain setelah reboot. */
const serial = (d: Disk) => {
  const id = d.ids[0] || d.name
  return id.includes('_') ? id.slice(id.lastIndexOf('_') + 1) : id
}

const KERNEL_NAME = /^(\/dev\/)?(sd[a-z]+|vd[a-z]+|hd[a-z]+|xvd[a-z]+|nvme\d+n\d+)(p?\d+)?$/

/* Bentuk pool: minimal disk, berapa yang boleh mati, kapasitas dari n disk
   berukuran (terkecil) s. Sama dengan ops.MinDisks di helper. */
const LAYOUTS = [
  { id: 'mirror', label: 'Mirror', min: 2, lose: (n: number) => n - 1, cap: (_n: number, s: number) => s, hint: 'isi sama di tiap disk' },
  { id: 'raidz1', label: 'RAIDZ1', min: 3, lose: (_n: number) => 1, cap: (n: number, s: number) => s * (n - 1), hint: 'seperti RAID5' },
  { id: 'raidz2', label: 'RAIDZ2', min: 4, lose: (_n: number) => 2, cap: (n: number, s: number) => s * (n - 2), hint: 'seperti RAID6' },
  { id: 'stripe', label: 'Stripe', min: 1, lose: (_n: number) => 0, cap: (n: number, s: number) => s * n, hint: 'tanpa cadangan' },
] as const
type LayoutId = (typeof LAYOUTS)[number]['id']

function suggest(n: number): LayoutId {
  if (n <= 1) return 'stripe'
  if (n === 2) return 'mirror'
  return n >= 6 ? 'raidz2' : 'raidz1'
}

/* Kartu satu langkah: nomor (✓ bila sudah), judul, satu kalimat, lalu isi. */
function StepCard({ n, title, hint, done, children }: { n: number; title: string; hint: React.ReactNode; done?: boolean; children?: React.ReactNode }) {
  return (
    <Card className="grid gap-4 p-4 md:p-5">
      <div className="flex items-start gap-3">
        <span
          className={cn(
            'flex size-7 shrink-0 items-center justify-center rounded-full border text-xs font-semibold tabular-nums',
            done && 'border-transparent bg-primary text-primary-foreground',
          )}
          aria-label={done ? `langkah ${n}, sudah` : `langkah ${n}`}
        >
          {done ? <Check className="size-3.5" aria-hidden /> : n}
        </span>
        <div className="grid min-w-0 gap-0.5">
          <h2 className="text-base font-semibold tracking-tight">{title}</h2>
          <p className="text-sm text-muted-foreground">{hint}</p>
        </div>
      </div>
      {children ? <div className="grid min-w-0 gap-3">{children}</div> : null}
    </Card>
  )
}

/* Empat istilah yang sering tertukar — satu baris masing-masing. */
export function ZfsTerms() {
  return (
    <InlineFold label="ZFS, pool, dataset, zvol — bedanya?">
      <Card className="p-4">
        <KV
          rows={[
            ['ZFS', 'Sistem berkas sekaligus pengelola disk. Menjaga data dengan checksum, snapshot, dan salinan di disk lain.'],
            ['Pool', 'Beberapa disk yang digabung jadi satu wadah. Bentuknya (mirror, raidz) menentukan berapa disk boleh mati.'],
            ['Dataset', 'Folder di dalam pool dengan aturannya sendiri: snapshot, kuota, kompresi. Tempat berkas app dan database.'],
            ['Zvol', 'Disk virtual di dalam pool (/dev/zvol/…). Untuk disk VM atau sistem berkas lain, bukan untuk berkas biasa.'],
          ]}
        />
      </Card>
    </InlineFold>
  )
}

/* Log pemasangan, dibaca dari journal unit job di helper. Polling cepat hanya
   selama job berjalan. */
function useJob(name: string, onDone: () => void) {
  const [job, setJob] = useState<Job | null>(null)
  const prev = useRef<Job['state'] | ''>('')
  const load = async () => {
    try {
      const j = await getJSON<Job>('api/v1/zfs/job?name=' + name)
      if (prev.current === 'running' && j.state !== 'running') onDone()
      prev.current = j.state
      setJob(j)
    } catch {
      /* helper mati: kartu tetap menampilkan tombol; alasannya ada di banner atas */
    }
  }
  usePoll(load, job?.state === 'running' ? 2000 : 30000)
  return { job, reload: load }
}

function JobLog({ job }: { job: Job }) {
  const ref = useRef<HTMLPreElement>(null)
  useEffect(() => {
    const el = ref.current
    if (el) el.scrollTop = el.scrollHeight
  }, [job.log])
  const label = { running: 'sedang berjalan', ok: 'selesai', failed: 'gagal', none: '' }[job.state]
  return (
    <div className="grid gap-2">
      <p className="flex items-center gap-2 text-sm font-medium">
        {job.state === 'running' ? <Loader2 className="size-4 animate-spin" aria-hidden /> : null}
        Pemasangan {label}
        {job.state === 'failed' ? <Badge variant="crit">baca baris terakhir</Badge> : null}
      </p>
      {job.log ? (
        <pre ref={ref} className="max-h-72 overflow-auto rounded-md border bg-muted/60 px-3 py-2.5 font-mono text-xs leading-relaxed text-foreground">
          {job.log}
        </pre>
      ) : null}
    </div>
  )
}

function DiskRow({ d, onWipe }: { d: Disk; onWipe: () => void }) {
  const kern = d.pool_name ? KERNEL_NAME.test(d.pool_name) : false
  const state = d.pool ? (
    <Badge variant={kern ? 'warn' : 'outline'} title={`di zpool status: ${d.pool_name}`}>
      pool {d.pool}
      {kern ? ' · nama sdX' : ''}
    </Badge>
  ) : d.in_use ? (
    <Badge variant="secondary" title={d.in_use}>
      dipakai sistem
    </Badge>
  ) : d.parts ? (
    <Badge variant="warn">ada {d.parts} partisi</Badge>
  ) : (
    <Badge variant="outline">kosong</Badge>
  )
  return (
    <div className="grid gap-1.5 rounded-md border bg-card px-3 py-2.5 text-sm">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className="font-mono font-semibold">{d.name}</span>
        <span className="text-muted-foreground">
          {bytes(d.size_bytes)} · {d.rotational ? 'HDD' : 'SSD'}
          {d.model ? ` · ${d.model}` : ''}
        </span>
        <span className="ml-auto">{state}</span>
      </div>
      <code className="break-all font-mono text-xs text-muted-foreground">{d.ids[0] ? d.ids[0] : 'tanpa nomor seri (disk virtual) — tidak bisa dipakai untuk pool'}</code>
      {d.in_use && !d.pool ? <p className="text-xs text-muted-foreground">{d.in_use}</p> : null}
      {!d.pool && !d.in_use && d.parts ? (
        <div>
          <ActBtn root danger label="Kosongkan disk" k={`disk.wipe ${d.name}`} onClick={onWipe} />
        </div>
      ) : null}
    </div>
  )
}

/* Siapkan ZFS — dari server kosong sampai pool siap dipakai, semuanya lewat
   tombol. Penjelasan cukup satu kalimat per langkah; helper yang menjaga
   pagarnya (disk sistem dan disk pool tidak pernah bisa disentuh). */
export function SecZfsSetup() {
  const { status, act } = useAdmin()
  const [d, setD] = useState<Disks | null>(null)
  const [err, setErr] = useState('')
  const loadDisks = async () => {
    try {
      setD(await getJSON<Disks>('api/v1/disks'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(loadDisks, 60000)
  const { job, reload: reloadJob } = useJob('zfs-install', loadDisks)

  const pools = status?.pools || []
  const zfsOK = !!d?.zfs
  const kernPools = (status?.findings || []).filter((f) => f.key.startsWith('pool.devname.'))
  const disks = d?.disks || []
  const usable = disks.filter((x) => !x.pool && !x.in_use && !x.parts && x.ids.length)

  const install = async () => {
    await act('zfs.install', 'api/v1/zfs/install', null, {
      title: 'Pasang ZFS?',
      text: 'Paket ZFS dipasang dari repositori distro (Debian: komponen contrib diaktifkan, modul dibangun ±5–15 menit). Server tidak di-reboot.',
      okLabel: 'Pasang',
    })
    await reloadJob()
  }
  const wipe = async (x: Disk) => {
    await act(`disk.wipe ${x.name}`, 'api/v1/disks/wipe', { device: x.name }, {
      title: `Kosongkan ${x.name}?`,
      text: `Semua partisi dan isi ${x.name} (${bytes(x.size_bytes)}${x.model ? ', ' + x.model : ''}) dihapus permanen. Ketik nomor serinya — tercetak juga di label fisik disk.`,
      typeName: serial(x),
      okLabel: 'Kosongkan',
      danger: true,
    })
    await loadDisks()
  }

  return (
    <>
      <SectionHead title="Siapkan ZFS">Pasang ZFS, gabungkan disk jadi pool, atau pasang lagi pool lama. Semua langkah lewat tombol.</SectionHead>
      <div className="grid gap-4">
        <ZfsTerms />

        <StepCard n={1} title="Pasang ZFS" done={zfsOK} hint={zfsOK ? 'ZFS sudah terpasang di host ini.' : 'Sekali saja. Paket diambil dari repositori distro.'}>
          {!zfsOK || (job && job.state !== 'none') ? (
            <>
              {!zfsOK && job?.state !== 'running' ? (
                <div>
                  <ActBtn root variant="default" label="Pasang ZFS" k="zfs.install" onClick={install} />
                </div>
              ) : null}
              {job && job.state !== 'none' ? <JobLog job={job} /> : null}
              {!zfsOK ? (
                <InlineFold label="Secure Boot menyala?">
                  <Note>
                    Modul harus ditandatangani: saat dipasang muncul permintaan kata sandi MOK, lalu setelah reboot pilih <i>Enroll MOK</i> di layar fisik.
                    Tanpa layar fisik, matikan Secure Boot dulu.
                  </Note>
                </InlineFold>
              ) : null}
            </>
          ) : null}
        </StepCard>

        <StepCard
          n={2}
          title="Periksa disk"
          done={usable.length > 0 || pools.length > 0}
          hint="Disk dikenali dari nomor serinya, jadi urutan sda/sdb yang berubah setelah reboot tidak masalah. Disk bekas berpartisi harus dikosongkan dulu."
        >
          {kernPools.map((f) => (
            <Alert key={f.key} tone="warn" className="grid gap-2">
              <p>
                Pool <b className="font-mono">{f.subject}</b> masih memakai nama sdX. Pindahkan ke nomor seri supaya disk yang rusak tidak tertukar.
              </p>
              <div>
                <ActBtn
                  root
                  label="Pindah ke nomor seri"
                  k={`pool.byid ${f.subject}`}
                  onClick={() =>
                    act(`pool.byid ${f.subject}`, `api/v1/pools/${encodeURIComponent(f.subject || '')}/byid`, null, {
                      title: `Pindahkan ${f.subject} ke nomor seri?`,
                      text: 'Pool dilepas lalu dipasang lagi — beberapa detik tidak bisa dipakai. Hentikan dulu container yang menulis ke pool ini.',
                      okLabel: 'Pindahkan',
                    })
                  }
                />
              </div>
            </Alert>
          ))}
          {err ? <p className="text-sm text-warn">Daftar disk gagal dimuat: {err}</p> : !d ? <Note>Memuat…</Note> : null}
          {disks.length ? (
            <div className="grid gap-2 lg:grid-cols-2">
              {disks.map((x) => (
                <DiskRow key={x.name} d={x} onWipe={() => wipe(x)} />
              ))}
            </div>
          ) : d ? (
            <Note>Tidak ada disk terbaca dari /sys/block.</Note>
          ) : null}
        </StepCard>

        <StepCard
          n={3}
          title="Buat pool"
          done={pools.length > 0}
          hint={pools.length ? `Pool di host ini: ${pools.map((p) => p.name).join(', ')}. Buat lagi bila ada disk kosong.` : 'Pilih disk kosong dan bentuknya. Pengaturan yang dianjurkan dipasang otomatis.'}
        >
          {zfsOK ? (
            <PoolForm usable={usable} taken={pools.map((p) => p.name)} onDone={loadDisks} />
          ) : (
            <Note>Pasang ZFS dulu (langkah 1).</Note>
          )}
        </StepCard>

        <StepCard n={4} title="Pasang lagi pool lama" hint="Disk dari server lain atau setelah instal ulang: datanya masih ada, tinggal diimpor.">
          {zfsOK ? <ImportList onDone={loadDisks} /> : <Note>Pasang ZFS dulu (langkah 1).</Note>}
        </StepCard>

        {pools.length ? (
          <Note>
            Lanjut: buat folder app di{' '}
            <a href="#dataset" className="underline">
              Dataset & snapshot
            </a>
            , disk VM di{' '}
            <a href="#zvol" className="underline">
              Zvol
            </a>
            , lalu snapshot otomatis di{' '}
            <a href="#sanoid" className="underline">
              Sanoid
            </a>
            .
          </Note>
        ) : null}
        {d?.demo ? <Note>Mode demo: disk di atas palsu dan tombol tidak mengubah apa pun.</Note> : null}
      </div>
    </>
  )
}

function PoolForm({ usable, taken, onDone }: { usable: Disk[]; taken: string[]; onDone: () => void }) {
  const { act, guard } = useAdmin()
  const [name, setName] = useState('')
  const [sel, setSel] = useState<string[]>([])
  const [layout, setLayout] = useState<LayoutId>('mirror')
  const [miss, setMiss] = useState('')
  const chosen = usable.filter((x) => sel.includes(x.name))
  const n = chosen.length
  const L = LAYOUTS.find((x) => x.id === layout)!
  const min = n ? Math.min(...chosen.map((x) => x.size_bytes)) : 0
  const max = n ? Math.max(...chosen.map((x) => x.size_bytes)) : 0
  const mixed = n > 1 && new Set(chosen.map((x) => x.rotational)).size > 1
  const toggle = (x: string) => {
    const next = sel.includes(x) ? sel.filter((y) => y !== x) : [...sel, x]
    setSel(next)
    const cur = LAYOUTS.find((l) => l.id === layout)!
    if (next.length < cur.min || (layout === 'stripe' && next.length > 1)) setLayout(suggest(next.length))
    setMiss('')
  }
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const k = 'pool.create'
    if (!guard(k, true)) return
    if (!/^[A-Za-z][A-Za-z0-9_.-]{0,62}$/.test(name) || /^c[0-9]/.test(name)) return setMiss('Nama diawali huruf; lalu hanya huruf, angka, - _ .')
    if (/^(mirror|raidz[123]?|draid|spare|log|cache|special|dedup)$/i.test(name)) return setMiss('Nama itu dipakai ZFS sebagai kata kunci.')
    if (taken.includes(name)) return setMiss('Sudah ada pool dengan nama itu.')
    if (n < L.min) return setMiss(`${L.label} butuh minimal ${L.min} disk.`)
    const ok = await act(k, 'api/v1/pools/create', { name, layout, devices: sel }, {
      title: `Buat pool ${name}?`,
      text: `${chosen.map((x) => x.name).join(', ')} dikosongkan dan digabung jadi ${L.label} (±${bytes(L.cap(n, min))}). Isi disk itu hilang permanen.`,
      typeName: name,
      okLabel: 'Buat pool',
      danger: true,
    })
    if (ok) {
      setSel([])
      setName('')
      onDone()
    }
  }
  if (!usable.length)
    return <Note>Tidak ada disk kosong. Disk yang dipakai sistem atau pool lain tidak bisa dipilih; disk berpartisi kosongkan dulu di langkah 2.</Note>
  return (
    <form className="grid max-w-2xl gap-4" onSubmit={submit} noValidate>
      <fieldset className="grid gap-1">
        <legend className="mb-1 text-sm font-medium">Disk</legend>
        {usable.map((x) => (
          <CheckBox
            key={x.name}
            checked={sel.includes(x.name)}
            onChange={() => toggle(x.name)}
            label={
              <>
                <span className="font-mono">{x.name}</span>{' '}
                <span className="text-muted-foreground">
                  {bytes(x.size_bytes)} {x.rotational ? 'HDD' : 'SSD'}
                  {x.model ? ` · ${x.model}` : ''}
                </span>
              </>
            }
          />
        ))}
      </fieldset>
      <fieldset className="grid gap-2">
        <legend className="mb-1 text-sm font-medium">Bentuk</legend>
        <div className="grid gap-2 sm:grid-cols-2">
          {LAYOUTS.map((l) => {
            const off = n < l.min || (l.id === 'stripe' && n > 1)
            return (
              <label
                key={l.id}
                className={cn(
                  'flex cursor-pointer items-start gap-3 rounded-md border px-3 py-2.5 text-sm',
                  layout === l.id && !off && 'border-primary ring-1 ring-primary',
                  off && 'cursor-not-allowed opacity-50',
                )}
              >
                <input type="radio" name="layout" className="mt-0.5 accent-[var(--primary)]" disabled={off} checked={layout === l.id} onChange={() => setLayout(l.id)} />
                <span className="grid gap-0.5">
                  <span className="font-medium">
                    {l.label} <span className="font-normal text-muted-foreground">· {l.hint}</span>
                  </span>
                  <span className="text-muted-foreground">
                    {l.id === 'stripe' && n > 1 ? 'hanya untuk 1 disk di sini' : l.id === 'stripe' ? 'disk mati = data hilang' : `min ${l.min} disk · ${l.id === 'mirror' ? 'semua kecuali satu' : l.lose(l.min)} boleh mati`}
                  </span>
                </span>
              </label>
            )
          })}
        </div>
      </fieldset>
      {n ? (
        <div className="grid gap-1 rounded-md bg-muted/50 px-3 py-2.5 text-sm">
          <p>
            Kapasitas ±<b>{bytes(L.cap(n, min))}</b> · {L.lose(n) ? `${L.lose(n)} disk boleh mati` : <b className="text-crit">satu disk mati = seluruh pool hilang</b>}
          </p>
          {max > min * 1.1 ? <p className="text-warn">Ukuran disk berbeda: tiap disk hanya dipakai {bytes(min)}.</p> : null}
          {mixed ? <p className="text-warn">SSD dicampur HDD: pool berjalan secepat HDD.</p> : null}
        </div>
      ) : null}
      <Field label="Nama pool" htmlFor="pool-name" help={name ? `Terpasang di /${name}.` : 'Contoh: tank, data, arsip.'}>
        <Input
          id="pool-name"
          value={name}
          autoComplete="off"
          autoCapitalize="off"
          spellCheck={false}
          aria-invalid={!!miss || undefined}
          onChange={(e) => {
            setName(e.target.value.trim())
            setMiss('')
          }}
        />
      </Field>
      {miss ? <p className="text-sm text-crit">{miss}</p> : null}
      <SubmitBtn label="Buat pool" k="pool.create" />
    </form>
  )
}

function ImportList({ onDone }: { onDone: () => void }) {
  const { act } = useAdmin()
  const [list, setList] = useState<{ pools: Importable[]; error?: string } | null>(null)
  const [loading, setLoading] = useState(false)
  const scan = async () => {
    setLoading(true)
    try {
      setList(await getJSON('api/v1/pools/importable'))
    } catch (e) {
      setList({ pools: [], error: (e as Error).message })
    } finally {
      setLoading(false)
    }
  }
  return (
    <div className="grid gap-3">
      <div>
        <Button size="sm" variant="outline" onClick={scan} aria-busy={loading || undefined}>
          {loading ? <Loader2 className="animate-spin" aria-hidden /> : null}
          Cari pool di disk
        </Button>
      </div>
      {list?.error ? <p className="text-sm text-warn">Pencarian gagal: {list.error}</p> : null}
      {list && !list.error && !list.pools.length ? <Note>Tidak ada pool yang menunggu diimpor.</Note> : null}
      {list?.pools.map((p) => (
        <div key={p.id} className="flex flex-wrap items-center gap-2 rounded-md border px-3 py-2.5 text-sm">
          <span className="font-mono font-semibold">{p.name}</span>
          <Badge variant={p.state === 'ONLINE' ? 'outline' : 'warn'}>{p.state}</Badge>
          <span className="ml-auto">
            <ActBtn
              root
              label="Impor"
              k={`pool.import ${p.name}`}
              onClick={async () => {
                const ok = await act(`pool.import ${p.name}`, `api/v1/pools/${encodeURIComponent(p.name)}/import`, null, {
                  title: `Impor ${p.name}?`,
                  text: 'Pool dipasang di host ini lewat nomor seri disk. Kalau pool masih dipakai server lain, lepaskan dulu di sana.',
                  okLabel: 'Impor',
                })
                if (ok) {
                  await scan()
                  onDone()
                }
              }}
            />
          </span>
        </div>
      ))}
    </div>
  )
}
