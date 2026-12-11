import { Lock } from 'lucide-react'
import { useCallback, useEffect, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Check, Field, Input } from '@/components/ui/form'
import { getJSON, usePoll } from '@/lib/api'
import { bytes } from '@/lib/format'
import type { Cleaner, CleanImage } from '@/lib/types'
import { useAdmin } from './ctx'
import { ActBtn, BtnRow, Fold, FoldBody, InlineFold, KV, Note, SectionHead } from './ui'

const MIB = 1024 ** 2

/* Angka dihitung saat bagian ini dibuka dan sesudah tiap aksi — bukan tiap
   15 detik: /system/df Docker menghitung ukuran volume, dan itu tidak murah.
   Selama pekerjaan apt berjalan di latar, ditanya ulang tiap 5 detik. */
export function SecCleaner() {
  const [c, setC] = useState<Cleaner | null>(null)
  const load = useCallback(async () => {
    try {
      setC(await getJSON<Cleaner>('api/v1/cleaner'))
    } catch (e) {
      setC({ error: (e as Error).message, journal_min: 0, journal_max: 0 })
    }
  }, [])
  useEffect(() => {
    void load()
  }, [load])
  usePoll(load, 5000, !!c?.host?.apt_running)

  const h = c?.host
  const d = c?.docker
  const imgs = d?.images || []
  const free = imgs.filter((i) => i.kind === 'rollback' || i.kind === 'other' || i.kind === 'dangling')
  const orphans = (d?.volumes || []).filter((v) => v.refs === 0)
  const total =
    (h ? h.apt_cache_bytes + h.autoremove_bytes : 0) +
    free.reduce((a, i) => a + i.size, 0) +
    orphans.reduce((a, v) => a + Math.max(0, v.size), 0) +
    (d?.build_reclaim || 0)

  return (
    <>
      <SectionHead title="Pembersih">
        Ruang yang bisa dikembalikan di host ini. Tidak ada yang dibuang otomatis — tiap bagian dipilih dan dikonfirmasi sendiri.
      </SectionHead>
      {!c ? (
        <Card className="p-4 md:p-5">
          <Note>Menghitung penggunaan… (Docker butuh beberapa detik untuk mengukur volume)</Note>
        </Card>
      ) : c.error ? (
        <Alert tone="crit">Gagal memuat: {c.error}</Alert>
      ) : (
        <div className="grid gap-4">
          <Card className="grid gap-3 p-4 md:p-5">
            <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
              <span className="text-3xl font-semibold leading-none tabular-nums">±{bytes(total)}</span>
              <span className="text-sm text-muted-foreground">bisa dikembalikan</span>
              <Button variant="ghost" size="sm" className="ml-auto" onClick={() => void load()}>
                Hitung ulang
              </Button>
            </div>
            <div className="flex flex-wrap gap-2 text-sm">
              {h ? <Badge variant="secondary">APT {bytes(h.apt_cache_bytes + h.autoremove_bytes)}</Badge> : null}
              {h ? <Badge variant="secondary">Journal {bytes(h.journal_bytes)}</Badge> : null}
              {d ? <Badge variant="secondary">Image {bytes(free.reduce((a, i) => a + i.size, 0))}</Badge> : null}
              {d ? <Badge variant="secondary">Volume yatim {orphans.length}</Badge> : null}
            </div>
            <Note>Ukuran image dijumlah per image; layer yang dipakai bersama membuat yang benar-benar dibebaskan bisa lebih kecil.</Note>
          </Card>

          {c.host_error ? <Alert tone="warn">APT & journal tidak terbaca: {c.host_error}</Alert> : null}
          {h ? <AptCard h={h} reload={load} /> : null}
          {h ? <JournalCard bytesNow={h.journal_bytes} min={c.journal_min} max={c.journal_max} reload={load} /> : null}

          {c.docker_error ? <Alert tone="warn">Docker tidak terbaca: {c.docker_error}</Alert> : null}
          {d ? <ImagesCard imgs={imgs} keep={c.keep || []} reload={load} /> : null}
          {d ? <VolumesCard vols={orphans} reload={load} /> : null}
          {d ? <LeftoverCard d={d} reload={load} /> : null}
        </div>
      )}
    </>
  )
}

type Reload = () => Promise<void>

function Pkgs({ names }: { names: string[] }) {
  return (
    <ul className="grid gap-1 font-mono text-sm">
      {names.map((n) => (
        <li key={n} className="break-all">
          {n}
        </li>
      ))}
    </ul>
  )
}

