import { ArrowLeft, ChevronRight } from 'lucide-react'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { StatusDot } from '@/components/StatusDot'
import { Check, Field, Input, Select } from '@/components/ui/form'
import { getJSON } from '@/lib/api'
import { bytes, cn, relTime } from '@/lib/format'
import { findingsFor, worstLevel } from '@/lib/findings'
import { RANK } from '@/lib/sections'
import type { Dataset, DatasetDetail, Finding, Level } from '@/lib/types'
import { useAdmin } from './ctx'
import { ActBtn, BtnRow, Fold, InlineFold, Note, SectionHead, SubmitBtn } from './ui'

const SNAP_MAX = 50

/* Dataset sebagai pohon (seperti TrueNAS): pilih pool, buka-tutup cabang,
   ketuk nama untuk rincian. Pilihan disimpan di hash (#dataset/<nama>) supaya
   tombol Kembali di HP membawa ke pohon lagi.

   Rincian diambil saat dataset dipilih dan sesudah aksi, BUKAN tiap 15 detik:
   dataset dengan ribuan snapshot membuat daftar itu mahal. */

const readSel = () => {
  const [sec, ...rest] = decodeURIComponent(location.hash.slice(1)).split('/')
  return sec === 'dataset' ? rest.join('/') : ''
}
const go = (name: string) => {
  location.hash = name ? 'dataset/' + name : 'dataset'
}

interface Node {
  d: Dataset & { virtual?: boolean }
  depth: number
  kids: Node[]
  level?: Level // temuan terburuk di dataset ini
  sub?: Level // temuan terburuk di dataset ini ATAU turunannya
}

function buildTree(ds: Dataset[], fs: Finding[]): Node[] {
  const by = new Map<string, Node>()
  const add = (d: Dataset & { virtual?: boolean }) =>
    by.set(d.name, { d, depth: d.name.split('/').length - 1, kids: [], level: worstLevel(findingsFor(fs, 'snap.', d.name)) })
  for (const d of ds) add(d)
  // Induk yang tidak ada di daftar (mis. akar pool yang disaring) dibuat sebagai
  // simpul pengisi supaya anaknya tetap di tempat yang benar di pohon.
  for (const d of ds) {
    const parts = d.name.split('/')
    for (let i = 1; i < parts.length; i++) {
      const name = parts.slice(0, i).join('/')
      if (!by.has(name)) add({ name, mountpoint: '', used_bytes: 0, snapshot_count: 0, virtual: true })
    }
  }
  // Abjad, supaya urutan anak tetap walau daftar dari zfs berganti urutan.
  const sorted = [...by.values()].sort((a, b) => a.d.name.localeCompare(b.d.name))
  by.clear()
  for (const n of sorted) by.set(n.d.name, n)
  const roots: Node[] = []
  for (const n of by.values()) {
    const parent = n.d.name.includes('/') ? by.get(n.d.name.slice(0, n.d.name.lastIndexOf('/'))) : undefined
    if (parent) parent.kids.push(n)
    else roots.push(n)
  }
  const mark = (n: Node): Level | undefined => {
    let w = n.level
    for (const k of n.kids) {
      const l = mark(k)
      if (l && (!w || RANK[l] > RANK[w])) w = l
    }
    n.sub = w
    return w
  }
  roots.forEach(mark)
  return roots
}

/* Satu kata untuk kolom kebijakan; titiknya membawa arti yang sama. */
function policyOf(n: Node, fs: Finding[]): { dot: Level | 'off'; text: string } {
  const f = findingsFor(fs, 'snap.', n.d.name)[0]
  if (f) return { dot: f.level, text: f.title }
  if (n.d.virtual) return { dot: 'off', text: 'tidak ditampilkan' }
  if (n.d.snap_exempt) return { dot: 'off', text: 'dikecualikan' }
  if (n.d.snap_policy) return { dot: 'ok', text: n.d.snap_policy.template || n.d.snap_policy.section }
  return { dot: 'off', text: 'tidak dijadwalkan' }
}

