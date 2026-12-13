import { Loader2 } from 'lucide-react'
import { useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Check as CheckBox, Field, Input } from '@/components/ui/form'
import { getJSON, usePoll } from '@/lib/api'
import { bytes, cn } from '@/lib/format'
import { useAdmin } from './ctx'
import { JobLog, StepCard, useJob } from './steps'
import { ActBtn, InlineFold, KV, Note, SectionHead, SubmitBtn } from './ui'
import { tr } from '@/lib/i18n'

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
  secure_boot?: 'on' | 'off'
  signed_zfs?: boolean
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
  { id: 'mirror', label: 'Mirror', min: 2, lose: (n: number) => n - 1, cap: (_n: number, s: number) => s, hint: tr('isi sama di tiap disk', 'same data on every disk') },
  { id: 'raidz1', label: 'RAIDZ1', min: 3, lose: (_n: number) => 1, cap: (n: number, s: number) => s * (n - 1), hint: tr('seperti RAID5', 'like RAID5') },
  { id: 'raidz2', label: 'RAIDZ2', min: 4, lose: (_n: number) => 2, cap: (n: number, s: number) => s * (n - 2), hint: tr('seperti RAID6', 'like RAID6') },
  { id: 'stripe', label: 'Stripe', min: 1, lose: (_n: number) => 0, cap: (n: number, s: number) => s * n, hint: tr('tanpa cadangan', 'no redundancy') },
] as const
type LayoutId = (typeof LAYOUTS)[number]['id']

function suggest(n: number): LayoutId {
  if (n <= 1) return 'stripe'
  if (n === 2) return 'mirror'
  return n >= 6 ? 'raidz2' : 'raidz1'
}

/* Empat istilah yang sering tertukar — satu baris masing-masing. */
export function ZfsTerms() {
  return (
    <InlineFold label={tr('ZFS, pool, dataset, zvol — bedanya?', "ZFS, pool, dataset, zvol — what's the difference?")}>
      <Card className="p-4">
        <KV
          rows={[
            ['ZFS', tr('Sistem berkas sekaligus pengelola disk. Menjaga data dengan checksum, snapshot, dan salinan di disk lain.', 'A filesystem and disk manager in one. Protects data with checksums, snapshots and copies on other disks.')],
            ['Pool', tr('Beberapa disk yang digabung jadi satu wadah. Bentuknya (mirror, raidz) menentukan berapa disk boleh mati.', 'Several disks combined into one container. Its layout (mirror, raidz) decides how many disks may fail.')],
            ['Dataset', tr('Folder di dalam pool dengan aturannya sendiri: snapshot, kuota, kompresi. Tempat berkas app dan database.', 'A folder inside a pool with its own rules: snapshots, quota, compression. Where app files and databases live.')],
            ['Zvol', tr('Disk virtual di dalam pool (/dev/zvol/…). Untuk disk VM atau sistem berkas lain, bukan untuk berkas biasa.', 'A virtual disk inside a pool (/dev/zvol/…). For VM disks or other filesystems, not for plain files.')],
          ]}
        />
      </Card>
    </InlineFold>
  )
}