/* ---------- APT ---------- */
function AptCard({ h, reload }: { h: NonNullable<Cleaner['host']>; reload: Reload }) {
  const { act } = useAdmin()
  const auto = h.autoremove || []
  const rc = h.residual || []
  const k = h.kernel
  const newest = k.installed?.[k.installed.length - 1]
  const run = async (op: string, title: string, text: string, okLabel: string) => {
    await act('clean.' + op, 'api/v1/cleaner/host/' + op, {}, { title, text, okLabel })
    await reload()
  }
  const busy = h.apt_running
  const sum = h.apt_cache_bytes + h.autoremove_bytes
  return (
    <Fold
      level={k.reboot ? 'warn' : undefined}
      title="APT (paket sistem)"
      aside={<span className="text-sm tabular-nums text-muted-foreground">{bytes(sum)}</span>}
      sub={k.reboot ? <span className="text-sm font-medium text-warn">Kernel baru menunggu reboot</span> : undefined}
      open={sum > 50 * MIB || auto.length + rc.length > 0 || busy || k.reboot}
    >
      <FoldBody>
        {busy ? <Alert tone="warn">Pekerjaan apt sedang berjalan di latar. Halaman ini memperbarui sendiri.</Alert> : null}
        <KV
          rows={[
            ['Cache unduhan', bytes(h.apt_cache_bytes)],
            ['Tak terpakai', auto.length ? `${auto.length} paket · ±${bytes(h.autoremove_bytes)}` : 'tidak ada'],
            ['Sisa config', rc.length ? `${rc.length} paket (sudah dihapus, config tertinggal)` : 'tidak ada'],
            [
              'Kernel',
              k.reboot ? (
                <span>
                  jalan <span className="font-mono">{k.running}</span>, terpasang <span className="font-mono">{newest}</span> —{' '}
                  <a href="#reboot" className="underline">
                    reboot
                  </a>{' '}
                  untuk memakainya. Kernel lama baru bisa dibuang autoremove setelah reboot.
                </span>
              ) : (
                <span className="font-mono">{k.running}</span>
              ),
            ],
          ]}
        />
        {auto.length ? (
          <InlineFold label={`Paket yang dibuang autoremove (${auto.length})`}>
            <Pkgs names={auto} />
          </InlineFold>
        ) : null}
        {rc.length ? (
          <InlineFold label={`Paket dengan sisa config (${rc.length})`}>
            <Pkgs names={rc} />
          </InlineFold>
        ) : null}
        <BtnRow>
          <ActBtn
            root
            k="clean.apt-clean"
            label={`Bersihkan cache (${bytes(h.apt_cache_bytes)})`}
            onClick={() =>
              void run(
                'apt-clean',
                'Bersihkan cache APT?',
                'apt-get clean: berkas .deb yang sudah diunduh dibuang. Paket terpasang tidak tersentuh; apt mengunduh ulang kalau butuh.',
                'Bersihkan cache',
              )
            }
          />
          {auto.length ? (
            <ActBtn
              root
              k="clean.autoremove"
              label={`Autoremove ${auto.length} paket`}
              onClick={() =>
                void run(
                  'autoremove',
                  `Buang ${auto.length} paket tak terpakai?`,
                  `apt-get autoremove --purge: ${auto.slice(0, 6).join(', ')}${auto.length > 6 ? ', …' : ''}. Paket ini dulu ikut terpasang sebagai dependensi dan sekarang tidak dibutuhkan apa pun. Daftarnya dihitung ulang apt saat dijalankan.`,
                  'Jalankan autoremove',
                )
              }
            />
          ) : null}
          {rc.length ? (
            <ActBtn
              root
              k="clean.purge"
              label={`Buang sisa config (${rc.length})`}
              onClick={() =>
                void run(
                  'purge',
                  'Buang sisa config paket?',
                  `dpkg --purge untuk ${rc.length} paket yang sudah dihapus: ${rc.slice(0, 6).join(', ')}${rc.length > 6 ? ', …' : ''}. Berkas config-nya di /etc ikut hilang — kalau paketnya dipasang lagi, ia mulai dari config bawaan.`,
                  'Buang sisa config',
                )
              }
            />
          ) : null}
        </BtnRow>
        {h.apt_log?.length ? (
          <InlineFold label="Log pekerjaan apt terakhir">
            <pre className="overflow-x-auto rounded-md bg-muted/50 p-3 text-xs">{h.apt_log.join('\n')}</pre>
          </InlineFold>
        ) : null}
        {h.errors?.length ? <Note>Sebagian tidak terbaca: {h.errors.join('; ')}</Note> : null}
      </FoldBody>
    </Fold>
  )
}

