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
      <SectionHead title="Zvol">Disk virtual di dalam pool, untuk VM atau sistem berkas lain. Berkas biasa lebih cocok di dataset.</SectionHead>
      <div className="grid gap-4">
        <ZfsTerms />
        <Card className="grid gap-4 p-4 md:p-5">
          <h2 className="text-base font-semibold tracking-tight">Buat zvol</h2>
          {parents.length ? (
            <CreateForm parents={parents} sizes={z?.block_sizes || ['16K']} taken={list.map((x) => x.name)} onDone={load} />
          ) : (
            <Note>
              Belum ada pool. Buat dulu di{' '}
              <a href="#zfs" className="underline">
                Siapkan ZFS
              </a>
              .
            </Note>
          )}
        </Card>
        {err ? <p className="text-sm text-warn">Daftar zvol gagal dimuat: {err}</p> : null}
        {z?.error ? <p className="text-sm text-warn">{z.error}</p> : null}
        {z && !list.length ? <Note>Belum ada zvol.</Note> : null}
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
    if (!/^[A-Za-z0-9][A-Za-z0-9_.:-]*$/.test(name)) return setMiss('Nama: huruf/angka, lalu - _ . : (tanpa garis miring).')
    if (taken.includes(full)) return setMiss('Zvol dengan nama itu sudah ada.')
    if (!(g >= 1)) return setMiss('Ukuran minimal 1 GiB.')
    const ok = await act(k, 'api/v1/zvols/create', { parent, name, size: Math.round(g * GiB), sparse, block_size: bs })
    if (ok) {
      setName('')
      onDone()
    }
  }
  return (
    <form className="grid max-w-2xl gap-4" onSubmit={submit} noValidate>
      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Di dalam" htmlFor="zv-parent">
          <Select id="zv-parent" value={parent} onChange={(e) => setParent(e.target.value)}>
            {parents.map((p) => (
              <option key={p}>{p}</option>
            ))}
          </Select>
        </Field>
        <Field label="Nama" htmlFor="zv-name" help={name ? <span className="break-all font-mono">/dev/zvol/{full}</span> : 'Contoh: vm-win11'}>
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
        <Field label="Ukuran (GiB)" htmlFor="zv-size">
          <Input id="zv-size" inputMode="decimal" value={gib} onChange={(e) => setGib(e.target.value)} />
        </Field>
        <Field label="Ukuran blok" htmlFor="zv-bs" help="Tidak bisa diubah nanti. 16K cocok untuk VM.">
          <Select id="zv-bs" value={bs} onChange={(e) => setBs(e.target.value)}>
            {sizes.map((s) => (
              <option key={s}>{s}</option>
            ))}
          </Select>
        </Field>
      </div>
      <div className="grid gap-1">
        <CheckBox checked={sparse} onChange={(e) => setSparse(e.target.checked)} label="Tipis (sparse): ruang diambil saat ditulis" />
        <p className="text-sm text-muted-foreground">
          {sparse ? 'Hemat ruang, tapi pool bisa penuh diam-diam bila total zvol melebihi isinya.' : 'Seluruh ukuran langsung dipesan dari pool — aman dari pool penuh.'}
        </p>
      </div>
      {miss ? <p className="text-sm text-crit">{miss}</p> : null}
      <SubmitBtn label="Buat zvol" k="zvol.create" />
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
    if (!(g * GiB > v.size_bytes)) return setMiss(`Harus lebih besar dari ${bytes(v.size_bytes)} — zvol tidak bisa dikecilkan.`)
    const ok = await act(k('resize'), 'api/v1/zvols/resize', { zvol: v.name, size: Math.round(g * GiB) }, {
      title: `Perbesar ${v.name} ke ${g} GiB?`,
      text: 'Tidak bisa dikecilkan lagi. Setelah ini, perbesar juga partisi/sistem berkas di dalamnya (dari dalam VM atau dengan resize2fs).',
      okLabel: 'Perbesar',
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
            ['Ukuran', bytes(v.size_bytes)],
            ['Terpakai', bytes(v.used_bytes)],
            ['Blok', bytes(v.block_size)],
          ]}
        />
        <Code label="Perangkat">{v.device}</Code>
        <form className="grid gap-2" onSubmit={grow} noValidate>
          <div className="flex flex-wrap items-end gap-2">
            <Field label="Ukuran baru (GiB)" htmlFor={`zv-g-${v.name}`} className="w-40">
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
            <SubmitBtn label="Perbesar" k={k('resize')} />
          </div>
          {miss ? <p className="text-sm text-crit">{miss}</p> : null}
        </form>
        <BtnRow>
          <ActBtn
            root
            danger
            label="Hapus zvol"
            k={k('destroy')}
            onClick={async () => {
              const ok = await act(k('destroy'), 'api/v1/zvols/destroy', { zvol: v.name }, {
                title: `Hapus ${v.name}?`,
                text: `Disk virtual ${bytes(v.size_bytes)} beserta snapshot-nya dihapus permanen. Matikan dulu VM yang memakainya.`,
                typeName: v.name,
                okLabel: 'Hapus',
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
