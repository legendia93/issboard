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
import { tr } from '@/lib/i18n'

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
interface GDView {
  folder: string
  token_set: boolean
  own_client: boolean
  password_set: boolean
}
export interface BackupView {
  configured: boolean
  r2?: TargetView
  b2?: TargetView
  gd?: GDView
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

/* Token dari rclone authorize: JSON polos (rclone lama) atau base64 dari
   {"token":"{…}"} (rclone baru, bila dipanggil dengan blob config). Server
   membuka keduanya; di sini cukup memastikan ada refresh_token. */
function gdTokenOK(raw: string) {
  if (raw.includes('refresh_token')) return true
  for (const run of raw.replace(/\s+/g, '').match(/[A-Za-z0-9+/_-]{40,}={0,2}/g) || []) {
    try {
      if (atob(run.replace(/-/g, '+').replace(/_/g, '/').replace(/=+$/, '') + '='.repeat((4 - (run.replace(/=+$/, '').length % 4)) % 4)).includes('refresh_token')) return true
    } catch {
      /* bukan base64 */
    }
  }
  return false
}

/* Perintah authorize dengan scope drive.file: blob = base64 tanpa padding
   dari JSON opsi remote (format rclone ≥ 1.56, configmap.Simple.Encode). */
function gdAuthorize(id: string, secret: string) {
  const o: Record<string, string> = { scope: 'drive.file' }
  if (id && secret) Object.assign(o, { client_id: id, client_secret: secret })
  return `rclone authorize "drive" "${btoa(JSON.stringify(o)).replace(/=+$/, '')}"`
}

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