/* ---------- journal ---------- */
function JournalCard({ bytesNow, min, max, reload }: { bytesNow: number; min: number; max: number; reload: Reload }) {
  const { act, note, guard } = useAdmin()
  const [mib, setMib] = useState('200')
  const submit = async () => {
    if (!guard('clean.journal', true)) return
    const v = Math.round(parseFloat(mib) * MIB)
    if (!(v >= min && v <= max)) return note(false, 'clean.journal', `Target antara ${bytes(min)} dan ${bytes(max)}.`)
    if (v >= bytesNow) return note(false, 'clean.journal', `Journal sekarang ${bytes(bytesNow)} — sudah di bawah target itu.`)
    await act(
      'clean.journal',
      'api/v1/cleaner/host/journal',
      { bytes: v },
      {
        title: `Pangkas journal ke ${bytes(v)}?`,
        text: `journalctl --vacuum-size: log tertua dibuang sampai sisa ±${bytes(v)} (sekarang ${bytes(bytesNow)}). Log yang dibuang tidak bisa dibaca lagi — termasuk log audit issboard-helper dari periode itu.`,
        okLabel: 'Pangkas journal',
        danger: true,
      },
    )
    await reload()
  }
  return (
    <Fold
      title="Log journal"
      aside={<span className="text-sm tabular-nums text-muted-foreground">{bytes(bytesNow)}</span>}
      open={bytesNow > 500 * MIB}
    >
      <FoldBody>
        <Note>
          systemd membatasi journal sendiri (bawaan 10% disk, maks 4 GiB). Memangkas di sini sekali jalan; batas permanen diatur SystemMaxUse di
          /etc/systemd/journald.conf.
        </Note>
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            void submit()
          }}
        >
          <Field label="Sisakan (MiB)" htmlFor="jr-mib">
            <Input
              id="jr-mib"
              type="number"
              inputMode="numeric"
              min={min / MIB}
              max={max / MIB}
              className="w-32"
              value={mib}
              onChange={(e) => setMib(e.target.value)}
            />
          </Field>
          <Button type="submit" variant="destructive-outline" size="sm" className="mb-0.5">
            Pangkas
          </Button>
        </form>
      </FoldBody>
    </Fold>
  )
}

/* ---------- image ----------
   Rollback (local/*) tidak pernah tercentang sendiri: image versi lama itulah
   jalan pulang kalau rilis baru bermasalah. Dipilih manual, satu-satu. */