export function SecDatasets() {
  const { status, act, guard } = useAdmin()
  const ds = status?.datasets || []
  const fs = status?.findings || []
  const [sel, setSel] = useState(readSel)
  const [det, setDet] = useState<DatasetDetail | null>(null)
  // null = belum disentuh: tingkat pertama terbuka, cabang bermasalah juga.
  const [opened, setOpened] = useState<Set<string> | null>(null)
  const [pool, setPool] = useState('')

  useEffect(() => {
    const on = () => setSel(readSel())
    window.addEventListener('hashchange', on)
    return () => window.removeEventListener('hashchange', on)
  }, [])

  const roots = useMemo(() => buildTree(ds, fs), [ds, fs])
  const selValid = sel && ds.some((d) => d.name === sel) ? sel : ''
  // Pool tanpa dataset akarnya sendiri (simpul pengisi) tidak punya rincian.
  const curPool = (selValid ? selValid.split('/')[0] : pool) || (roots.find((r) => !r.d.virtual) || roots[0])?.d.name || ''
  const root = roots.find((r) => r.d.name === curPool) || roots[0]
  // Desktop selalu menampilkan rincian: yang dipilih, atau pool-nya sendiri.
  const cur = selValid || (root && !root.d.virtual ? root.d.name : '')

  const isOpen = (n: Node) =>
    opened ? opened.has(n.d.name) : n.depth === 0 || (!!n.sub && n.kids.some((k) => k.sub)) || cur.startsWith(n.d.name + '/')
  const toggle = (n: Node) => {
    const base = new Set<string>()
    if (!opened) {
      const walk = (x: Node) => {
        if (isOpen(x)) base.add(x.d.name)
        x.kids.forEach(walk)
      }
      roots.forEach(walk)
    }
    const next = new Set(opened || base)
    if (next.has(n.d.name)) next.delete(n.d.name)
    else next.add(n.d.name)
    setOpened(next)
  }

  const load = useCallback(async (name: string) => {
    if (!name) return setDet(null)
    try {
      setDet(await getJSON<DatasetDetail>('api/v1/dataset?name=' + encodeURIComponent(name)))
    } catch (e) {
      setDet({ name, error: (e as Error).message })
    }
  }, [])

  useEffect(() => {
    setDet(null)
    void load(cur)
  }, [cur, load])

  // Aksi lewat sini menyegarkan rincian juga.
  // Tombol hapus snapshot sudah dimatikan lewat ActBtn; form menahan di sini.
  const run: typeof act = async (...a) => {
    if (!guard(a[0], true)) return false
    const ok = await act(...a)
    await load(cur)
    return ok
  }

  if (!ds.length)
    return (
      <>
        <SectionHead title="Dataset & snapshot" />
        <Card className="p-4 md:p-5">
          <Note>Tidak ada dataset.</Note>
        </Card>
      </>
    )

  const curDs = ds.find((d) => d.name === cur)
  const kids = ds.filter((d) => d.name.startsWith(cur + '/') && !d.name.slice(cur.length + 1).includes('/'))

  return (
    <>
      <SectionHead title="Dataset & snapshot">Ketuk ▸ untuk membuka cabang, ketuk nama untuk rincian, snapshot, dan aksi.</SectionHead>
      <div className="grid gap-4 lg:grid-cols-[minmax(0,1.25fr)_minmax(0,1fr)] lg:items-start">
        {/* ---------- pohon (HP: disembunyikan saat rincian dibuka) ---------- */}
        <div className={cn('grid gap-3', selValid && 'hidden lg:grid')}>
          {roots.length > 1 ? (
            <div className="flex gap-2 overflow-x-auto pb-1" role="group" aria-label="Pool">
              {roots.map((r) => {
                const on = r.d.name === curPool
                return (
                  <Button
                    key={r.d.name}
                    size="sm"
                    variant={on ? 'default' : 'outline'}
                    aria-pressed={on}
                    className="shrink-0 font-mono"
                    onClick={() => {
                      setPool(r.d.name)
                      if (selValid) go('')
                    }}
                  >
                    {r.d.name}
                    <span className={cn('font-sans tabular-nums', on ? 'opacity-80' : 'text-muted-foreground')}>
                      {r.d.virtual ? '' : bytes(r.d.used_bytes)}
                    </span>
                    {r.sub ? <StatusDot level={r.sub} /> : null}
                  </Button>
                )
              })}
            </div>
          ) : null}
          {root ? (
            <Card className="overflow-hidden">
              <div className="hidden grid-cols-[minmax(0,1fr)_4.5rem_4.5rem_8.5rem] gap-2 border-b px-3 py-2 text-xs font-medium text-muted-foreground lg:grid">
                <span>Nama</span>
                <span className="text-right">Terpakai</span>
                <span className="text-right">Snapshot</span>
                <span>Kebijakan</span>
              </div>
              <ul role="tree" aria-label={`Dataset di ${root.d.name}`} className="py-1">
                <TreeRow n={root} fs={fs} cur={cur} isOpen={isOpen} toggle={toggle} />
              </ul>
            </Card>
          ) : null}
          <p className="flex flex-wrap gap-x-3 gap-y-1 px-1 text-xs text-muted-foreground">
            <span className="inline-flex items-center gap-1.5">
              <StatusDot level="ok" /> tercakup sanoid
            </span>
            <span className="inline-flex items-center gap-1.5">
              <StatusDot level="off" /> tidak dijadwalkan / dikecualikan
            </span>
            <span className="inline-flex items-center gap-1.5">
              <StatusDot level="warn" /> bermasalah
            </span>
          </p>
        </div>

        {/* ---------- rincian (HP: hanya saat dataset dipilih) ---------- */}
        <div className={cn('grid min-w-0 gap-2', !selValid && 'hidden lg:grid')}>
          <nav aria-label="Jejak dataset" className="flex min-w-0 flex-wrap items-center gap-1 text-sm">
            <a href="#dataset" className="inline-flex items-center gap-1 rounded-md py-1 pr-1 text-muted-foreground hover:text-foreground lg:hidden">
              <ArrowLeft className="size-4" aria-hidden />
              <span className="sr-only">Kembali ke pohon</span>
            </a>
            {cur
              .split('/')
              .slice(0, -1)
              .map((seg, i, arr) => {
                const path = cur
                  .split('/')
                  .slice(0, i + 1)
                  .join('/')
                return (
                  <span key={path} className="inline-flex min-w-0 items-center gap-1">
                    <a href={'#dataset/' + path} className="truncate font-mono text-muted-foreground hover:text-foreground hover:underline">
                      {seg}
                    </a>
                    {i < arr.length ? <span className="text-muted-foreground">/</span> : null}
                  </span>
                )
              })}
          </nav>
          {!cur ? (
            <Card className="p-4 md:p-5">
              <Note>Pilih dataset di pohon untuk melihat rincian dan snapshot-nya.</Note>
            </Card>
          ) : (
            <>
              <Card className="p-4 md:p-5">
                <h2 className="break-all font-mono text-lg font-semibold">{cur.split('/').pop()}</h2>
                {curDs ? (
                  <p className="mt-0.5 text-sm text-muted-foreground">
                    {bytes(curDs.used_bytes)} · {curDs.snapshot_count} snapshot
                    {curDs.last_snapshot ? ` · terakhir ${relTime(curDs.last_snapshot)}` : ''}
                  </p>
                ) : null}
                {kids.length ? (
                  <div className="mt-3 flex flex-wrap gap-1.5">
                    <span className="mr-1 text-sm text-muted-foreground">Anak ({kids.length}):</span>
                    {kids.map((k) => (
                      <a key={k.name} href={'#dataset/' + k.name} className="rounded-md border px-2 py-0.5 font-mono text-xs hover:bg-accent">
                        {k.name.slice(cur.length + 1)}
                      </a>
                    ))}
                  </div>
                ) : null}
                <Detail det={det} cur={cur} run={run} />
              </Card>
              <div className="grid items-start gap-2">
                <SnapForm key={'s' + cur} ds={cur} run={run} />
                <PropForm key={'p' + cur} ds={cur} det={det} run={run} />
                <ChildForm key={'c' + cur} ds={cur} det={det} run={run} />
                <DestroyForm key={'d' + cur} d={curDs} kids={kids.length} run={run} />
              </div>
            </>
          )}
        </div>
      </div>
    </>
  )
}

