import { useCallback, useEffect, useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { Check, Field, Input, Select } from '@/components/ui/form'
import { getJSON } from '@/lib/api'
import { bytes, cn, relTime } from '@/lib/format'
import type { DatasetDetail } from '@/lib/types'
import { useAdmin } from './ctx'
import { ActBtn, Fold, InlineFold, Note, SectionHead, SubmitBtn } from './ui'

const SNAP_MAX = 50

/* Rincian diambil saat dataset dipilih dan sesudah aksi, BUKAN tiap 15 detik:
   dataset dengan ribuan snapshot membuat daftar itu mahal. */
export function SecDatasets() {
  const { status, act, guard } = useAdmin()
  const ds = status?.datasets || []
  const [sel, setSel] = useState('')
  const [det, setDet] = useState<DatasetDetail | null>(null)

  const cur = sel && ds.some((d) => d.name === sel) ? sel : ds[0]?.name || ''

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

  return (
    <>
      <SectionHead title="Dataset & snapshot">
        Pilih dataset untuk melihat properti dan snapshot-nya, membuat snapshot, mengubah properti, atau membuat dataset anak.
      </SectionHead>
      {!ds.length ? (
        <Card className="p-4 md:p-5">
          <Note>Tidak ada dataset.</Note>
        </Card>
      ) : (
        <div className="grid gap-4 lg:grid-cols-[17rem_minmax(0,1fr)] lg:items-start">
          {/* HP: pilihan tunggal; daftar panjang di atas rincian memaksa menggulung jauh. */}
          <div className="lg:hidden">
            <Field label="Dataset" htmlFor="ds-select">
              <Select id="ds-select" value={cur} onChange={(e) => setSel(e.target.value)}>
                {ds.map((d) => (
                  <option key={d.name} value={d.name}>
                    {d.name}
                  </option>
                ))}
              </Select>
            </Field>
          </div>
          <Card className="hidden max-h-[calc(100vh-9rem)] overflow-y-auto p-2 lg:sticky lg:top-20 lg:block">
            <nav aria-label="Dataset">
              {ds.map((d) => (
                <button
                  key={d.name}
                  type="button"
                  aria-current={d.name === cur ? 'true' : undefined}
                  onClick={() => setSel(d.name)}
                  className={cn('grid w-full gap-0.5 rounded-md px-3 py-2 text-left hover:bg-accent', d.name === cur && 'bg-accent')}
                >
                  <span className="truncate font-mono text-sm font-medium">{d.name}</span>
                  <span className="truncate text-xs text-muted-foreground">
                    {bytes(d.used_bytes)} · {d.snapshot_count} snapshot
                    {d.last_snapshot ? ` · ${relTime(d.last_snapshot)}` : ''}
                  </span>
                </button>
              ))}
            </nav>
          </Card>

          <div className="grid min-w-0 gap-4">
            <Card className="p-4 md:p-5">
              <h2 className="break-all font-mono text-base font-semibold">{cur}</h2>
              <Detail det={det} cur={cur} run={run} />
            </Card>
            <div className="grid items-start gap-2 xl:grid-cols-2 xl:gap-4">
              <SnapForm ds={cur} run={run} />
              <PropForm ds={cur} det={det} run={run} />
              <ChildForm ds={cur} det={det} run={run} />
            </div>
          </div>
        </div>
      )}
    </>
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