  if (err) return <p className="text-sm text-warn">{tr('Pengaturan backup gagal dimuat', 'Backup settings failed to load')}: {err}</p>
  if (!v) return <Note>{tr('Memuat…', 'Loading…')}</Note>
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
      <div className="grid gap-2 sm:grid-cols-2" role="radiogroup" aria-label={tr('Cara backup', 'Backup method')}>
        {(
          [
            ['bawaan', tr('Backup bawaan issboard', 'Built-in issboard backup'), tr('Ke Cloudflare R2 dan/atau Backblaze B2, terenkripsi.', 'To Cloudflare R2 and/or Backblaze B2, encrypted.')],
            ['sendiri', tr('Skrip backup sendiri', 'Your own backup script'), tr('Sudah punya skrip? issboard cukup membaca hasilnya.', 'Already have a script? issboard just reads its results.')],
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
            title={tr('Kunci & isi backup', 'Keys & backup contents')}
            done={v.configured}
            hint={tr(
              'Bucket dan kunci dari dasbor Cloudflare dan Backblaze. Disimpan di server (root saja) dan tidak pernah ditampilkan lagi.',
              'Buckets and keys from the Cloudflare and Backblaze dashboards. Stored on the server (root only) and never shown again.',
            )}
          >
            {v.configured ? (
              <>
                <p className="text-sm">
                  {[v.r2 ? `R2 · ${v.r2.bucket}` : '', v.b2 ? `B2 · ${v.b2.bucket}` : '', v.gd ? `Google Drive · ${v.gd.folder}` : ''].filter(Boolean).join('  ·  ')} · {v.stacks.length} container
                  {v.files.length ? ` · ${v.files.length} folder` : ''}
                </p>
                <InlineFold label={tr('Ubah kunci, container, atau folder', 'Change keys, containers or folders')}>
                  <KeysForm v={v} db={db} onSaved={after} />
                </InlineFold>
              </>
            ) : (
              <KeysForm v={v} db={db} onSaved={after} />
            )}
          </StepCard>

          <StepCard
            n={2}
            title={tr('Siapkan repo', 'Prepare repos')}
            done={init.job?.state === 'ok' || !!last}
            hint={
              v.restic === 'docker'
                ? tr('Membuat repo terenkripsi di tiap bucket (restic lewat Docker). Sekali saja.', 'Creates an encrypted repo in each bucket (restic via Docker). Once only.')
                : tr('Memasang restic dan membuat repo terenkripsi di tiap bucket. Sekali saja.', 'Installs restic and creates an encrypted repo in each bucket. Once only.')
            }
          >
            {v.configured ? (
              <>
                <div>
                  <ActBtn root variant={last ? 'outline' : 'default'} label={tr('Siapkan repo', 'Prepare repos')} k="backup.init" onClick={job('backup.init', 'api/v1/backup/init', init)} />
                </div>
                {init.job && init.job.state !== 'none' ? <JobLog job={init.job} title={tr('Penyiapan', 'Setup')} /> : null}
              </>
            ) : (
              <Note>{tr('Simpan kunci dulu (langkah 1).', 'Save the keys first (step 1).')}</Note>
            )}
          </StepCard>

          <StepCard
            n={3}
            title={tr('Backup pertama & uji pulih', 'First backup & restore test')}
            done={!!last?.ok && !!db?.backup.status?.restoreTest?.ok}
            hint={tr('Kirim backup sekarang, lalu buktikan bisa dipulihkan ke container sementara.', 'Send a backup now, then prove it restores into a temporary container.')}
          >
            {v.configured ? (
              <>
                <BtnRow>
                  <ActBtn root variant={last ? 'outline' : 'default'} label={tr('Backup sekarang', 'Back up now')} k="backup.run" onClick={job('backup.run', 'api/v1/backup/run', run)} />
                  <ActBtn root label={tr('Uji pulih', 'Restore test')} k="backup.uji" onClick={job('backup.uji', 'api/v1/backup/uji', uji)} />
                </BtnRow>
                {run.job && run.job.state !== 'none' ? <JobLog job={run.job} title="Backup" /> : null}
                {uji.job && uji.job.state !== 'none' ? <JobLog job={uji.job} title={tr('Uji pulih', 'Restore test')} /> : null}
              </>
            ) : (
              <Note>{tr('Simpan kunci dulu (langkah 1).', 'Save the keys first (step 1).')}</Note>
            )}
          </StepCard>

          <StepCard
            n={4}
            title={tr('Jadwal otomatis', 'Automatic schedule')}
            done={v.timer}
            hint={tr('Backup tiap malam pukul 02.30, uji pulih tiap tanggal 1.', 'Backup every night at 02:30, restore test on the 1st of each month.')}
          >
            {v.configured ? (
              <div>
                <ActBtn
                  root
                  variant={v.timer ? 'outline' : 'default'}
                  label={v.timer ? tr('Matikan jadwal', 'Turn off schedule') : tr('Nyalakan jadwal', 'Turn on schedule')}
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
              <Note>{tr('Simpan kunci dulu (langkah 1).', 'Save the keys first (step 1).')}</Note>
            )}
          </StepCard>
          {v.configured && !builtin ? (
            <Note>
              {tr(
                `Pemantauan issboard sekarang membaca ${v.status_path || '(belum diatur)'}. Menyimpan kunci di langkah 1 memindahkannya ke backup bawaan.`,
                `issboard monitoring currently reads ${v.status_path || '(not set)'}. Saving keys in step 1 switches it to the built-in backup.`,
              )}
            </Note>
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
  const [useGD, setUseGD] = useState(!!v.gd)
  const [gd, setGD] = useState({ folder: v.gd?.folder || 'issboard-restic', token: '', client_id: '', client_secret: '' })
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
  const needPw = (useR2 && !v.r2?.password_set) || (useB2 && !v.b2?.password_set) || (useGD && !v.gd?.password_set)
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
    if (!useR2 && !useB2 && !useGD) return setMiss(tr('Pilih minimal satu tujuan.', 'Choose at least one destination.'))
    if (useGD && !/^[A-Za-z0-9][A-Za-z0-9._-]*$/.test(gd.folder)) return setMiss(tr('Google Drive: nama folder huruf, angka, _ . - saja.', 'Google Drive: folder name letters, digits, _ . - only.'))
    if (useGD && !v.gd?.token_set && !gdTokenOK(gd.token)) return setMiss(tr('Google Drive: tempel token dari rclone authorize.', 'Google Drive: paste the token from rclone authorize.'))
    if (useGD && !!gd.client_id !== !!gd.client_secret) return setMiss(tr('Google Drive: client ID dan secret diisi berdua, atau kosongkan keduanya.', 'Google Drive: fill in both client ID and secret, or neither.'))
    if (useR2 && !/^[0-9a-f]{32}$/.test(r2.account)) return setMiss(tr('R2: Account ID 32 karakter (huruf a–f dan angka).', 'R2: Account ID is 32 characters (letters a–f and digits).'))
    if (useB2 && !/^[a-z]{2}-[a-z]+-\d{3}$/.test(b2.account)) return setMiss(tr('B2: region seperti us-west-004 (lihat Endpoint bucket).', 'B2: region like us-west-004 (see the bucket Endpoint).'))
    for (const [n, on, t, view] of [
      ['R2', useR2, r2, v.r2],
      ['B2', useB2, b2, v.b2],
    ] as const) {
      if (!on) continue
      if (!t.bucket) return setMiss(`${n}: nama bucket belum diisi.`)
      if (!view && (!t.key_id || !t.secret)) return setMiss(`${n}: kunci belum diisi.`)
    }
    if (needPw) {
      if (pw.length < 12) return setMiss(tr('Kata sandi enkripsi minimal 12 karakter.', 'The encryption password needs at least 12 characters.'))
      if (pw !== pw2) return setMiss(tr('Kata sandi enkripsi dan ulangannya belum sama.', "The encryption password and its confirmation don't match."))
    }
    const fileSrc = files
      .filter((f) => f.name.trim() || f.paths.trim())
      .map((f) => ({
        Name: f.name.trim(),
        Paths: f.paths.split(/\s+/).filter(Boolean),
        Excludes: f.excl.split(/\s+/).filter(Boolean),
      }))
    for (const f of fileSrc) {
      if (!/^[A-Za-z0-9][A-Za-z0-9_.-]*$/.test(f.Name)) return setMiss(tr(`Folder: nama "${f.Name}" — huruf, angka, _ . - saja.`, `Folder: name "${f.Name}" — letters, digits, _ . - only.`))
      if (!f.Paths.length || f.Paths.some((x) => !x.startsWith('/'))) return setMiss(`${f.Name}: jalur harus absolut (diawali /).`)
    }
    if (!sel.length && !fileSrc.length) return setMiss(tr('Pilih minimal satu container atau tambahkan folder.', 'Choose at least one container or add a folder.'))
    if (hc && !/^https:\/\/\S+\/\S+$/.test(hc)) return setMiss(tr('Alamat healthchecks: https://hc-ping.com/<id>.', 'Healthchecks address: https://hc-ping.com/<id>.'))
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
      gd: useGD ? gd : undefined,
      password: needPw ? pw : '',
      stacks,
      files: fileSrc,
      hc_url: hcOff ? '' : hc || undefined,
    })
    if (ok) {
      setPw('')
      setPw2('')
      setHc('')
      setGD({ ...gd, token: '', client_id: '', client_secret: '' })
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
            <InlineFold label={R2 ? tr('Cara dapat kunci R2', 'How to get R2 keys') : tr('Cara dapat kunci B2', 'How to get B2 keys')}>
              <Note>
                {R2
                  ? tr(
                      <>
                        Dasbor Cloudflare → <b>R2</b> → <i>Create bucket</i>. Lalu <i>Manage API tokens</i> → <i>Create API token</i>, izin{' '}
                        <b>Object Read &amp; Write</b> untuk bucket itu. Account ID ada di halaman R2.
                      </>,
                      <>
                        Cloudflare dashboard → <b>R2</b> → <i>Create bucket</i>. Then <i>Manage API tokens</i> → <i>Create API token</i> with{' '}
                        <b>Object Read &amp; Write</b> on that bucket. The Account ID is on the R2 page.
                      </>,
                    )
                  : tr(
                      <>
                        <b>Buckets</b> → <i>Create a Bucket</i> (Private); region ada di <i>Endpoint</i> (s3.<b>us-west-004</b>
                        .backblazeb2.com). Lalu <b>Application Keys</b> → <i>Add a New Application Key</i>, hanya untuk bucket itu, Read and Write.
                      </>,
                      <>
                        <b>Buckets</b> → <i>Create a Bucket</i> (Private); the region is in the <i>Endpoint</i> (s3.<b>us-west-004</b>
                        .backblazeb2.com). Then <b>Application Keys</b> → <i>Add a New Application Key</i>, for that bucket only, Read and Write.
                      </>,
                    )}
              </Note>
            </InlineFold>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field label={R2 ? 'Account ID' : tr('Region (dari Endpoint)', 'Region (from Endpoint)')} htmlFor={`${id}-acc`}>
                <Input
                  id={`${id}-acc`}
                  value={t.account}
                  placeholder={R2 ? tr('32 karakter', '32 characters') : 'us-west-004'}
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
                  placeholder={view ? tr(`tersimpan ${view.key_hint} — kosongkan bila tetap`, `saved ${view.key_hint} — leave empty to keep`) : ''}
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
                  placeholder={view?.secret_set ? tr('tersimpan — kosongkan bila tetap', 'saved — leave empty to keep') : ''}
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
      <fieldset className="grid gap-3 rounded-md border p-3">
        <legend className="px-1">
          <CheckBox checked={useGD} onChange={(e) => setUseGD(e.target.checked)} label={<b>Google Drive</b>} />
        </legend>
        {useGD ? (
          <>
            <ol className="ml-4 list-decimal space-y-1 text-sm text-muted-foreground">
              <li>
                {tr('Di laptop/HP yang punya browser dan rclone, jalankan:', 'On a laptop/phone with a browser and rclone, run:')}
                <code className="mt-1 block break-all rounded bg-muted px-2 py-1 text-foreground">{gdAuthorize(gd.client_id, gd.client_secret)}</code>
              </li>
              <li>{tr('Login Google, izinkan, lalu salin seluruh token yang tercetak dan tempel di bawah.', 'Sign in to Google, allow access, then copy the whole printed token and paste it below.')}</li>
            </ol>
            <Note>
              {tr(
                'Izin drive.file: rclone hanya melihat berkas yang ia buat sendiri, bukan isi Drive lainnya. Butuh restic dan rclone di host (dipasang otomatis saat “Siapkan repo”), apa pun mode restic-nya. Kuotanya dibaca dari Drive tiap malam (total dikurangi yang dipakai Gmail/Foto), dan penjaga 75% berlaku di situ. Unggah dibatasi Google 750 GB/hari.',
                'drive.file permission: rclone only sees files it created, not the rest of your Drive. Needs restic and rclone on the host (installed automatically by “Prepare repo”), whatever the restic mode. Its quota is read from Drive nightly (total minus what Gmail/Photos use), and the 75% guard applies to that. Google limits uploads to 750 GB/day.',
              )}
            </Note>
            <div className="grid gap-3 sm:grid-cols-2">
              <Field label={tr('Folder di Drive', 'Folder in Drive')} htmlFor="gd-folder">
                <Input id="gd-folder" value={gd.folder} disabled={!!v.gd} onChange={(e) => setGD({ ...gd, folder: e.target.value.trim() })} />
              </Field>
              <Field label="Token" htmlFor="gd-token">
                <Textarea
                  id="gd-token"
                  rows={2}
                  value={gd.token}
                  placeholder={v.gd?.token_set ? tr('tersimpan — tempel baru untuk mengganti', 'saved — paste a new one to replace') : '{"access_token":…}'}
                  onChange={(e) => setGD({ ...gd, token: e.target.value })}
                />
              </Field>
            </div>
            <InlineFold label={tr('Client ID sendiri (opsional, disarankan)', 'Own client ID (optional, recommended)')}>
              <p className="mb-2 text-sm text-muted-foreground">
                {tr(
                  'Client ID bawaan rclone dipakai bersama semua orang dan sering kena batas kecepatan. Buat di Google Cloud Console → APIs & Services → Credentials → OAuth client ID (Desktop app), aktifkan Google Drive API. Isi di sini sebelum menjalankan perintah di atas.',
                  "rclone's built-in client ID is shared by everyone and often rate-limited. Create one in Google Cloud Console → APIs & Services → Credentials → OAuth client ID (Desktop app), and enable the Google Drive API. Fill it in before running the command above.",
                )}
                {v.gd?.own_client ? tr(' Sekarang tersimpan: client ID sendiri.', ' Currently saved: own client ID.') : ''}
              </p>
              <div className="grid gap-3 sm:grid-cols-2">
                <Field label="Client ID" htmlFor="gd-cid">
                  <Input id="gd-cid" value={gd.client_id} onChange={(e) => setGD({ ...gd, client_id: e.target.value.trim() })} />
                </Field>
                <Field label="Client secret" htmlFor="gd-cs">
                  <Input id="gd-cs" type="password" value={gd.client_secret} onChange={(e) => setGD({ ...gd, client_secret: e.target.value.trim() })} />
                </Field>
              </div>
            </InlineFold>
          </>
        ) : null}
      </fieldset>

      {!needPw ? (
        <Note>
          {tr(
            'Kata sandi enkripsi tersimpan untuk tiap repo dan tidak bisa diganti dari sini (repo yang sudah ada terkunci dengan sandinya).',
            "Each repo's encryption password is saved and can't be changed here (an existing repo is locked with its password).",
          )}
        </Note>
      ) : (
        <fieldset className="grid gap-3">
          <legend className="mb-1 text-sm font-medium">{tr('Kata sandi enkripsi', 'Encryption password')}</legend>
          <p className="text-sm text-muted-foreground">
            {tr(
              'Untuk repo baru. Simpan juga di pengelola kata sandi: tanpa ini backup tidak bisa dibuka.',
              'For new repos. Also keep it in a password manager: without it the backup cannot be opened.',
            )}
          </p>
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={tr('Kata sandi', 'Password')} htmlFor="bk-pw">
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
                  title={tr('Buat acak', 'Generate')}
                  aria-label={tr('Buat kata sandi acak', 'Generate a random password')}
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
            <Field label={tr('Ulangi', 'Repeat')} htmlFor="bk-pw2">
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
          {shown ? (
            <p className="text-sm text-warn">
              {tr('Salin kata sandi acak ini ke pengelola kata sandi sebelum menyimpan.', 'Copy this random password into a password manager before saving.')}
            </p>
          ) : null}
        </fieldset>
      )}

      <fieldset className="grid gap-1">
        <legend className="mb-1 text-sm font-medium">{tr('Container Postgres yang dibackup', 'Postgres containers to back up')}</legend>
        {all.length ? (
          all.map((s) => (
            <CheckBox
              key={s.container}
              checked={sel.includes(s.container)}
              onChange={() => setSel(sel.includes(s.container) ? sel.filter((x) => x !== s.container) : [...sel, s.container])}
              label={
                <>
                  <span className="font-mono">{s.container}</span>
                  {!found.some((f) => f.container === s.container) ? <span className="text-warn"> · {tr('tidak ditemukan', 'not found')}</span> : null}
                </>
              }
            />
          ))
        ) : (
          <Note>{tr('Belum ada container Postgres yang terdeteksi.', 'No Postgres containers detected yet.')}</Note>
        )}
      </fieldset>
      <FilesEditor rows={files} set={setFiles} />

      <Field
        label={tr('Healthchecks (opsional)', 'Healthchecks (optional)')}
        htmlFor="bk-hc"
        help={tr('Alamat ping dari healthchecks.io — memberi kabar bila backup malam tidak jalan sama sekali.', "Ping address from healthchecks.io — alerts you if the nightly backup doesn't run at all.")}
      >
        <div className="flex flex-wrap items-center gap-3">
          <Input
            id="bk-hc"
            className="max-w-md flex-1"
            value={hc}
            disabled={hcOff}
            placeholder={v.hc_set ? tr('tersimpan — kosongkan bila tetap', 'saved — leave empty to keep') : 'https://hc-ping.com/…'}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => setHc(e.target.value.trim())}
          />
          {v.hc_set ? <CheckBox checked={hcOff} onChange={(e) => setHcOff(e.target.checked)} label={tr('Hapus', 'Remove')} /> : null}
        </div>
        <InlineFold label={tr('Cara dapat alamat ping', 'How to get a ping address')}>
          <Note>
            {tr(
              <>
                Daftar gratis di <b>healthchecks.io</b> → <i>Add Check</i>: period <b>1 day</b>, grace <b>2 hours</b> → salin <i>Ping URL</i>.
                Sambungkan notifikasinya (Telegram, email) di <i>Integrations</i>.
              </>,
              <>
                Sign up free at <b>healthchecks.io</b> → <i>Add Check</i>: period <b>1 day</b>, grace <b>2 hours</b> → copy the <i>Ping URL</i>.
                Connect notifications (Telegram, email) under <i>Integrations</i>.
              </>,
            )}
          </Note>
        </InlineFold>
      </Field>
      {miss ? <p className="text-sm text-crit">{miss}</p> : null}
      <SubmitBtn label={tr('Simpan', 'Save')} k="backup.save" />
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
      <legend className="mb-1 text-sm font-medium">{tr('Folder & berkas yang dibackup', 'Folders & files to back up')}</legend>
      <p className="text-sm text-muted-foreground">
        {tr('Data app di luar Postgres (upload, konfigurasi, SQLite). SQLite disalin aman otomatis.', 'App data outside Postgres (uploads, config, SQLite). SQLite is copied safely automatically.')}
      </p>
      {rows.map((r, i) => (
        <div key={i} className="grid gap-2 rounded-md border p-3 sm:grid-cols-[10rem_1fr_12rem_auto] sm:items-start">
          <Input aria-label={tr('Nama', 'Name')} placeholder={tr('nama', 'name')} value={r.name} spellCheck={false} onChange={(e) => upd(i, { name: e.target.value.trim() })} />
          <Textarea
            aria-label={tr('Jalur, satu per baris', 'Paths, one per line')}
            className="min-h-10"
            rows={Math.max(1, r.paths.split('\n').length)}
            placeholder="/srv/app/storage"
            value={r.paths}
            spellCheck={false}
            onChange={(e) => upd(i, { paths: e.target.value })}
          />
          <Input aria-label={tr('Kecualikan', 'Exclude')} placeholder={tr('kecualikan: cache */tmp', 'exclude: cache */tmp')} value={r.excl} spellCheck={false} onChange={(e) => upd(i, { excl: e.target.value })} />
          <Button type="button" variant="ghost" size="icon" aria-label={tr(`Hapus ${r.name || 'baris'}`, `Remove ${r.name || 'row'}`)} onClick={() => set(rows.filter((_, j) => j !== i))}>
            <X />
          </Button>
        </div>
      ))}
      <div>
        <Button type="button" variant="outline" size="sm" onClick={() => set([...rows, { name: '', paths: '', excl: '' }])}>
          <Plus /> {tr('Tambah folder', 'Add folder')}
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
    if (!/^\/[A-Za-z0-9._/-]+\.json$/.test(status) || status.includes('/.')) return setMiss(tr('Jalur absolut berakhiran .json, tanpa spasi atau ..', 'An absolute path ending in .json, without spaces or ..'))
    if (status === DEFAULT_STATUS) return setMiss(tr('Itu jalur backup bawaan — pilih "Backup bawaan issboard" di atas.', 'That is the built-in backup path — choose "Built-in issboard backup" above.'))
    if (lib && !/^\/[A-Za-z0-9._/-]+\.(sh|env|conf)$/.test(lib)) return setMiss(tr('Berkas daftar: jalur absolut berakhiran .sh, .env, atau .conf.', 'List file: an absolute path ending in .sh, .env or .conf.'))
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
        {tr(
          'Skrip Anda menulis status.json setiap selesai backup (bentuknya di "Format status.json" di bawah). issboard memeriksanya tiap menit.',
          'Your script writes status.json after every backup (see "status.json format" below). issboard checks it every minute.',
        )}
      </p>
      <form className="grid max-w-2xl gap-4" onSubmit={submit} noValidate>
        <Field label={tr('Berkas status', 'Status file')} htmlFor="own-status" help={tr('Contoh: /srv/backup/status.json', 'Example: /srv/backup/status.json')}>
          <Input id="own-status" value={status} autoComplete="off" spellCheck={false} onChange={(e) => (setStatus(e.target.value.trim()), setMiss(''))} />
        </Field>
        <Field
          label={tr('Berkas daftar container (opsional)', 'Container list file (optional)')}
          htmlFor="own-lib"
          help={tr('Berkas berisi PG_STACKS=( … ) — supaya container yang tidak ikut dibackup ditandai.', 'A file containing PG_STACKS=( … ) — so containers left out of the backup get flagged.')}
        >
          <Input id="own-lib" value={lib} autoComplete="off" spellCheck={false} onChange={(e) => (setLib(e.target.value.trim()), setMiss(''))} />
        </Field>
        {miss ? <p className="text-sm text-crit">{miss}</p> : null}
        <SubmitBtn label={tr('Simpan', 'Save')} k="backup.dbenv" />
      </form>
      {v.mode !== 'off' ? (
        <div className="border-t pt-4">
          <ActBtn
            root
            label={tr('Matikan pemantauan backup', 'Turn off backup monitoring')}
            k="backup.off"
            onClick={async () => {
              if (
                await act(
                  'backup.off',
                  'api/v1/backup/dbenv',
                  {},
                  {
                    title: tr('Matikan pemantauan backup?', 'Turn off backup monitoring?'),
                    text: tr(
                      'issboard berhenti memeriksa backup dan kartu Backup hilang dari dashboard. Skrip backup itu sendiri tidak disentuh.',
                      'issboard stops checking backups and the Backup card disappears from the dashboard. The backup script itself is not touched.',
                    ),
                    okLabel: tr('Matikan', 'Turn off'),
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