function DiskRow({ d, onWipe }: { d: Disk; onWipe: () => void }) {
  const kern = d.pool_name ? KERNEL_NAME.test(d.pool_name) : false
  const state = d.pool ? (
    <Badge variant={kern ? 'warn' : 'outline'} title={tr(`di zpool status: ${d.pool_name}`, `in zpool status: ${d.pool_name}`)}>
      pool {d.pool}
      {kern ? tr(' · nama sdX', ' · sdX name') : ''}
    </Badge>
  ) : d.in_use ? (
    <Badge variant="secondary" title={d.in_use}>
      {tr('dipakai sistem', 'used by the system')}
    </Badge>
  ) : d.parts ? (
    <Badge variant="warn">{tr(`ada ${d.parts} partisi`, `${d.parts} partitions`)}</Badge>
  ) : (
    <Badge variant="outline">{tr('kosong', 'empty')}</Badge>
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
      <code className="break-all font-mono text-xs text-muted-foreground">{d.ids[0] ? d.ids[0] : tr('tanpa nomor seri (disk virtual) — tidak bisa dipakai untuk pool', 'no serial number (virtual disk) — cannot be used for a pool')}</code>
      {d.in_use && !d.pool ? <p className="text-xs text-muted-foreground">{d.in_use}</p> : null}
      {!d.pool && !d.in_use && d.parts ? (
        <div>
          <ActBtn root danger label={tr('Kosongkan disk', 'Wipe disk')} k={`disk.wipe ${d.name}`} onClick={onWipe} />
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

  const sbBlock = d?.secure_boot === 'on' && !d.signed_zfs
  const install = async () => {
    await act('zfs.install', 'api/v1/zfs/install', null, {
      title: tr('Pasang ZFS?', 'Install ZFS?'),
      text:
        tr('Paket ZFS dipasang dari repositori distro (Debian: komponen contrib diaktifkan, modul dibangun ±5–15 menit). Server tidak di-reboot.', 'ZFS packages are installed from the distro repositories (Debian: the contrib component is enabled, the module builds in ±5–15 minutes). The server is not rebooted.') +
        (sbBlock ? tr(' Secure Boot menyala: modulnya belum bisa dimuat sampai kuncinya didaftarkan lewat layar fisik.', ' Secure Boot is on: the module cannot load until its key is enrolled at the physical console.') : ''),
      okLabel: tr('Pasang', 'Install'),
      danger: sbBlock,
    })
    await reloadJob()
  }
  const wipe = async (x: Disk) => {
    await act(`disk.wipe ${x.name}`, 'api/v1/disks/wipe', { device: x.name }, {
      title: tr(`Kosongkan ${x.name}?`, `Wipe ${x.name}?`),
      text: tr(`Semua partisi dan isi ${x.name} (${bytes(x.size_bytes)}${x.model ? ', ' + x.model : ''}) dihapus permanen. Ketik nomor serinya — tercetak juga di label fisik disk.`, `All partitions and contents of ${x.name} (${bytes(x.size_bytes)}${x.model ? ', ' + x.model : ''}) are permanently erased. Type its serial number — also printed on the disk's physical label.`),
      typeName: serial(x),
      okLabel: tr('Kosongkan', 'Wipe'),
      danger: true,
    })
    await loadDisks()
  }

  return (
    <>
      <SectionHead title={tr('Siapkan ZFS', 'Set up ZFS')}>{tr('Pasang ZFS, gabungkan disk jadi pool, atau pasang lagi pool lama. Semua langkah lewat tombol.', 'Install ZFS, combine disks into a pool, or bring back an old pool. Every step is a button.')}</SectionHead>
      <div className="grid gap-4">
        <ZfsTerms />

        <StepCard n={1} title={tr('Pasang ZFS', 'Install ZFS')} done={zfsOK} hint={zfsOK ? tr('ZFS sudah terpasang di host ini.', 'ZFS is installed on this host.') : tr('Sekali saja. Paket diambil dari repositori distro.', 'Once only. Packages come from the distro repositories.')}>
          {!zfsOK || (job && job.state !== 'none') ? (
            <>
              {!zfsOK && sbBlock ? (
                <Alert tone="warn" className="grid gap-1.5">
                  <p>
                    {tr(
                      <>
                        <b>Secure Boot menyala.</b> Di Debian modul ZFS dibangun sendiri dan belum ditandatangani, jadi kernel menolaknya sampai kuncinya didaftarkan.
                      </>,
                      <>
                        <b>Secure Boot is on.</b> On Debian the ZFS module is built locally and unsigned, so the kernel refuses it until its key is enrolled.
                      </>,
                    )}
                  </p>
                  <p>
                    {tr('Paling mudah: matikan Secure Boot di BIOS. Atau setelah dipasang jalankan', 'Easiest: turn Secure Boot off in the BIOS. Or after installing run')}{' '}
                    <code className="font-mono">sudo mokutil --import /var/lib/dkms/mok.pub</code>, reboot, {tr('lalu pilih', 'then choose')}
                    <i> Enroll MOK</i> {tr('di layar fisik.', 'at the physical console.')}
                  </p>
                </Alert>
              ) : null}
              {!zfsOK && job?.state !== 'running' ? (
                <div>
                  <ActBtn root variant="default" label={tr('Pasang ZFS', 'Install ZFS')} k="zfs.install" onClick={install} />
                </div>
              ) : null}
              {job && job.state !== 'none' ? <JobLog job={job} title={tr('Pemasangan', 'Installation')} /> : null}
              {!zfsOK && !sbBlock && d?.secure_boot !== 'off' ? (
                <InlineFold label={tr('Secure Boot menyala?', 'Secure Boot on?')}>
                  <Note>
                    {tr('Di Debian, modul ZFS harus didaftarkan dulu:', 'On Debian the ZFS module must be enrolled first:')}{' '}
                    <code className="font-mono">sudo mokutil --import /var/lib/dkms/mok.pub</code>, reboot, {tr('lalu pilih', 'then choose')}{' '}
                    <i>Enroll MOK</i> {tr('di layar fisik. Tanpa layar fisik, matikan Secure Boot dulu.', 'at the physical console. Without a physical console, turn Secure Boot off first.')}
                  </Note>
                </InlineFold>
              ) : null}
            </>
          ) : null}
        </StepCard>

        <StepCard
          n={2}
          title={tr('Periksa disk', 'Check disks')}
          done={usable.length > 0 || pools.length > 0}
          hint={tr('Disk dikenali dari nomor serinya, jadi urutan sda/sdb yang berubah setelah reboot tidak masalah. Disk bekas berpartisi harus dikosongkan dulu.', 'Disks are identified by serial number, so sda/sdb order changing after a reboot does not matter. Used disks with partitions must be wiped first.')}
        >
          {kernPools.map((f) => (
            <Alert key={f.key} tone="warn" className="grid gap-2">
              <p>
                Pool <b className="font-mono">{f.subject}</b>{' '}
                {tr('masih memakai nama sdX. Pindahkan ke nomor seri supaya disk yang rusak tidak tertukar.', 'still uses sdX names. Switch to serial numbers so a failed disk is never mixed up.')}
              </p>
              <div>
                <ActBtn
                  root
                  label={tr('Pindah ke nomor seri', 'Switch to serial numbers')}
                  k={`pool.byid ${f.subject}`}
                  onClick={() =>
                    act(`pool.byid ${f.subject}`, `api/v1/pools/${encodeURIComponent(f.subject || '')}/byid`, null, {
                      title: tr(`Pindahkan ${f.subject} ke nomor seri?`, `Switch ${f.subject} to serial numbers?`),
                      text: tr('Pool dilepas lalu dipasang lagi — beberapa detik tidak bisa dipakai. Hentikan dulu container yang menulis ke pool ini.', 'The pool is exported and imported again — unusable for a few seconds. Stop containers that write to this pool first.'),
                      okLabel: tr('Pindahkan', 'Switch'),
                    })
                  }
                />
              </div>
            </Alert>
          ))}
          {err ? <p className="text-sm text-warn">{tr('Daftar disk gagal dimuat', 'Failed to load disks')}: {err}</p> : !d ? <Note>{tr('Memuat…', 'Loading…')}</Note> : null}
          {disks.length ? (
            <div className="grid gap-2 lg:grid-cols-2">
              {disks.map((x) => (
                <DiskRow key={x.name} d={x} onWipe={() => wipe(x)} />
              ))}
            </div>
          ) : d ? (
            <Note>{tr('Tidak ada disk terbaca dari /sys/block.', 'No disks found in /sys/block.')}</Note>
          ) : null}
        </StepCard>

        <StepCard
          n={3}
          title={tr('Buat pool', 'Create pool')}
          done={pools.length > 0}
          hint={pools.length ? tr(`Pool di host ini: ${pools.map((p) => p.name).join(', ')}. Buat lagi bila ada disk kosong.`, `Pools on this host: ${pools.map((p) => p.name).join(', ')}. Create another when there are empty disks.`) : tr('Pilih disk kosong dan bentuknya. Pengaturan yang dianjurkan dipasang otomatis.', 'Pick empty disks and a layout. Recommended settings are applied automatically.')}
        >
          {zfsOK ? (
            <PoolForm usable={usable} taken={pools.map((p) => p.name)} onDone={loadDisks} />
          ) : (
            <Note>{tr('Pasang ZFS dulu (langkah 1).', 'Install ZFS first (step 1).')}</Note>
          )}
        </StepCard>

        <StepCard n={4} title={tr('Pasang lagi pool lama', 'Bring back an old pool')} hint={tr('Disk dari server lain atau setelah instal ulang: datanya masih ada, tinggal diimpor.', 'Disks from another server or after a reinstall: the data is still there, just import it.')}>
          {zfsOK ? <ImportList onDone={loadDisks} /> : <Note>{tr('Pasang ZFS dulu (langkah 1).', 'Install ZFS first (step 1).')}</Note>}
        </StepCard>

        {pools.length ? (
          <Note>
            {tr('Lanjut: buat folder app di', 'Next: create app folders in')}{' '}
            <a href="#dataset" className="underline">
              Dataset & snapshot
            </a>
            , {tr('disk VM di', 'VM disks in')}{' '}
            <a href="#zvol" className="underline">
              Zvol
            </a>
            , {tr('lalu snapshot otomatis di', 'then automatic snapshots in')}{' '}
            <a href="#sanoid" className="underline">
              Sanoid
            </a>
            .
          </Note>
        ) : null}
        {d?.demo ? <Note>{tr('Mode demo: disk di atas palsu dan tombol tidak mengubah apa pun.', 'Demo mode: the disks above are fake and buttons change nothing.')}</Note> : null}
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
    if (!/^[A-Za-z][A-Za-z0-9_.-]{0,62}$/.test(name) || /^c[0-9]/.test(name)) return setMiss(tr('Nama diawali huruf; lalu hanya huruf, angka, - _ .', 'Name starts with a letter; then only letters, digits, - _ .'))
    if (/^(mirror|raidz[123]?|draid|spare|log|cache|special|dedup)$/i.test(name)) return setMiss(tr('Nama itu dipakai ZFS sebagai kata kunci.', 'ZFS uses that name as a keyword.'))
    if (taken.includes(name)) return setMiss(tr('Sudah ada pool dengan nama itu.', 'A pool with that name already exists.'))
    if (n < L.min) return setMiss(tr(`${L.label} butuh minimal ${L.min} disk.`, `${L.label} needs at least ${L.min} disks.`))
    const ok = await act(k, 'api/v1/pools/create', { name, layout, devices: sel }, {
      title: tr(`Buat pool ${name}?`, `Create pool ${name}?`),
      text: tr(`${chosen.map((x) => x.name).join(', ')} dikosongkan dan digabung jadi ${L.label} (±${bytes(L.cap(n, min))}). Isi disk itu hilang permanen.`, `${chosen.map((x) => x.name).join(', ')} are wiped and combined into ${L.label} (±${bytes(L.cap(n, min))}). Their contents are lost for good.`),
      typeName: name,
      okLabel: tr('Buat pool', 'Create pool'),
      danger: true,
    })
    if (ok) {
      setSel([])
      setName('')
      onDone()
    }
  }
  if (!usable.length)
    return <Note>{tr('Tidak ada disk kosong. Disk yang dipakai sistem atau pool lain tidak bisa dipilih; disk berpartisi kosongkan dulu di langkah 2.', 'No empty disks. Disks used by the system or another pool cannot be chosen; wipe partitioned disks first in step 2.')}</Note>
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
        <legend className="mb-1 text-sm font-medium">{tr('Bentuk', 'Layout')}</legend>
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
                    {l.id === 'stripe' && n > 1 ? tr('hanya untuk 1 disk di sini', 'only for 1 disk here') : l.id === 'stripe' ? tr('disk mati = data hilang', 'disk failure = data lost') : `min ${l.min} disk · ${l.id === 'mirror' ? tr('semua kecuali satu', 'all but one') : l.lose(l.min)} ${tr('boleh mati', 'may fail')}`}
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
            {tr('Kapasitas', 'Capacity')} ±<b>{bytes(L.cap(n, min))}</b> · {L.lose(n) ? tr(`${L.lose(n)} disk boleh mati`, `${L.lose(n)} disks may fail`) : <b className="text-crit">{tr('satu disk mati = seluruh pool hilang', 'one disk failure = the whole pool is lost')}</b>}
          </p>
          {max > min * 1.1 ? <p className="text-warn">{tr('Ukuran disk berbeda: tiap disk hanya dipakai', 'Disk sizes differ: each disk only uses')} {bytes(min)}.</p> : null}
          {mixed ? <p className="text-warn">{tr('SSD dicampur HDD: pool berjalan secepat HDD.', 'SSD mixed with HDD: the pool runs at HDD speed.')}</p> : null}
        </div>
      ) : null}
      <Field label={tr('Nama pool', 'Pool name')} htmlFor="pool-name" help={name ? tr(`Terpasang di /${name}.`, `Mounted at /${name}.`) : tr('Contoh: tank, data, arsip.', 'Example: tank, data, archive.')}>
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
      <SubmitBtn label={tr('Buat pool', 'Create pool')} k="pool.create" />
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
          {tr('Cari pool di disk', 'Search disks for pools')}
        </Button>
      </div>
      {list?.error ? <p className="text-sm text-warn">{tr('Pencarian gagal', 'Search failed')}: {list.error}</p> : null}
      {list && !list.error && !list.pools.length ? <Note>{tr('Tidak ada pool yang menunggu diimpor.', 'No pools waiting to be imported.')}</Note> : null}
      {list?.pools.map((p) => (
        <div key={p.id} className="flex flex-wrap items-center gap-2 rounded-md border px-3 py-2.5 text-sm">
          <span className="font-mono font-semibold">{p.name}</span>
          <Badge variant={p.state === 'ONLINE' ? 'outline' : 'warn'}>{p.state}</Badge>
          <span className="ml-auto">
            <ActBtn
              root
              label={tr('Impor', 'Import')}
              k={`pool.import ${p.name}`}
              onClick={async () => {
                const ok = await act(`pool.import ${p.name}`, `api/v1/pools/${encodeURIComponent(p.name)}/import`, null, {
                  title: tr(`Impor ${p.name}?`, `Import ${p.name}?`),
                  text: tr('Pool dipasang di host ini lewat nomor seri disk. Kalau pool masih dipakai server lain, lepaskan dulu di sana.', 'The pool is imported on this host by disk serial numbers. If another server still uses it, export it there first.'),
                  okLabel: tr('Impor', 'Import'),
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