function ImagesCard({ imgs, keep, reload }: { imgs: CleanImage[]; keep: string[]; reload: Reload }) {
  const { act, note } = useAdmin()
  const [sel, setSel] = useState<Set<string>>(new Set())
  const by = (k: CleanImage['kind']) => imgs.filter((i) => i.kind === k)
  const rollback = by('rollback')
  const other = by('other')
  const dangling = by('dangling')
  const locked = by('locked')
  const used = by('used')
  const picked = imgs.filter((i) => sel.has(i.id))
  const pickedSize = picked.reduce((a, i) => a + i.size, 0)
  const free = [...rollback, ...other, ...dangling].reduce((a, i) => a + i.size, 0)

  const toggle = (id: string, on: boolean) =>
    setSel((s) => {
      const n = new Set(s)
      if (on) n.add(id)
      else n.delete(id)
      return n
    })
  const remove = async () => {
    const names = picked.map(tag)
    const ok = await act(
      'clean.images',
      'api/v1/cleaner/images',
      { ids: picked.map((i) => i.id) },
      {
        title: `Hapus ${picked.length} image?`,
        text: `${names.slice(0, 8).join(', ')}${names.length > 8 ? ', …' : ''} (±${bytes(pickedSize)}). Image rollback yang dihapus tidak bisa dipakai untuk kembali ke versi itu tanpa build ulang.`,
        okLabel: `Hapus ${picked.length} image`,
        danger: true,
      },
    )
    if (ok) setSel(new Set())
    await reload()
  }

  const list = (xs: CleanImage[]) => (
    <ul className="grid">
      {xs.map((i) => (
        <li key={i.id}>
          <Check
            label={
              <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
                <span className="break-all font-mono">{tag(i)}</span>
                <span className="tabular-nums text-muted-foreground">{bytes(i.size)}</span>
                <span className="text-muted-foreground">{age(i.created)}</span>
              </span>
            }
            checked={sel.has(i.id)}
            onChange={(e) => toggle(i.id, e.target.checked)}
          />
        </li>
      ))}
    </ul>
  )

  return (
    <Fold title="Image Docker" aside={<span className="text-sm tabular-nums text-muted-foreground">{bytes(free)}</span>} open={free > 500 * MIB}>
      <FoldBody>
        {rollback.length ? (
          <div className="grid gap-1">
            <h3 className="text-sm font-semibold">Rollback lama ({rollback.length})</h3>
            <Note>Build lokal yang tidak dipakai container mana pun. Simpan satu versi sebelumnya untuk jalan pulang.</Note>
            {list(rollback)}
          </div>
        ) : null}
        {other.length ? (
          <div className="grid gap-1">
            <h3 className="text-sm font-semibold">Tidak dipakai ({other.length})</h3>
            {list(other)}
          </div>
        ) : null}
        {!rollback.length && !other.length ? <Note>Tidak ada image bertag yang menganggur.</Note> : null}
        <BtnRow>
          <ActBtn
            k="clean.images"
            danger
            label={picked.length ? `Hapus ${picked.length} image (±${bytes(pickedSize)})` : 'Pilih image dulu'}
            onClick={() => (picked.length ? void remove() : note(false, 'clean.images', 'Centang image yang mau dihapus dulu.'))}
          />
          {dangling.length ? (
            <ActBtn
              k="clean.prune.images"
              label={`Buang ${dangling.length} dangling (${bytes(dangling.reduce((a, i) => a + i.size, 0))})`}
              onClick={async () => {
                await act(
                  'clean.prune.images',
                  'api/v1/cleaner/prune/images',
                  {},
                  {
                    title: 'Buang image dangling?',
                    text: 'Image tanpa tag sisa build/pull lama yang tidak dipakai container. Tidak ada yang merujuknya lagi.',
                    okLabel: 'Buang dangling',
                  },
                )
                await reload()
              }}
            />
          ) : null}
        </BtnRow>
        {locked.length ? (
          <InlineFold
            label={
              <span className="flex items-center gap-1.5">
                <Lock className="size-3.5" aria-hidden /> Terkunci ({locked.length})
              </span>
            }
          >
            <Note>
              Dipakai skrip host (backup, dump) walau tidak ada container-nya. Pola: <span className="font-mono">{keep.join(', ') || '—'}</span> —
              diubah di Pengaturan.
            </Note>
            <ul className="mt-2 grid gap-1 text-sm">
              {locked.map((i) => (
                <li key={i.id} className="flex flex-wrap gap-x-2">
                  <span className="break-all font-mono">{tag(i)}</span>
                  <span className="text-muted-foreground">{bytes(i.size)}</span>
                </li>
              ))}
            </ul>
          </InlineFold>
        ) : null}
        {used.length ? (
          <InlineFold label={`Dipakai container (${used.length}) — tidak ditawarkan`}>
            <ul className="grid gap-1 text-sm">
              {used.map((i) => (
                <li key={i.id} className="flex flex-wrap gap-x-2">
                  <span className="break-all font-mono">{tag(i)}</span>
                  <span className="text-muted-foreground">{(i.used_by || []).join(', ')}</span>
                </li>
              ))}
            </ul>
          </InlineFold>
        ) : null}
      </FoldBody>
    </Fold>
  )
}

function tag(i: CleanImage) {
  return i.tags?.[0] || i.id.replace('sha256:', '').slice(0, 12)
}

function age(unix: number) {
  const d = Math.floor((Date.now() / 1000 - unix) / 86400)
  return d < 1 ? 'hari ini' : `${d} hari`
}

/* ---------- volume yatim ----------
   Satu-satu dengan mengetik nama: volume bisa berisi data yang tidak ada di
   tempat lain, dan "yatim" hanya berarti tidak ada container yang merujuk. */
type Vol = NonNullable<NonNullable<Cleaner['docker']>['volumes']>[number]

