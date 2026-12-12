import { useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { Field, Select } from '@/components/ui/form'
import { getJSON, usePoll } from '@/lib/api'
import { bytes } from '@/lib/format'
import { useAdmin } from './ctx'
import { JobLog, useJob } from './steps'
import { ActBtn, BtnRow, KV, Note, SectionHead, SubmitBtn } from './ui'

interface SwapDev {
  name: string
  kind: 'zram' | 'file' | 'partition'
  size: number
  used: number
  prio: number
}
interface BaseState {
  mem_total: number
  swaps: SwapDev[]
  zram_installed: boolean
  zram_ours: boolean
  zram_foreign: boolean
  swapfile: boolean
  swapfile_size?: number
  root_fs: string
  root_free: number
  swapfile_why?: string
  lang: string
  generated: string[]
  supported: string[]
  locale_gen: boolean
  busy: boolean
  errors?: string[]
}

/* Swap dan locale berbagi satu keadaan dan satu job (issboard-job-base). */
function useBase() {
  const [st, setSt] = useState<BaseState | null>(null)
  const [err, setErr] = useState('')
  const load = async () => {
    try {
      setSt(await getJSON<BaseState>('api/v1/system/base'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(load, 60000)
  const { job, reload } = useJob('base', load)
  return { st, err, load, job, reload }
}

function Head({ err, st }: { err: string; st: BaseState | null }) {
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

function BaseJob({ job }: { job: ReturnType<typeof useJob>['job'] }) {
  return job && job.state !== 'none' ? (
    <Card className="p-4 md:p-5">
      <JobLog job={job} title="Pekerjaan terakhir" />
    </Card>
  ) : null
}

const kindLabel = { zram: 'zram', file: 'berkas', partition: 'partisi' }
const SIZES = [1, 2, 4, 8, 16]

/* ---------- Swap ---------- */
export function SecSwap() {
  const { act, guard } = useAdmin()
  const { st, err, load, job, reload } = useBase()
  const [gib, setGib] = useState('')
  const run = async (key: string, kind: string, value: string, confirm?: Parameters<typeof act>[3]) => {
    if (!guard(key, true)) return
    if (await act(key, 'api/v1/system/swap', { kind, value }, confirm)) {
      await reload()
      await load()
    }
  }
  const def = st ? String(st.mem_total >= 8 << 30 ? 4 : 2) : '2'
  return (
    <>
      <SectionHead title="Swap">Cadangan memori saat RAM penuh, supaya aplikasi tidak langsung dimatikan.</SectionHead>
      <div className="grid gap-4">
        <Head err={err} st={st} />
        {st ? (
          <>
            <Card className="grid gap-3 p-4 md:p-5">
              <h2 className="text-base font-semibold tracking-tight">Sekarang</h2>
              <KV
                rows={[
                  ['RAM', bytes(st.mem_total)],
                  [
                    'Swap',
                    st.swaps.length ? (
                      <span className="grid gap-1">
                        {st.swaps.map((d) => (
                          <span key={d.name}>
                            <span className="font-mono text-xs">{d.name}</span> · {kindLabel[d.kind] ?? d.kind} · {bytes(d.size)}, terpakai {bytes(d.used)}
                          </span>
                        ))}
                      </span>
                    ) : (
                      'tidak ada'
                    ),
                  ],
                ]}
              />
            </Card>

            <Card className="grid gap-3 p-4 md:p-5">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-base font-semibold tracking-tight">zram</h2>
                <Badge variant="secondary">dianjurkan</Badge>
                {st.zram_ours ? <Badge variant="outline">nyala</Badge> : null}
              </div>
              <Note>Swap terkompresi di RAM: setengah RAM, paling besar 4 GiB. Aman untuk root di ZFS.</Note>
              {st.zram_foreign ? (
                <Note>/etc/systemd/zram-generator.conf sudah ada dan bukan buatan issboard — tidak diubah dari sini.</Note>
              ) : (
                <BtnRow>
                  {st.zram_ours ? (
                    <ActBtn
                      root
                      danger
                      label="Matikan zram"
                      k="swap.zram"
                      onClick={() =>
                        run('swap.zram', 'zram', 'off', {
                          title: 'Matikan zram?',
                          text: 'Isi zram dipindah ke RAM dulu. Kalau tidak muat, zram tetap nyala dan tidak ada yang berubah.',
                          okLabel: 'Matikan',
                          danger: true,
                        })
                      }
                    />
                  ) : (
                    <ActBtn root variant="default" label="Nyalakan zram" k="swap.zram" onClick={() => run('swap.zram', 'zram', 'on')} />
                  )}
                </BtnRow>
              )}
              {!st.zram_installed && !st.zram_ours ? <Note>Paket systemd-zram-generator dipasang otomatis.</Note> : null}
            </Card>

            <Card className="grid gap-3 p-4 md:p-5">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-base font-semibold tracking-tight">Swapfile</h2>
                <span className="font-mono text-xs text-muted-foreground">/swapfile</span>
                {st.swapfile ? <Badge variant="outline">ada{st.swapfile_size ? ` · ${bytes(st.swapfile_size)}` : ''}</Badge> : null}
              </div>
              {st.swapfile ? (
                <BtnRow>
                  <ActBtn
                    root
                    danger
                    label="Hapus swapfile"
                    k="swap.file"
                    onClick={() =>
                      run('swap.file', 'file', 'off', {
                        title: 'Hapus /swapfile?',
                        text: 'Swap dimatikan, baris di /etc/fstab dibuang, lalu berkasnya dihapus.',
                        okLabel: 'Hapus',
                        danger: true,
                      })
                    }
                  />
                </BtnRow>
              ) : st.swapfile_why ? (
                <Note>Tidak tersedia: {st.swapfile_why}.</Note>
              ) : (
                <form
                  className="grid max-w-md gap-3"
                  onSubmit={(e) => {
                    e.preventDefault()
                    void run('swap.file', 'file', gib || def)
                  }}
                >
                  <Field label="Ukuran" htmlFor="swap-size">
                    <Select id="swap-size" value={gib || def} onChange={(e) => setGib(e.target.value)}>
                      {SIZES.map((n) => (
                        <option key={n} value={n} disabled={(n + 2) * 2 ** 30 > st.root_free}>
                          {n} GiB
                        </option>
                      ))}
                    </Select>
                  </Field>
                  <Note>
                    Di {st.root_fs || '/'} — sisa {bytes(st.root_free)}. Ditambahkan ke /etc/fstab supaya tetap ada setelah reboot.
                  </Note>
                  <SubmitBtn label="Buat swapfile" k="swap.file" />
                </form>
              )}
            </Card>
            <BaseJob job={job} />
          </>
        ) : null}
      </div>
    </>
  )
}

/* ---------- Locale ---------- */
export function SecLocale() {
  const { act, guard } = useAdmin()
  const { st, err, load, job, reload } = useBase()
  const [pick, setPick] = useState('')
  const run = async (mode: 'add' | 'default') => {
    const locale = pick || st?.lang || 'C.UTF-8'
    const key = 'locale.' + mode
    if (!guard(key, true)) return
    if (await act(key, 'api/v1/system/locale', { locale, mode })) {
      await reload()
      await load()
    }
  }
  return (
    <>
      <SectionHead title="Locale">Locale: bahasa dan format tanggal/angka untuk terminal dan layanan.</SectionHead>
      <div className="grid gap-4">
        <Head err={err} st={st} />
        {st ? (
          <>
            <Card className="grid gap-4 p-4 md:p-5">
              <KV
                rows={[
                  ['Bawaan', st.lang ? <span className="font-mono text-xs">{st.lang}</span> : 'belum diatur'],
                  [
                    'Sudah dibuat',
                    st.generated.length ? (
                      <span className="flex flex-wrap gap-1">
                        {st.generated.map((l) => (
                          <Badge key={l} variant="outline">
                            {l}
                          </Badge>
                        ))}
                      </span>
                    ) : (
                      'belum ada'
                    ),
                  ],
                ]}
              />
              {!st.lang || !st.generated.includes(st.lang) ? (
                <Alert tone="warn">
                  {st.lang ? `${st.lang} belum dibuat` : 'Locale bawaan belum diatur'} — apt dan SSH bisa menampilkan peringatan "Setting locale failed". Pilih
                  satu di bawah lalu tekan Jadikan bawaan.
                </Alert>
              ) : null}
              <form
                className="grid max-w-md gap-3"
                onSubmit={(e) => {
                  e.preventDefault()
                  void run('default')
                }}
              >
                <Field label="Locale" htmlFor="locale">
                  <Select id="locale" value={pick || st.lang || 'C.UTF-8'} onChange={(e) => setPick(e.target.value)}>
                    {(st.supported.includes(st.lang) || !st.lang ? st.supported : [st.lang, ...st.supported]).map((l) => (
                      <option key={l} value={l}>
                        {l}
                      </option>
                    ))}
                  </Select>
                </Field>
                <BtnRow>
                  <SubmitBtn label="Jadikan bawaan" k="locale.default" />
                  <ActBtn root label="Buat saja" k="locale.add" onClick={() => void run('add')} />
                </BtnRow>
                <Note>
                  Bawaan berlaku untuk login berikutnya; layanan memakainya setelah reboot.
                  {!st.locale_gen ? ' Paket locales dipasang otomatis.' : ''}
                </Note>
              </form>
            </Card>
            <BaseJob job={job} />
          </>
        ) : null}
      </div>
    </>
  )
}
