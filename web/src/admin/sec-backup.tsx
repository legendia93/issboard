import { Dices, Plus, X } from 'lucide-react'
import { useState } from 'react'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Check as CheckBox, Field, Input, Textarea } from '@/components/ui/form'
import { getJSON, usePoll } from '@/lib/api'
import { cn } from '@/lib/format'
import type { DBReport } from '@/lib/types'
import { useAdmin } from './ctx'
import { JobLog, StepCard, useJob } from './steps'
import { ActBtn, BtnRow, InlineFold, Note, SubmitBtn } from './ui'

interface TargetView {
  account: string
  bucket: string
  key_hint: string
  secret_set: boolean
  password_set: boolean
}
interface FileSource {
  Name: string
  Paths: string[]
  Excludes: string[] | null
}
interface Stack {
  name: string
  container: string
  user: string
}
export interface BackupView {
  configured: boolean
  r2?: TargetView
  b2?: TargetView
  password_set: boolean
  stacks: Stack[]
  files: FileSource[]
  hc_set: boolean
  work_dir: string
  timer: boolean
  restic: '' | 'restic' | 'docker'
  status_path: string
  lib_path: string
  mode: 'off' | 'bawaan' | 'sendiri'
  error?: string
}

const DEFAULT_STATUS = '/var/lib/backup-pg/status.json'

/* Tempelan alamat lengkap pun diterima: ambil account ID / region-nya saja. */
const r2Account = (v: string) => (v.match(/([0-9a-f]{32})\.r2\.cloudflarestorage\.com/) || [, v.trim()])[1]!
const b2Region = (v: string) => (v.match(/s3\.([a-z]{2}-[a-z]+-\d{3})\.backblazeb2\.com/) || [, v.trim()])[1]!

function randomPassword() {
  const a = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789'
  const b = crypto.getRandomValues(new Uint32Array(28))
  return Array.from(b, (x) => a[x % a.length]).join('')
}

/* Pengaturan backup lewat tombol. Dua jalan:
   - bawaan: kunci R2/B2 + container → helper menulis backup.env & db.env,
     lalu siapkan repo, backup pertama, uji pulih, dan jadwal — semua tombol;
   - sendiri: skrip host yang sudah ada, cukup jalur status.json-nya. */