function TreeRow({ n, fs, cur, isOpen, toggle }: { n: Node; fs: Finding[]; cur: string; isOpen: (n: Node) => boolean; toggle: (n: Node) => void }) {
  const open = isOpen(n)
  const p = policyOf(n, fs)
  const active = n.d.name === cur
  const label = n.depth === 0 ? n.d.name : n.d.name.split('/').pop()
  return (
    <li role="treeitem" aria-expanded={n.kids.length ? open : undefined} aria-selected={active}>
      <div
        className={cn(
          'grid grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-2 pr-3 lg:grid-cols-[minmax(0,1fr)_4.5rem_4.5rem_8.5rem]',
          active ? 'bg-accent' : 'hover:bg-accent/50',
        )}
      >
        <span className="flex min-w-0 items-center" style={{ paddingLeft: `${0.25 + n.depth * 1.125}rem` }}>
          {n.kids.length ? (
            <button
              type="button"
              onClick={() => toggle(n)}
              aria-label={(open ? 'Tutup ' : 'Buka ') + n.d.name}
              className="flex size-8 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:text-foreground"
            >
              <ChevronRight className={cn('size-4 transition-transform', open && 'rotate-90')} aria-hidden />
            </button>
          ) : (
            <span className="size-8 shrink-0" aria-hidden />
          )}
          <a
            href={n.d.virtual ? undefined : '#dataset/' + n.d.name}
            onClick={n.d.virtual ? () => toggle(n) : undefined}
            aria-current={active ? 'true' : undefined}
            className={cn('min-w-0 flex-1 truncate py-2 font-mono text-sm', n.depth === 0 ? 'font-semibold' : 'font-medium')}
            title={n.d.name}
          >
            {label}
            {!open && n.kids.length ? <span className="ml-1.5 font-sans text-xs font-normal text-muted-foreground">({n.kids.length})</span> : null}
          </a>
        </span>
        <span className="text-right text-sm tabular-nums text-muted-foreground">{n.d.virtual ? '' : bytes(n.d.used_bytes)}</span>
        <span className="hidden text-right text-sm tabular-nums text-muted-foreground lg:block">{n.d.virtual ? '' : n.d.snapshot_count}</span>
        <span className="flex min-w-0 items-center gap-1.5">
          <StatusDot level={!open && n.sub && n.sub !== n.level ? n.sub : p.dot} />
          <span
            className={cn(
              'hidden truncate text-xs lg:block',
              p.dot === 'crit' ? 'text-crit' : p.dot === 'warn' ? 'text-warn' : 'text-muted-foreground',
            )}
          >
            {p.text}
          </span>
        </span>
      </div>
      {n.kids.length && open ? (
        <ul role="group">
          {n.kids.map((k) => (
            <TreeRow key={k.d.name} n={k} fs={fs} cur={cur} isOpen={isOpen} toggle={toggle} />
          ))}
        </ul>
      ) : null}
    </li>
  )
}