function VolumesCard({ vols, reload }: { vols: Vol[]; reload: Reload }) {
  const { act } = useAdmin()
  return (
    <Fold
      title="Volume Docker yatim"
      aside={<span className="text-sm tabular-nums text-muted-foreground">{vols.length}</span>}
      open={vols.length > 0}
    >
      <FoldBody>
        {vols.length ? (
          <ul className="grid gap-3">
            {vols.map((v) => {
              const short = v.anonymous ? v.name.slice(0, 12) : v.name
              return (
                <li key={v.name} className="flex flex-wrap items-center gap-x-3 gap-y-1">
                  <span className="grid min-w-0 flex-1 gap-0.5">
                    <span className="break-all font-mono text-sm" title={v.name}>
                      {v.anonymous ? short + '…' : v.name}
                    </span>
                    <span className="text-sm text-muted-foreground">
                      {v.size >= 0 ? bytes(v.size) : 'ukuran tak diketahui'}
                      {v.anonymous ? ' · anonim' : ''}
                      {v.created ? ' · dibuat ' + v.created.slice(0, 10) : ''}
                    </span>
                  </span>
                  <ActBtn
                    k={'clean.vol.' + v.name}
                    danger
                    label="Hapus"
                    onClick={async () => {
                      await act(
                        'clean.vol.' + v.name,
                        'api/v1/cleaner/volume',
                        { name: v.name },
                        {
                          title: 'Hapus volume?',
                          text: `Volume ${short}${v.anonymous ? '…' : ''} (${v.size >= 0 ? bytes(v.size) : '?'}) tidak dirujuk container mana pun, tapi isinya bisa saja data yang tidak ada di tempat lain. Tidak bisa dibatalkan.`,
                          typeName: short,
                          okLabel: 'Hapus volume',
                          danger: true,
                        },
                      )
                      await reload()
                    }}
                  />
                </li>
              )
            })}
          </ul>
        ) : (
          <Note>Tidak ada volume yatim.</Note>
        )}
      </FoldBody>
    </Fold>
  )
}

/* ---------- build cache & container berhenti ---------- */
function LeftoverCard({ d, reload }: { d: NonNullable<Cleaner['docker']>; reload: Reload }) {
  const { act } = useAdmin()
  const stopped = d.stopped || []
  const prune = async (what: string, title: string, text: string, okLabel: string) => {
    await act('clean.prune.' + what, 'api/v1/cleaner/prune/' + what, {}, { title, text, okLabel })
    await reload()
  }
  return (
    <Fold
      title="Build cache & container berhenti"
      aside={<span className="text-sm tabular-nums text-muted-foreground">{bytes(d.build_reclaim)}</span>}
      open={d.build_reclaim > 500 * MIB || stopped.length > 0}
    >
      <FoldBody>
        <KV
          rows={[
            ['Build cache', d.build_cache ? `${bytes(d.build_cache)} (${bytes(d.build_reclaim)} tidak sedang dipakai)` : 'kosong'],
            ['Container berhenti', stopped.length ? `${stopped.length}` : 'tidak ada'],
          ]}
        />
        {stopped.length ? (
          <ul className="grid gap-1 text-sm">
            {stopped.map((s) => (
              <li key={s.name} className="flex flex-wrap gap-x-2">
                <span className="font-mono">{s.name}</span>
                <span className="break-all text-muted-foreground">
                  {s.image} · {s.status}
                </span>
              </li>
            ))}
          </ul>
        ) : null}
        <BtnRow>
          <ActBtn
            k="clean.prune.build"
            label="Bersihkan build cache"
            onClick={() =>
              void prune(
                'build',
                'Bersihkan build cache?',
                'Cache layer build yang tidak dipakai dibuang. Build berikutnya lebih lama sekali karena mulai dari awal.',
                'Bersihkan',
              )
            }
          />
          {stopped.length ? (
            <ActBtn
              k="clean.prune.containers"
              danger
              label={`Hapus ${stopped.length} container berhenti`}
              onClick={() =>
                void prune(
                  'containers',
                  `Hapus ${stopped.length} container berhenti?`,
                  `${stopped.map((s) => s.name).join(', ')}. Container compose dibuat ulang saat stack-nya dinaikkan lagi; container yang dibuat tangan (docker run) hilang beserta lapisan tulisnya. Volume tidak ikut terhapus.`,
                  'Hapus container',
                )
              }
            />
          ) : null}
        </BtnRow>
        <Note>Image yang dipakai container berhenti baru muncul di daftar image setelah container-nya dihapus.</Note>
      </FoldBody>
    </Fold>
  )
}