export function BackupSetup({ db }: { db?: DBReport }) {
  const { act, refresh } = useAdmin()
  const [v, setV] = useState<BackupView | null>(null)
  const [err, setErr] = useState('')
  const [pick, setPick] = useState<'bawaan' | 'sendiri' | null>(null)
  const load = async () => {
    try {
      setV(await getJSON<BackupView>('api/v1/backup'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }
  usePoll(load, 60000)
  const after = async () => {
    await load()
    await refresh()
  }
  const init = useJob('backup-init', after)
  const run = useJob('backup-run', after)
  const uji = useJob('backup-uji', after)

  if (err) return <p className="text-sm text-warn">Pengaturan backup gagal dimuat: {err}</p>
  if (!v) return <Note>Memuat…</Note>
  const mode = pick || (v.mode === 'sendiri' ? 'sendiri' : 'bawaan')
  const last = db?.backup.status?.lastRun
  const builtin = v.mode === 'bawaan'
  const job = (k: string, path: string, j: ReturnType<typeof useJob>) => async () => {
    await act(k, path, null)
    await j.reload()
  }

  return (
    <div className="grid gap-4">
      {v.error ? <p className="text-sm text-warn">{v.error}</p> : null}
      <div className="grid gap-2 sm:grid-cols-2" role="radiogroup" aria-label="Cara backup">
        {(
          [
            ['bawaan', 'Backup bawaan issboard', 'Ke Cloudflare R2 dan/atau Backblaze B2, terenkripsi.'],
            ['sendiri', 'Skrip backup sendiri', 'Sudah punya skrip? issboard cukup membaca hasilnya.'],
          ] as const
        ).map(([id, t, d]) => (
          <label
            key={id}
            className={cn('flex cursor-pointer items-start gap-3 rounded-md border bg-card px-3 py-2.5 text-sm', mode === id && 'border-primary ring-1 ring-primary')}
          >
            <input type="radio" name="backup-mode" className="mt-0.5 accent-[var(--primary)]" checked={mode === id} onChange={() => setPick(id)} />
            <span className="grid gap-0.5">
              <span className="font-medium">{t}</span>
              <span className="text-muted-foreground">{d}</span>
            </span>
          </label>
        ))}
      </div>

      {mode === 'sendiri' ? (
        <OwnScript v={v} onDone={after} />
      ) : (
        <>
          <StepCard
            n={1}
            title="Kunci & isi backup"
            done={v.configured}
            hint="Bucket dan kunci dari dasbor Cloudflare dan Backblaze. Disimpan di server (root saja) dan tidak pernah ditampilkan lagi."
          >
            {v.configured ? (
              <>
                <p className="text-sm">
                  {[v.r2 ? `R2 · ${v.r2.bucket}` : '', v.b2 ? `B2 · ${v.b2.bucket}` : ''].filter(Boolean).join('  ·  ')} · {v.stacks.length} container
                  {v.files.length ? ` · ${v.files.length} folder` : ''}
                </p>
                <InlineFold label="Ubah kunci, container, atau folder">
                  <KeysForm v={v} db={db} onSaved={after} />
                </InlineFold>
              </>
            ) : (
              <KeysForm v={v} db={db} onSaved={after} />
            )}
          </StepCard>

          <StepCard
            n={2}
            title="Siapkan repo"
            done={init.job?.state === 'ok' || !!last}
            hint={
              v.restic === 'docker'
                ? 'Membuat repo terenkripsi di tiap bucket (restic lewat Docker). Sekali saja.'
                : 'Memasang restic dan membuat repo terenkripsi di tiap bucket. Sekali saja.'
            }
          >
            {v.configured ? (
              <>
                <div>
                  <ActBtn root variant={last ? 'outline' : 'default'} label="Siapkan repo" k="backup.init" onClick={job('backup.init', 'api/v1/backup/init', init)} />
                </div>
                {init.job && init.job.state !== 'none' ? <JobLog job={init.job} title="Penyiapan" /> : null}
              </>
            ) : (
              <Note>Simpan kunci dulu (langkah 1).</Note>
            )}
          </StepCard>

          <StepCard
            n={3}
            title="Backup pertama & uji pulih"
            done={!!last?.ok && !!db?.backup.status?.restoreTest?.ok}
            hint="Kirim backup sekarang, lalu buktikan bisa dipulihkan ke container sementara."
          >
            {v.configured ? (
              <>
                <BtnRow>
                  <ActBtn root variant={last ? 'outline' : 'default'} label="Backup sekarang" k="backup.run" onClick={job('backup.run', 'api/v1/backup/run', run)} />
                  <ActBtn root label="Uji pulih" k="backup.uji" onClick={job('backup.uji', 'api/v1/backup/uji', uji)} />
                </BtnRow>
                {run.job && run.job.state !== 'none' ? <JobLog job={run.job} title="Backup" /> : null}
                {uji.job && uji.job.state !== 'none' ? <JobLog job={uji.job} title="Uji pulih" /> : null}
              </>
            ) : (
              <Note>Simpan kunci dulu (langkah 1).</Note>
            )}
          </StepCard>

          <StepCard n={4} title="Jadwal otomatis" done={v.timer} hint="Backup tiap malam pukul 02.30, uji pulih tiap tanggal 1.">
            {v.configured ? (
              <div>
                <ActBtn
                  root
                  variant={v.timer ? 'outline' : 'default'}
                  label={v.timer ? 'Matikan jadwal' : 'Nyalakan jadwal'}
                  k="backup.timer"
                  onClick={async () => {
                    await act('backup.timer', 'api/v1/backup/timer', {
                      on: !v.timer,
                    })
                    await load()
                  }}
                />
              </div>
            ) : (
              <Note>Simpan kunci dulu (langkah 1).</Note>
            )}
          </StepCard>
          {v.configured && !builtin ? (
            <Note>Pemantauan issboard sekarang membaca {v.status_path || '(belum diatur)'}. Menyimpan kunci di langkah 1 memindahkannya ke backup bawaan.</Note>
          ) : null}
        </>
      )}
    </div>
  )
}

function KeysForm({ v, db, onSaved }: { v: BackupView; db?: DBReport; onSaved: () => void }) {
  const { act, guard } = useAdmin()
  const [useR2, setUseR2] = useState(v.configured ? !!v.r2 : true)
  const [useB2, setUseB2] = useState(v.configured ? !!v.b2 : true)
  const [r2, setR2] = useState({
    account: v.r2?.account || '',
    bucket: v.r2?.bucket || '',
    key_id: '',
    secret: '',
  })
  const [b2, setB2] = useState({
    account: v.b2?.account || '',
    bucket: v.b2?.bucket || '',
    key_id: '',
    secret: '',
  })
  const [pw, setPw] = useState('')
  const [pw2, setPw2] = useState('')
  const [shown, setShown] = useState(false)
  const [files, setFiles] = useState<FileRow[]>(
    v.files.map((f) => ({
      name: f.Name,
      paths: f.Paths.join('\n'),
      excl: (f.Excludes || []).join(' '),
    })),
  )
  const [hc, setHc] = useState('')
  const [hcOff, setHcOff] = useState(false)
  // Kata sandi hanya untuk tujuan yang belum punya: repo yang sudah ada terkunci dengan sandinya sendiri.
  const needPw = (useR2 && !v.r2?.password_set) || (useB2 && !v.b2?.password_set)
  // Container: yang terdeteksi + yang sudah di daftar (walau container-nya kini tidak ada).
  const found = (db?.containers || []).map((c) => ({
    name: c.project || c.name,
    container: c.name,
  }))
  const listed = v.stacks.filter((s) => !found.some((f) => f.container === s.container))
  const all = [...found, ...listed.map((s) => ({ name: s.name, container: s.container }))]
  const [sel, setSel] = useState<string[]>(v.configured ? v.stacks.map((s) => s.container) : found.map((f) => f.container))
  const [miss, setMiss] = useState('')

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    const k = 'backup.save'
    if (!guard(k, true)) return
    if (!useR2 && !useB2) return setMiss('Pilih minimal satu tujuan.')
    if (useR2 && !/^[0-9a-f]{32}$/.test(r2.account)) return setMiss('R2: Account ID 32 karakter (huruf a–f dan angka).')
    if (useB2 && !/^[a-z]{2}-[a-z]+-\d{3}$/.test(b2.account)) return setMiss('B2: region seperti us-west-004 (lihat Endpoint bucket).')
    for (const [n, on, t, view] of [
      ['R2', useR2, r2, v.r2],
      ['B2', useB2, b2, v.b2],
    ] as const) {
      if (!on) continue
      if (!t.bucket) return setMiss(`${n}: nama bucket belum diisi.`)
      if (!view && (!t.key_id || !t.secret)) return setMiss(`${n}: kunci belum diisi.`)
    }
    if (needPw) {
      if (pw.length < 12) return setMiss('Kata sandi enkripsi minimal 12 karakter.')
      if (pw !== pw2) return setMiss('Kata sandi enkripsi dan ulangannya belum sama.')
    }
    const fileSrc = files
      .filter((f) => f.name.trim() || f.paths.trim())
      .map((f) => ({
        Name: f.name.trim(),
        Paths: f.paths.split(/\s+/).filter(Boolean),
        Excludes: f.excl.split(/\s+/).filter(Boolean),
      }))
    for (const f of fileSrc) {
      if (!/^[A-Za-z0-9][A-Za-z0-9_.-]*$/.test(f.Name)) return setMiss(`Folder: nama "${f.Name}" — huruf, angka, _ . - saja.`)
      if (!f.Paths.length || f.Paths.some((x) => !x.startsWith('/'))) return setMiss(`${f.Name}: jalur harus absolut (diawali /).`)
    }
    if (!sel.length && !fileSrc.length) return setMiss('Pilih minimal satu container atau tambahkan folder.')
    if (hc && !/^https:\/\/\S+\/\S+$/.test(hc)) return setMiss('Alamat healthchecks: https://hc-ping.com/<id>.')
    const stacks = all
      .filter((s) => sel.includes(s.container))
      .map((s) => ({
        ...s,
        name: s.name.replace(/[^A-Za-z0-9_.-]/g, '-'),
        user: 'auto',
      }))
    const ok = await act(k, 'api/v1/backup/save', {
      r2: useR2 ? r2 : undefined,
      b2: useB2 ? b2 : undefined,
      password: needPw ? pw : '',
      stacks,
      files: fileSrc,
      hc_url: hcOff ? '' : hc || undefined,
    })
    if (ok) {
      setPw('')
      setPw2('')
      setHc('')
      onSaved()
    }
  }

  const target = (id: 'r2' | 'b2', on: boolean, setOn: (b: boolean) => void, t: typeof r2, set: (t: typeof r2) => void, view: TargetView | undefined) => {
    const R2 = id === 'r2'
    return (
      <fieldset className="grid gap-3 rounded-md border p-3">
        <legend className="px-1">
          <CheckBox checked={on} onChange={(e) => setOn(e.target.checked)} label={<b>{R2 ? 'Cloudflare R2' : 'Backblaze B2'}</b>} />
        </legend>
        {on ? (
          <>
            <InlineFold label={R2 ? 'Cara dapat kunci R2' : 'Cara dapat kunci B2'}>
              <Note>
                {R2 ? (
                  <>
                    Dasbor Cloudflare → <b>R2</b> → <i>Create bucket</i>. Lalu <i>Manage API tokens</i> → <i>Create API token</i>, izin <b>Object Read &amp; Write</b>{' '}
                    untuk bucket itu. Account ID ada di halaman R2.
                  </>
                ) : (
                  <>
                    <b>Buckets</b> → <i>Create a Bucket</i> (Private); region ada di <i>Endpoint</i> (s3.<b>us-west-004</b>
                    .backblazeb2.com). Lalu <b>Application Keys</b> → <i>Add a New Application Key</i>, hanya untuk bucket itu, Read and Write.
                  </>
                )}
              </Note>
            </InlineFold>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field label={R2 ? 'Account ID' : 'Region (dari Endpoint)'} htmlFor={`${id}-acc`}>
                <Input
                  id={`${id}-acc`}
                  value={t.account}
                  placeholder={R2 ? '32 karakter' : 'us-west-004'}
                  autoComplete="off"
                  spellCheck={false}
                  onChange={(e) =>
                    set({
                      ...t,
                      account: (R2 ? r2Account : b2Region)(e.target.value),
                    })
                  }
                />
              </Field>
              <Field label="Bucket" htmlFor={`${id}-bucket`}>
                <Input id={`${id}-bucket`} value={t.bucket} autoComplete="off" spellCheck={false} onChange={(e) => set({ ...t, bucket: e.target.value.trim() })} />
              </Field>
              <Field label={R2 ? 'Access Key ID' : 'keyID'} htmlFor={`${id}-key`}>
                <Input
                  id={`${id}-key`}
                  value={t.key_id}
                  placeholder={view ? `tersimpan ${view.key_hint} — kosongkan bila tetap` : ''}
                  autoComplete="off"
                  spellCheck={false}
                  onChange={(e) => set({ ...t, key_id: e.target.value.trim() })}
                />
              </Field>
              <Field label={R2 ? 'Secret Access Key' : 'applicationKey'} htmlFor={`${id}-secret`}>
                <Input
                  id={`${id}-secret`}
                  type="password"
                  value={t.secret}
                  placeholder={view?.secret_set ? 'tersimpan — kosongkan bila tetap' : ''}
                  autoComplete="new-password"
                  onChange={(e) => set({ ...t, secret: e.target.value.trim() })}
                />
              </Field>
            </div>
          </>
        ) : null}
      </fieldset>
    )
  }

  return (
    <form className="grid max-w-3xl gap-4" onSubmit={submit} noValidate>
      {target('r2', useR2, setUseR2, r2, setR2, v.r2)}
      {target('b2', useB2, setUseB2, b2, setB2, v.b2)}

      {!needPw ? (
        <Note>Kata sandi enkripsi tersimpan untuk tiap repo dan tidak bisa diganti dari sini (repo yang sudah ada terkunci dengan sandinya).</Note>
      ) : (
        <fieldset className="grid gap-3">
          <legend className="mb-1 text-sm font-medium">Kata sandi enkripsi</legend>
          <p className="text-sm text-muted-foreground">Untuk repo baru. Simpan juga di pengelola kata sandi: tanpa ini backup tidak bisa dibuka.</p>
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label="Kata sandi" htmlFor="bk-pw">
              <div className="flex gap-2">
                <Input
                  id="bk-pw"
                  type={shown ? 'text' : 'password'}
                  value={pw}
                  autoComplete="new-password"
                  className="font-mono"
                  onChange={(e) => {
                    setPw(e.target.value)
                    setShown(false)
                  }}
                />
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  title="Buat acak"
                  aria-label="Buat kata sandi acak"
                  onClick={() => {
                    const p = randomPassword()
                    setPw(p)
                    setPw2(p)
                    setShown(true)
                  }}
                >
                  <Dices />
                </Button>
              </div>
            </Field>
            <Field label="Ulangi" htmlFor="bk-pw2">
              <Input
                id="bk-pw2"
                type={shown ? 'text' : 'password'}
                value={pw2}
                autoComplete="new-password"
                className="font-mono"
                onChange={(e) => setPw2(e.target.value)}
              />
            </Field>
          </div>
          {shown ? <p className="text-sm text-warn">Salin kata sandi acak ini ke pengelola kata sandi sebelum menyimpan.</p> : null}
        </fieldset>
      )}

      <fieldset className="grid gap-1">
        <legend className="mb-1 text-sm font-medium">Container Postgres yang dibackup</legend>
        {all.length ? (
          all.map((s) => (
            <CheckBox
              key={s.container}
              checked={sel.includes(s.container)}
              onChange={() => setSel(sel.includes(s.container) ? sel.filter((x) => x !== s.container) : [...sel, s.container])}
              label={
                <>
                  <span className="font-mono">{s.container}</span>
                  {!found.some((f) => f.container === s.container) ? <span className="text-warn"> · tidak ditemukan</span> : null}
                </>
              }
            />
          ))
        ) : (
          <Note>Belum ada container Postgres yang terdeteksi.</Note>
        )}
      </fieldset>
      <FilesEditor rows={files} set={setFiles} />

      <Field label="Healthchecks (opsional)" htmlFor="bk-hc" help="Alamat ping dari healthchecks.io — memberi kabar bila backup malam tidak jalan sama sekali.">
        <div className="flex flex-wrap items-center gap-3">
          <Input
            id="bk-hc"
            className="max-w-md flex-1"
            value={hc}
            disabled={hcOff}
            placeholder={v.hc_set ? 'tersimpan — kosongkan bila tetap' : 'https://hc-ping.com/…'}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => setHc(e.target.value.trim())}
          />
          {v.hc_set ? <CheckBox checked={hcOff} onChange={(e) => setHcOff(e.target.checked)} label="Hapus" /> : null}
        </div>
      </Field>
      {miss ? <p className="text-sm text-crit">{miss}</p> : null}
      <SubmitBtn label="Simpan" k="backup.save" />
    </form>
  )
}

interface FileRow {
  name: string
  paths: string
  excl: string
}

/* Folder & berkas yang ikut dibackup. Database SQLite di dalamnya disalin
   aman otomatis (API backup + integrity_check), bukan disalin mentah. */
function FilesEditor({ rows, set }: { rows: FileRow[]; set: (r: FileRow[]) => void }) {
  const upd = (i: number, p: Partial<FileRow>) => set(rows.map((r, j) => (j === i ? { ...r, ...p } : r)))
  return (
    <fieldset className="grid gap-2">
      <legend className="mb-1 text-sm font-medium">Folder & berkas yang dibackup</legend>
      <p className="text-sm text-muted-foreground">Data app di luar Postgres (upload, konfigurasi, SQLite). SQLite disalin aman otomatis.</p>
      {rows.map((r, i) => (
        <div key={i} className="grid gap-2 rounded-md border p-3 sm:grid-cols-[10rem_1fr_12rem_auto] sm:items-start">
          <Input aria-label="Nama" placeholder="nama" value={r.name} spellCheck={false} onChange={(e) => upd(i, { name: e.target.value.trim() })} />
          <Textarea
            aria-label="Jalur, satu per baris"
            className="min-h-10"
            rows={Math.max(1, r.paths.split('\n').length)}
            placeholder="/srv/app/storage"
            value={r.paths}
            spellCheck={false}
            onChange={(e) => upd(i, { paths: e.target.value })}
          />
          <Input aria-label="Kecualikan" placeholder="kecualikan: cache */tmp" value={r.excl} spellCheck={false} onChange={(e) => upd(i, { excl: e.target.value })} />
          <Button type="button" variant="ghost" size="icon" aria-label={`Hapus ${r.name || 'baris'}`} onClick={() => set(rows.filter((_, j) => j !== i))}>
            <X />
          </Button>
        </div>
      ))}
      <div>
        <Button type="button" variant="outline" size="sm" onClick={() => set([...rows, { name: '', paths: '', excl: '' }])}>
          <Plus /> Tambah folder
        </Button>
      </div>
    </fieldset>
  )
}

/* Skrip backup milik host: issboard hanya perlu jalur status.json-nya (dan
   opsional berkas yang memuat PG_STACKS). Ditulis ke /etc/issboard/db.env. */
function OwnScript({ v, onDone }: { v: BackupView; onDone: () => void }) {
  const { act, guard } = useAdmin()
  const own = v.mode === 'sendiri'
  const [status, setStatus] = useState(own ? v.status_path : '')
  const [lib, setLib] = useState(own ? v.lib_path : '')
  const [miss, setMiss] = useState('')
  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!guard('backup.dbenv', true)) return
    if (!/^\/[A-Za-z0-9._/-]+\.json$/.test(status) || status.includes('/.')) return setMiss('Jalur absolut berakhiran .json, tanpa spasi atau ..')
    if (status === DEFAULT_STATUS) return setMiss('Itu jalur backup bawaan — pilih "Backup bawaan issboard" di atas.')
    if (lib && !/^\/[A-Za-z0-9._/-]+\.(sh|env|conf)$/.test(lib)) return setMiss('Berkas daftar: jalur absolut berakhiran .sh, .env, atau .conf.')
    if (
      await act('backup.dbenv', 'api/v1/backup/dbenv', {
        status_path: status,
        lib_path: lib,
      })
    )
      onDone()
  }
  return (
    <Card className="grid gap-4 p-4 md:p-5">
      <p className="text-sm text-muted-foreground">
        Skrip Anda menulis status.json setiap selesai backup (bentuknya di "Format status.json" di bawah). issboard memeriksanya tiap menit.
      </p>
      <form className="grid max-w-2xl gap-4" onSubmit={submit} noValidate>
        <Field label="Berkas status" htmlFor="own-status" help="Contoh: /srv/backup/status.json">
          <Input id="own-status" value={status} autoComplete="off" spellCheck={false} onChange={(e) => (setStatus(e.target.value.trim()), setMiss(''))} />
        </Field>
        <Field label="Berkas daftar container (opsional)" htmlFor="own-lib" help="Berkas berisi PG_STACKS=( … ) — supaya container yang tidak ikut dibackup ditandai.">
          <Input id="own-lib" value={lib} autoComplete="off" spellCheck={false} onChange={(e) => (setLib(e.target.value.trim()), setMiss(''))} />
        </Field>
        {miss ? <p className="text-sm text-crit">{miss}</p> : null}
        <SubmitBtn label="Simpan" k="backup.dbenv" />
      </form>
      {v.mode !== 'off' ? (
        <div className="border-t pt-4">
          <ActBtn
            root
            label="Matikan pemantauan backup"
            k="backup.off"
            onClick={async () => {
              if (
                await act(
                  'backup.off',
                  'api/v1/backup/dbenv',
                  {},
                  {
                    title: 'Matikan pemantauan backup?',
                    text: 'issboard berhenti memeriksa backup dan kartu Backup hilang dari dashboard. Skrip backup itu sendiri tidak disentuh.',
                    okLabel: 'Matikan',
                  },
                )
              )
                onDone()
            }}
          />
        </div>
      ) : null}
    </Card>
  )
}