type Run = ReturnType<typeof useAdmin>['act']

function Detail({ det, cur, run }: { det: DatasetDetail | null; cur: string; run: Run }) {
  if (!det || det.name !== cur) return <p className="mt-3 text-sm text-muted-foreground">Memuat…</p>
  if (det.error) return <p className="mt-3 text-sm text-crit">Gagal memuat: {det.error}</p>
  const snaps = det.snapshots || []
  return (
    <div className="mt-4 grid gap-5">
      {(det.errors || []).map((e) => (
        <Note key={e}>{e}</Note>
      ))}
      <InlineFold label={`Properti (${(det.props || []).length})`}>
        <dl className="grid grid-cols-[minmax(0,7rem)_1fr] gap-x-3 gap-y-1.5 text-sm sm:grid-cols-[minmax(0,9rem)_1fr] sm:gap-x-4">
          {(det.props || []).map((p) => (
            <div key={p.name} className="contents">
              <dt className="font-mono text-sm text-muted-foreground">{p.name}</dt>
              <dd className="min-w-0 break-words">
                {p.value}
                {p.source && p.source !== 'local' ? (
                  <span className="text-muted-foreground"> · {p.source.replace('inherited from', 'warisan')}</span>
                ) : null}
              </dd>
            </div>
          ))}
        </dl>
      </InlineFold>

      <div>
        <h3 className="mb-2 text-sm font-semibold">Snapshot ({snaps.length})</h3>
        {!snaps.length ? (
          <Note>Belum ada snapshot.</Note>
        ) : (
          <ul className="divide-y rounded-lg border">
            {snaps.slice(0, SNAP_MAX).map((sn) => {
              const label = sn.name.slice(sn.name.indexOf('@') + 1)
              const sanoid = label.startsWith('autosnap_')
              const manual = label.startsWith('issboard_')
              const k = 'snapshot.destroy ' + sn.name
              return (
                <li key={sn.name} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 px-3 py-2.5 sm:px-4">
                  <div className="min-w-0">
                    <p className="flex flex-wrap items-center gap-x-2 gap-y-1" title={label}>
                      <span className="text-sm font-medium tabular-nums">{snapLabel(label)}</span>
                      <Badge>{sanoid ? 'sanoid' : manual ? 'manual' : 'lain'}</Badge>
                    </p>
                    <p className="text-xs text-muted-foreground">
                      {relTime(sn.created)} · unik {bytes(sn.used_bytes)} · merujuk {bytes(sn.referenced_bytes)}
                    </p>
                  </div>
                  <div>
                    <ActBtn
                      root
                      danger
                      label="Hapus"
                      k={k}
                      onClick={() =>
                        run(
                          k,
                          'api/v1/snapshots/destroy',
                          { snapshot: sn.name },
                          {
                            title: 'Hapus snapshot?',
                            text:
                              `${sn.name} dihapus, membebaskan sekitar ${bytes(sn.used_bytes)}. Titik pulih ini hilang dan tidak ada undo. ` +
                              (sanoid
                                ? 'Ini buatan sanoid — sanoid membuat yang baru sesuai jadwal, tapi yang ini tidak kembali.'
                                : 'Snapshot yang bukan buatan sanoid TIDAK dipangkas otomatis; menghapusnya memang harus manual.'),
                            typeName: label,
                            okLabel: 'Hapus snapshot',
                            danger: true,
                          },
                        )
                      }
                    />
                  </div>
                </li>
              )
            })}
          </ul>
        )}
        {snaps.length > SNAP_MAX ? (
          <p className="mt-2 text-sm text-muted-foreground">+ {snaps.length - SNAP_MAX} snapshot lebih lama tidak ditampilkan.</p>
        ) : null}
      </div>
    </div>
  )
}

