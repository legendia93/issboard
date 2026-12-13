import { useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { Check as CheckBox, Field, Input, Select } from '@/components/ui/form'
import { getJSON, usePoll } from '@/lib/api'
import { bytes } from '@/lib/format'
import { useAdmin } from './ctx'
import { Code } from './guide'
import { ActBtn, BtnRow, Fold, FoldBody, KV, Note, SectionHead, SubmitBtn } from './ui'
import { ZfsTerms } from './sec-zfs'
import { tr } from '@/lib/i18n'

interface Zvol {
  name: string
  size_bytes: number
  used_bytes: number
  block_size: number
  sparse: boolean
  device: string
}
interface Zvols {
  zvols: Zvol[]
  block_sizes: string[]
  error?: string
}

const GiB = 1 << 30

/* Zvol — disk virtual di atas pool. Volblocksize dan "sparse" ditentukan
   saat dibuat; ukuran hanya bisa naik (mengecilkan memotong isi). */
export function SecZvols() {
  const { status } = useAdmin()
  const [z, setZ] = useState<Zvols | null>(null)
  const [err, setErr] = useState('')
  const load = async () => {
    try {
      setZ(await getJSON<Zvols>('api/v1/zvols'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(load, 30000)
  // Induk zvol: dataset (bukan zvol — mountpoint "-").
  const parents = (status?.datasets || []).filter((d) => d.mountpoint !== '-').map((d) => d.name)
  const list = z?.zvols || []

  return (
    <>
      <SectionHead title="Zvol">{tr('Disk virtual di dalam pool, untuk VM atau sistem berkas lain. Berkas biasa lebih cocok di dataset.', 'Virtual disks inside a pool, for VMs or other filesystems. Plain files belong in a dataset.')}</SectionHead>
      <div className="grid gap-4">
        <ZfsTerms />
        <Card className="grid gap-4 p-4 md:p-5">
          <h2 className="text-base font-semibold tracking-tight">{tr('Buat zvol', 'Create zvol')}</h2>
          {parents.length ? (
            <CreateForm parents={parents} sizes={z?.block_sizes || ['16K']} taken={list.map((x) => x.name)} onDone={load} />
          ) : (
            <Note>
              {tr('Belum ada pool. Buat dulu di', 'No pools yet. Create one first in')}{' '}
              <a href="#zfs" className="underline">
                {tr('Siapkan ZFS', 'Set up ZFS')}
              </a>
              .
            </Note>
          )}
        </Card>
        {err ? <p className="text-sm text-warn">{tr('Daftar zvol gagal dimuat', 'Failed to load zvols')}: {err}</p> : null}
        {z?.error ? <p className="text-sm text-warn">{z.error}</p> : null}
        {z && !list.length ? <Note>{tr('Belum ada zvol.', 'No zvols yet.')}</Note> : null}
        <div className="grid items-start gap-2 lg:grid-cols-2 lg:gap-4">
          {list.map((v) => (
            <ZvolCard key={v.name} v={v} onDone={load} />
          ))}
        </div>
      </div>
    </>
  )
}

function CreateForm({ parents, sizes, taken, onDone }: { parents: string[]; sizes: string[]; taken: string[]; onDone: () => void }) {
  const { act, guard } = useAdmin()
  const [parent, setParent] = useState(parents[0])
  const [name, setName] = useState('')
  const [gib, setGib] = useState('50')
  const [bs, setBs] = useState('16K')
  const [sparse, setSparse] = useState(false)
  const [miss, setMiss] = useState('')
  const full = `${parent}/${name}`
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const k = 'zvol.create'
    if (!guard(k, true)) return
    const g = Number(gib)
    if (!/^[A-Za-z0-9][A-Za-z0-9_.:-]*$/.test(name)) return setMiss(tr('Nama: huruf/angka, lalu - _ . : (tanpa garis miring).', 'Name: letter/digit, then - _ . : (no slashes).'))
    if (taken.includes(full)) return setMiss(tr('Zvol dengan nama itu sudah ada.', 'A zvol with that name already exists.'))
    if (!(g >= 1)) return setMiss(tr('Ukuran minimal 1 GiB.', 'Size must be at least 1 GiB.'))
    const ok = await act(k, 'api/v1/zvols/create', { parent, name, size: Math.round(g * GiB), sparse, block_size: bs })
    if (ok) {
      setName('')
      onDone()
    }
  }
  return (
    <form className="grid max-w-2xl gap-4" onSubmit={submit} noValidate>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label={tr('Di dalam', 'Inside')} htmlFor="zv-parent">
          <Select id="zv-parent" value={parent} onChange={(e) => setParent(e.target.value)}>
            {parents.map((p) => (
              <option key={p}>{p}</option>
            ))}
          </Select>
        </Field>
        <Field label={tr('Nama', 'Name')} htmlFor="zv-name" help={name ? <span className="break-all font-mono">/dev/zvol/{full}</span> : tr('Contoh: vm-win11', 'Example: vm-win11')}>
          <Input
            id="zv-name"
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
        <Field label={tr('Ukuran (GiB)', 'Size (GiB)')} htmlFor="zv-size">
          <Input id="zv-size" inputMode="decimal" value={gib} onChange={(e) => setGib(e.target.value)} />
        </Field>
        <Field label={tr('Ukuran blok', 'Block size')} htmlFor="zv-bs" help={tr('Tidak bisa diubah nanti. 16K cocok untuk VM.', 'Cannot be changed later. 16K suits VMs.')}>
          <Select id="zv-bs" value={bs} onChange={(e) => setBs(e.target.value)}>
            {sizes.map((s) => (
              <option key={s}>{s}</option>
            ))}
          </Select>
        </Field>
      </div>
      <div className="grid gap-1">
        <CheckBox checked={sparse} onChange={(e) => setSparse(e.target.checked)} label={tr('Tipis (sparse): ruang diambil saat ditulis', 'Thin (sparse): space is taken as it is written')} />
        <p className="text-sm text-muted-foreground">
          {sparse ? tr('Hemat ruang, tapi pool bisa penuh diam-diam bila total zvol melebihi isinya.', 'Saves space, but the pool can silently fill up if total zvols exceed its capacity.') : tr('Seluruh ukuran langsung dipesan dari pool — aman dari pool penuh.', 'The full size is reserved from the pool up front — safe from a full pool.')}
        </p>
      </div>
      {miss ? <p className="text-sm text-crit">{miss}</p> : null}
      <SubmitBtn label={tr('Buat zvol', 'Create zvol')} k="zvol.create" />
    </form>
  )
}

function ZvolCard({ v, onDone }: { v: Zvol; onDone: () => void }) {
  const { act, guard } = useAdmin()
  const cur = v.size_bytes / GiB
  const [gib, setGib] = useState(String(Math.ceil(cur * 1.5)))
  const [miss, setMiss] = useState('')
  const k = (op: string) => `zvol.${op} ${v.name}`
  const grow = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!guard(k('resize'), true)) return
    const g = Number(gib)
    if (!(g * GiB > v.size_bytes)) return setMiss(tr(`Harus lebih besar dari ${bytes(v.size_bytes)} — zvol tidak bisa dikecilkan.`, `Must be larger than ${bytes(v.size_bytes)} — zvols cannot shrink.`))
    const ok = await act(k('resize'), 'api/v1/zvols/resize', { zvol: v.name, size: Math.round(g * GiB) }, {
      title: tr(`Perbesar ${v.name} ke ${g} GiB?`, `Grow ${v.name} to ${g} GiB?`),
      text: tr('Tidak bisa dikecilkan lagi. Setelah ini, perbesar juga partisi/sistem berkas di dalamnya (dari dalam VM atau dengan resize2fs).', 'It cannot shrink again. Afterwards, also grow the partition/filesystem inside it (from inside the VM or with resize2fs).'),
      okLabel: tr('Perbesar', 'Grow'),
    })
    if (ok) onDone()
  }
  return (
    <Fold
      title={v.name}
      mono
      aside={
        <>
          <span className="text-sm tabular-nums text-muted-foreground">{bytes(v.size_bytes)}</span>
          <Badge variant="outline">{v.sparse ? 'tipis' : 'dipesan'}</Badge>
        </>
      }
    >
      <FoldBody>
        <KV
          rows={[
            [tr('Ukuran', 'Size'), bytes(v.size_bytes)],
            [tr('Terpakai', 'Used'), bytes(v.used_bytes)],
            [tr('Blok', 'Block'), bytes(v.block_size)],
          ]}
        />
        <Code label={tr('Perangkat', 'Device')}>{v.device}</Code>
        <form className="grid gap-2" onSubmit={grow} noValidate>
          <div className="flex flex-wrap items-end gap-2">
            <Field label={tr('Ukuran baru (GiB)', 'New size (GiB)')} htmlFor={`zv-g-${v.name}`} className="w-40">
              <Input
                id={`zv-g-${v.name}`}
                inputMode="decimal"
                value={gib}
                aria-invalid={!!miss || undefined}
                onChange={(e) => {
                  setGib(e.target.value)
                  setMiss('')
                }}
              />
            </Field>
            <SubmitBtn label={tr('Perbesar', 'Grow')} k={k('resize')} />
          </div>
          {miss ? <p className="text-sm text-crit">{miss}</p> : null}
        </form>
        <BtnRow>
          <ActBtn
            root
            danger
            label={tr('Hapus zvol', 'Delete zvol')}
            k={k('destroy')}
            onClick={async () => {
              const ok = await act(k('destroy'), 'api/v1/zvols/destroy', { zvol: v.name }, {
                title: tr(`Hapus ${v.name}?`, `Delete ${v.name}?`),
                text: tr(`Disk virtual ${bytes(v.size_bytes)} beserta snapshot-nya dihapus permanen. Matikan dulu VM yang memakainya.`, `The ${bytes(v.size_bytes)} virtual disk and its snapshots are permanently deleted. Shut down any VM using it first.`),
                typeName: v.name,
                okLabel: tr('Hapus', 'Delete'),
                danger: true,
              })
              if (ok) onDone()
            }}
          />
        </BtnRow>
      </FoldBody>
    </Fold>
  )
}