interface FormProps {
  ds: string
  run: Run
}

function FormCard({ title, onSubmit, children }: { title: string; onSubmit: () => void; children: React.ReactNode }) {
  // Dilipat: dipakai sesekali, dan tiga form terbuka membuat halaman ini
  // tiga layar panjangnya di HP.
  return (
    <Fold title={title}>
      <form
        noValidate
        className="grid gap-4 p-4 md:p-5"
        onSubmit={(e) => {
          e.preventDefault()
          onSubmit()
        }}
      >
        {children}
      </form>
    </Fold>
  )
}

function SnapForm({ ds, run }: FormProps) {
  const [tag, setTag] = useState('')
  const [rec, setRec] = useState(false)
  return (
    <FormCard
      title="Buat snapshot"
      onSubmit={async () => {
        const ok = await run(
          'snap-form',
          'api/v1/snapshots',
          { dataset: ds, tag: tag.trim(), recursive: rec },
          {
            title: `Buat snapshot ${ds}?`,
            text:
              `Membuat snapshot ${ds}${rec ? ' beserta semua anaknya' : ''}. Awalnya tidak memakan ruang; ruangnya tumbuh seiring data berubah. ` +
              'Snapshot manual TIDAK dipangkas sanoid — hapus sendiri kalau sudah tidak perlu.',
            okLabel: 'Buat snapshot',
          },
        )
        if (ok) setTag('')
      }}
    >
      <Field label="Tag (opsional)" htmlFor="snap-tag" help="Contoh: sebelum-upgrade">
        <Input id="snap-tag" maxLength={32} autoCapitalize="off" spellCheck={false} value={tag} onChange={(e) => setTag(e.target.value)} />
      </Field>
      <Check label="Ikut semua anak dataset (-r)" checked={rec} onChange={(e) => setRec(e.target.checked)} />
      <SubmitBtn label="Buat snapshot" k="snap-form" />
    </FormCard>
  )
}

function PropForm({ ds, det, run }: FormProps & { det: DatasetDetail | null }) {
  const specs = det?.specs || []
  const [prop, setProp] = useState('')
  const sp = specs.find((x) => x.name === prop) || specs[0]
  const cur = sp ? (det?.props || []).find((p) => p.name === sp.name)?.value : undefined
  const [val, setVal] = useState<string | null>(null)
  // Nilai mengikuti properti terpilih sampai pengguna mengubahnya.
  const value = val ?? cur ?? ''
  useEffect(() => setVal(null), [prop, ds])

  if (!sp) return null
  const choices = [...(sp.inherit ? ['inherit'] : []), ...sp.values]
  return (
    <FormCard
      title="Ubah properti"
      onSubmit={() => {
        const v = value.trim()
        void run(
          'prop-form',
          'api/v1/datasets/props',
          { dataset: ds, prop: sp.name, value: v },
          {
            title: `Ubah ${sp.name}?`,
            text:
              `${ds}: ${sp.name} = ${v}. ${sp.help}.` +
              (sp.name.includes('quota') && v !== 'none' ? ' Kalau batasnya di bawah pemakaian sekarang, tulisan baru akan GAGAL.' : '') +
              (sp.name === 'readonly' && v === 'on' ? ' Container yang menulis ke dataset ini akan mulai error.' : ''),
            okLabel: 'Terapkan properti',
          },
        )
      }}
    >
      <Field label="Properti" htmlFor="prop-name">
        <Select id="prop-name" value={sp.name} onChange={(e) => setProp(e.target.value)}>
          {specs.map((s) => (
            <option key={s.name} value={s.name}>
              {s.name}
            </option>
          ))}
        </Select>
      </Field>
      {sp.size ? (
        <Field label="Ukuran" htmlFor="prop-size" help={`Contoh 50G, atau none. ${sp.help}`}>
          <Input id="prop-size" autoCapitalize="off" spellCheck={false} value={value} onChange={(e) => setVal(e.target.value)} />
        </Field>
      ) : (
        <Field label="Nilai" htmlFor="prop-choice" help={sp.help}>
          <Select id="prop-choice" value={value} onChange={(e) => setVal(e.target.value)}>
            {choices.map((v) => (
              <option key={v} value={v}>
                {v === cur ? `${v} (sekarang)` : v}
              </option>
            ))}
          </Select>
        </Field>
      )}
      <SubmitBtn label="Terapkan properti" k="prop-form" />
    </FormCard>
  )
}

function ChildForm({ ds, det, run }: FormProps & { det: DatasetDetail | null }) {
  const [name, setName] = useState('')
  const [nameErr, setNameErr] = useState('')
  // Aturan nama ZFS yang aman; server tetap memeriksa ulang.
  const checkName = (v: string) =>
    !v.trim()
      ? 'Isi nama dataset, misalnya media.'
      : !/^[A-Za-z0-9][A-Za-z0-9_.:-]*$/.test(v.trim())
        ? 'Pakai huruf, angka, titik, titik dua, garis bawah, atau tanda minus — tanpa spasi atau garis miring.'
        : ''
  const [comp, setComp] = useState('')
  const [quota, setQuota] = useState('')
  const compValues = (det?.specs || []).find((x) => x.name === 'compression')?.values || []
  return (
    <FormCard
      title="Buat dataset anak"
      onSubmit={async () => {
        const e = checkName(name)
        if (e) {
          setNameErr(e)
          document.getElementById('child-name')?.focus()
          return
        }
        const props: Record<string, string> = {}
        if (comp) props.compression = comp
        if (quota.trim()) props.quota = quota.trim()
        const ok = await run(
          'child-form',
          'api/v1/datasets',
          { parent: ds, name: name.trim(), props },
          {
            title: 'Buat dataset?',
            text:
              `Membuat ${ds}/${name.trim()}` +
              (Object.keys(props).length
                ? ` (${Object.entries(props)
                    .map(([k, v]) => k + '=' + v)
                    .join(', ')})`
                : '') +
              '. Dataset baru TIDAK otomatis masuk kebijakan snapshot — lihat bagian Sanoid sesudahnya.',
            okLabel: 'Buat dataset',
          },
        )
        if (ok) {
          setName('')
          setQuota('')
        }
      }}
    >
      <Field label="Nama" htmlFor="child-name" help={`Dibuat sebagai ${ds}/nama`}>
        <Input
          id="child-name"
          maxLength={64}
          autoCapitalize="off"
          spellCheck={false}
          value={name}
          aria-invalid={!!nameErr || undefined}
          aria-describedby={nameErr ? 'child-name-err' : undefined}
          onBlur={() => setNameErr(checkName(name))}
          onChange={(e) => {
            setName(e.target.value)
            setNameErr('')
          }}
        />
        {nameErr ? (
          <p id="child-name-err" className="text-sm text-crit">
            {nameErr}
          </p>
        ) : null}
      </Field>
      <Field label="Compression" htmlFor="child-comp">
        <Select id="child-comp" value={comp} onChange={(e) => setComp(e.target.value)}>
          <option value="">Warisi induk</option>
          {compValues.map((v) => (
            <option key={v} value={v}>
              {v}
            </option>
          ))}
        </Select>
      </Field>
      <Field label="Quota (opsional)" htmlFor="child-quota" help="Contoh: 50G">
        <Input id="child-quota" autoCapitalize="off" spellCheck={false} value={quota} onChange={(e) => setQuota(e.target.value)} />
      </Field>
      <SubmitBtn label="Buat dataset" k="child-form" />
    </FormCard>
  )
}

/* autosnap_2026-12-11_18:34:00_hourly → "2026-12-11 18:34 · hourly";
   issboard_2026-08-14_10:00:00_migrasi → "2026-08-14 10:00 · migrasi".
   Nama lengkapnya tetap di title dan di dialog hapus. */
function snapLabel(label: string) {
  const m = /^(?:autosnap|issboard)_(\d{4}-\d\d-\d\d)_(\d\d:\d\d):\d\d_?(.*)$/.exec(label)
  return m ? `${m[1]} ${m[2]}${m[3] ? ' · ' + m[3] : ''}` : label
}

/* Hapus dataset: hanya daun (tanpa anak), bukan akar pool, tidak dipakai
   container — issboard dan helper sama-sama memeriksa. Konfirmasi mengetik
   nama lengkap, seperti hapus container. */
function DestroyForm({ d, kids, run }: { d?: Dataset; kids: number; run: Run }) {
  if (!d) return null
  const root = !d.name.includes('/')
  const parent = d.name.slice(0, d.name.lastIndexOf('/'))
  const k = 'dataset.destroy ' + d.name
  const explicit = d.snap_policy?.section === d.name
  return (
    <Fold title={<span className="text-crit">Hapus dataset</span>}>
      <div className="grid gap-3 p-4 md:p-5">
        {root ? (
          <Note>Ini akar pool — tidak bisa dihapus dari dashboard.</Note>
        ) : kids ? (
          <Note>
            Dataset ini punya {kids} dataset anak. Hapus anak-anaknya dulu satu per satu, supaya tidak ada cabang yang ikut terhapus tanpa disadari.
          </Note>
        ) : (
          <>
            <Note>
              Menghapus {d.name} beserta {d.snapshot_count} snapshot-nya ({bytes(d.used_bytes)}). Ditolak kalau masih dipakai container. Tidak ada
              undo.
            </Note>
            <BtnRow>
              <ActBtn
                root
                danger
                label="Hapus dataset"
                k={k}
                onClick={async () => {
                  const ok = await run(
                    k,
                    'api/v1/datasets/destroy',
                    { dataset: d.name },
                    {
                      title: `Hapus dataset ${d.name}?`,
                      text:
                        `Seluruh isi ${d.name} (${bytes(d.used_bytes)}) dan ${d.snapshot_count} snapshot-nya dihapus permanen — snapshot ikut hilang, jadi tidak ada titik pulih di mesin ini. ` +
                        'Backup di luar mesin (kalau dataset ini ikut) tidak tersentuh.' +
                        (explicit ? ` Setelah ini hapus juga bagian [${d.name}] di sanoid.conf.` : ''),
                      typeName: d.name,
                      okLabel: 'Hapus dataset',
                      danger: true,
                    },
                  )
                  if (ok) go(parent)
                }}
              />
            </BtnRow>
          </>
        )}
      </div>
    </Fold>
  )
}
