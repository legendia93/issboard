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
import { tr } from '@/lib/i18n'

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
      <SectionHead title={tr('Pembersih', 'Cleaner')}>
        {tr('Ruang yang bisa dikembalikan di host ini. Tidak ada yang dibuang otomatis — tiap bagian dipilih dan dikonfirmasi sendiri.', 'Space you can reclaim on this host. Nothing is removed automatically — each part is chosen and confirmed by you.')}
      </SectionHead>
      {!c ? (
        <Card className="p-4 md:p-5">
          <Note>{tr('Menghitung penggunaan… (Docker butuh beberapa detik untuk mengukur volume)', 'Measuring usage… (Docker needs a few seconds to measure volumes)')}</Note>
        </Card>
      ) : c.error ? (
        <Alert tone="crit">{tr('Gagal memuat', 'Failed to load')}: {c.error}</Alert>
      ) : (
        <div className="grid gap-4">
          <Card className="grid gap-3 p-4 md:p-5">
            <div className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
              <span className="text-3xl font-semibold leading-none tabular-nums">±{bytes(total)}</span>
              <span className="text-sm text-muted-foreground">{tr('bisa dikembalikan', 'reclaimable')}</span>
              <Button variant="ghost" size="sm" className="ml-auto" onClick={() => void load()}>
                {tr('Hitung ulang', 'Recount')}
              </Button>
            </div>
            <div className="flex flex-wrap gap-2 text-sm">
              {h ? <Badge variant="secondary">APT {bytes(h.apt_cache_bytes + h.autoremove_bytes)}</Badge> : null}
              {h ? <Badge variant="secondary">Journal {bytes(h.journal_bytes)}</Badge> : null}
              {d ? <Badge variant="secondary">Image {bytes(free.reduce((a, i) => a + i.size, 0))}</Badge> : null}
              {d ? <Badge variant="secondary">{tr('Volume yatim', 'Orphaned volumes')} {orphans.length}</Badge> : null}
            </div>
            <Note>{tr('Ukuran image dijumlah per image; layer yang dipakai bersama membuat yang benar-benar dibebaskan bisa lebih kecil.', 'Image sizes are summed per image; shared layers mean the space actually freed can be smaller.')}</Note>
          </Card>

          {c.host_error ? <Alert tone="warn">{tr('APT & journal tidak terbaca', 'APT & journal unreadable')}: {c.host_error}</Alert> : null}
          {h ? <AptCard h={h} reload={load} /> : null}
          {h ? <JournalCard bytesNow={h.journal_bytes} min={c.journal_min} max={c.journal_max} reload={load} /> : null}

          {c.docker_error ? <Alert tone="warn">{tr('Docker tidak terbaca', 'Docker unreadable')}: {c.docker_error}</Alert> : null}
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
      title={tr('APT (paket sistem)', 'APT (system packages)')}
      aside={<span className="text-sm tabular-nums text-muted-foreground">{bytes(sum)}</span>}
      sub={k.reboot ? <span className="text-sm font-medium text-warn">{tr('Kernel baru menunggu reboot', 'New kernel waiting for reboot')}</span> : undefined}
      open={sum > 50 * MIB || auto.length + rc.length > 0 || busy || k.reboot}
    >
      <FoldBody>
        {busy ? <Alert tone="warn">{tr('Pekerjaan apt sedang berjalan di latar. Halaman ini memperbarui sendiri.', 'An apt job is running in the background. This page refreshes itself.')}</Alert> : null}
        <KV
          rows={[
            [tr('Cache unduhan', 'Download cache'), bytes(h.apt_cache_bytes)],
            [tr('Tak terpakai', 'Unused'), auto.length ? tr(`${auto.length} paket · ±${bytes(h.autoremove_bytes)}`, `${auto.length} packages · ±${bytes(h.autoremove_bytes)}`) : tr('tidak ada', 'none')],
            [tr('Sisa config', 'Leftover config'), rc.length ? tr(`${rc.length} paket (sudah dihapus, config tertinggal)`, `${rc.length} packages (removed, config left behind)`) : tr('tidak ada', 'none')],
            [
              'Kernel',
              k.reboot ? (
                <span>
                  {tr('jalan', 'running')} <span className="font-mono">{k.running}</span>, {tr('terpasang', 'installed')} <span className="font-mono">{newest}</span> —{' '}
                  <a href="#reboot" className="underline">
                    reboot
                  </a>{' '}
                  {tr('untuk memakainya. Kernel lama baru bisa dibuang autoremove setelah reboot.', 'to use it. Old kernels can only be autoremoved after the reboot.')}
                </span>
              ) : (
                <span className="font-mono">{k.running}</span>
              ),
            ],
          ]}
        />
        {auto.length ? (
          <InlineFold label={tr(`Paket yang dibuang autoremove (${auto.length})`, `Packages autoremove will remove (${auto.length})`)}>
            <Pkgs names={auto} />
          </InlineFold>
        ) : null}
        {rc.length ? (
          <InlineFold label={tr(`Paket dengan sisa config (${rc.length})`, `Packages with leftover config (${rc.length})`)}>
            <Pkgs names={rc} />
          </InlineFold>
        ) : null}
        <BtnRow>
          <ActBtn
            root
            k="clean.apt-clean"
            label={tr(`Bersihkan cache (${bytes(h.apt_cache_bytes)})`, `Clean cache (${bytes(h.apt_cache_bytes)})`)}
            onClick={() =>
              void run(
                'apt-clean',
                tr('Bersihkan cache APT?', 'Clean the APT cache?'),
                tr('apt-get clean: berkas .deb yang sudah diunduh dibuang. Paket terpasang tidak tersentuh; apt mengunduh ulang kalau butuh.', 'apt-get clean: downloaded .deb files are removed. Installed packages are untouched; apt downloads again when needed.'),
                tr('Bersihkan cache', 'Clean cache'),
              )
            }
          />
          {auto.length ? (
            <ActBtn
              root
              k="clean.autoremove"
              label={tr(`Autoremove ${auto.length} paket`, `Autoremove ${auto.length} packages`)}
              onClick={() =>
                void run(
                  'autoremove',
                  tr(`Buang ${auto.length} paket tak terpakai?`, `Remove ${auto.length} unused packages?`),
                  tr(`apt-get autoremove --purge: ${auto.slice(0, 6).join(', ')}${auto.length > 6 ? ', …' : ''}. Paket ini dulu ikut terpasang sebagai dependensi dan sekarang tidak dibutuhkan apa pun. Daftarnya dihitung ulang apt saat dijalankan.`, `apt-get autoremove --purge: ${auto.slice(0, 6).join(', ')}${auto.length > 6 ? ', …' : ''}. These were installed as dependencies and nothing needs them now. apt recomputes the list when it runs.`),
                  tr('Jalankan autoremove', 'Run autoremove'),
                )
              }
            />
          ) : null}
          {rc.length ? (
            <ActBtn
              root
              k="clean.purge"
              label={tr(`Buang sisa config (${rc.length})`, `Purge leftover config (${rc.length})`)}
              onClick={() =>
                void run(
                  'purge',
                  tr('Buang sisa config paket?', 'Purge leftover package config?'),
                  tr(`dpkg --purge untuk ${rc.length} paket yang sudah dihapus: ${rc.slice(0, 6).join(', ')}${rc.length > 6 ? ', …' : ''}. Berkas config-nya di /etc ikut hilang — kalau paketnya dipasang lagi, ia mulai dari config bawaan.`, `dpkg --purge for ${rc.length} removed packages: ${rc.slice(0, 6).join(', ')}${rc.length > 6 ? ', …' : ''}. Their config files in /etc go too — if a package is installed again it starts from the default config.`),
                  tr('Buang sisa config', 'Purge leftover config'),
                )
              }
            />
          ) : null}
        </BtnRow>
        {h.apt_log?.length ? (
          <InlineFold label={tr('Log pekerjaan apt terakhir', 'Last apt job log')}>
            <pre className="overflow-x-auto rounded-md bg-muted/50 p-3 text-xs">{h.apt_log.join('\n')}</pre>
          </InlineFold>
        ) : null}
        {h.errors?.length ? <Note>{tr('Sebagian tidak terbaca', 'Partly unreadable')}: {h.errors.join('; ')}</Note> : null}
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
    if (!(v >= min && v <= max)) return note(false, 'clean.journal', tr(`Target antara ${bytes(min)} dan ${bytes(max)}.`, `Target between ${bytes(min)} and ${bytes(max)}.`))
    if (v >= bytesNow) return note(false, 'clean.journal', tr(`Journal sekarang ${bytes(bytesNow)} — sudah di bawah target itu.`, `Journal is ${bytes(bytesNow)} now — already below that target.`))
    await act(
      'clean.journal',
      'api/v1/cleaner/host/journal',
      { bytes: v },
      {
        title: tr(`Pangkas journal ke ${bytes(v)}?`, `Trim the journal to ${bytes(v)}?`),
        text: tr(`journalctl --vacuum-size: log tertua dibuang sampai sisa ±${bytes(v)} (sekarang ${bytes(bytesNow)}). Log yang dibuang tidak bisa dibaca lagi — termasuk log audit issboard-helper dari periode itu.`, `journalctl --vacuum-size: the oldest logs are removed until ±${bytes(v)} remains (now ${bytes(bytesNow)}). Removed logs cannot be read again — including issboard-helper audit logs from that period.`),
        okLabel: tr('Pangkas journal', 'Trim journal'),
        danger: true,
      },
    )
    await reload()
  }
  return (
    <Fold
      title={tr('Log journal', 'Journal logs')}
      aside={<span className="text-sm tabular-nums text-muted-foreground">{bytes(bytesNow)}</span>}
      open={bytesNow > 500 * MIB}
    >
      <FoldBody>
        <Note>
          {tr('systemd membatasi journal sendiri (bawaan 10% disk, maks 4 GiB). Memangkas di sini sekali jalan; batas permanen diatur SystemMaxUse di', 'systemd caps the journal itself (default 10% of disk, max 4 GiB). Trimming here is one-off; the permanent cap is SystemMaxUse in')}
          /etc/systemd/journald.conf.
        </Note>
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            void submit()
          }}
        >
          <Field label={tr('Sisakan (MiB)', 'Keep (MiB)')} htmlFor="jr-mib">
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
            {tr('Pangkas', 'Trim')}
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
        title: tr(`Hapus ${picked.length} image?`, `Delete ${picked.length} images?`),
        text: tr(`${names.slice(0, 8).join(', ')}${names.length > 8 ? ', …' : ''} (±${bytes(pickedSize)}). Image rollback yang dihapus tidak bisa dipakai untuk kembali ke versi itu tanpa build ulang.`, `${names.slice(0, 8).join(', ')}${names.length > 8 ? ', …' : ''} (±${bytes(pickedSize)}). A deleted rollback image cannot be used to go back to that version without rebuilding.`),
        okLabel: tr(`Hapus ${picked.length} image`, `Delete ${picked.length} images`),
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
    <Fold title={tr('Image Docker', 'Docker images')} aside={<span className="text-sm tabular-nums text-muted-foreground">{bytes(free)}</span>} open={free > 500 * MIB}>
      <FoldBody>
        {rollback.length ? (
          <div className="grid gap-1">
            <h3 className="text-sm font-semibold">{tr('Rollback lama', 'Old rollbacks')} ({rollback.length})</h3>
            <Note>{tr('Build lokal yang tidak dipakai container mana pun. Simpan satu versi sebelumnya untuk jalan pulang.', 'Local builds no container uses. Keep one previous version as a way back.')}</Note>
            {list(rollback)}
          </div>
        ) : null}
        {other.length ? (
          <div className="grid gap-1">
            <h3 className="text-sm font-semibold">{tr('Tidak dipakai', 'Unused')} ({other.length})</h3>
            {list(other)}
          </div>
        ) : null}
        {!rollback.length && !other.length ? <Note>{tr('Tidak ada image bertag yang menganggur.', 'No idle tagged images.')}</Note> : null}
        <BtnRow>
          <ActBtn
            k="clean.images"
            danger
            label={picked.length ? tr(`Hapus ${picked.length} image (±${bytes(pickedSize)})`, `Delete ${picked.length} images (±${bytes(pickedSize)})`) : tr('Pilih image dulu', 'Select images first')}
            onClick={() => (picked.length ? void remove() : note(false, 'clean.images', tr('Centang image yang mau dihapus dulu.', 'Tick the images to delete first.')))}
          />
          {dangling.length ? (
            <ActBtn
              k="clean.prune.images"
              label={tr(`Buang ${dangling.length} dangling (${bytes(dangling.reduce((a, i) => a + i.size, 0))})`, `Remove ${dangling.length} dangling (${bytes(dangling.reduce((a, i) => a + i.size, 0))})`)}
              onClick={async () => {
                await act(
                  'clean.prune.images',
                  'api/v1/cleaner/prune/images',
                  {},
                  {
                    title: tr('Buang image dangling?', 'Remove dangling images?'),
                    text: tr('Image tanpa tag sisa build/pull lama yang tidak dipakai container. Tidak ada yang merujuknya lagi.', 'Untagged leftovers of old builds/pulls that no container uses. Nothing refers to them anymore.'),
                    okLabel: tr('Buang dangling', 'Remove dangling'),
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
                <Lock className="size-3.5" aria-hidden /> {tr('Terkunci', 'Locked')} ({locked.length})
              </span>
            }
          >
            <Note>
              {tr('Dipakai skrip host (backup, dump) walau tidak ada container-nya. Pola:', 'Used by host scripts (backup, dump) even without a container. Patterns:')} <span className="font-mono">{keep.join(', ') || '—'}</span> —
              {tr('diubah di Pengaturan.', 'change them in Settings.')}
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
          <InlineFold label={tr(`Dipakai container (${used.length}) — tidak ditawarkan`, `Used by containers (${used.length}) — not offered`)}>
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
  return d < 1 ? tr('hari ini', 'today') : tr(`${d} hari`, `${d} days`)
}

/* ---------- volume yatim ----------
   Satu-satu dengan mengetik nama: volume bisa berisi data yang tidak ada di
   tempat lain, dan "yatim" hanya berarti tidak ada container yang merujuk. */
type Vol = NonNullable<NonNullable<Cleaner['docker']>['volumes']>[number]

function VolumesCard({ vols, reload }: { vols: Vol[]; reload: Reload }) {
  const { act } = useAdmin()
  return (
    <Fold
      title={tr('Volume Docker yatim', 'Orphaned Docker volumes')}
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
                      {v.size >= 0 ? bytes(v.size) : tr('ukuran tak diketahui', 'size unknown')}
                      {v.anonymous ? ' · anonim' : ''}
                      {v.created ? tr(' · dibuat ', ' · created ') + v.created.slice(0, 10) : ''}
                    </span>
                  </span>
                  <ActBtn
                    k={'clean.vol.' + v.name}
                    danger
                    label={tr('Hapus', 'Delete')}
                    onClick={async () => {
                      await act(
                        'clean.vol.' + v.name,
                        'api/v1/cleaner/volume',
                        { name: v.name },
                        {
                          title: tr('Hapus volume?', 'Delete volume?'),
                          text: tr(`Volume ${short}${v.anonymous ? '…' : ''} (${v.size >= 0 ? bytes(v.size) : '?'}) tidak dirujuk container mana pun, tapi isinya bisa saja data yang tidak ada di tempat lain. Tidak bisa dibatalkan.`, `Volume ${short}${v.anonymous ? '…' : ''} (${v.size >= 0 ? bytes(v.size) : '?'}) is not referenced by any container, but it may hold data that exists nowhere else. This cannot be undone.`),
                          typeName: short,
                          okLabel: tr('Hapus volume', 'Delete volume'),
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
          <Note>{tr('Tidak ada volume yatim.', 'No orphaned volumes.')}</Note>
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
      title={tr('Build cache & container berhenti', 'Build cache & stopped containers')}
      aside={<span className="text-sm tabular-nums text-muted-foreground">{bytes(d.build_reclaim)}</span>}
      open={d.build_reclaim > 500 * MIB || stopped.length > 0}
    >
      <FoldBody>
        <KV
          rows={[
            ['Build cache', d.build_cache ? tr(`${bytes(d.build_cache)} (${bytes(d.build_reclaim)} tidak sedang dipakai)`, `${bytes(d.build_cache)} (${bytes(d.build_reclaim)} not in use)`) : tr('kosong', 'empty')],
            [tr('Container berhenti', 'Stopped containers'), stopped.length ? `${stopped.length}` : tr('tidak ada', 'none')],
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
            label={tr('Bersihkan build cache', 'Clean build cache')}
            onClick={() =>
              void prune(
                'build',
                tr('Bersihkan build cache?', 'Clean the build cache?'),
                tr('Cache layer build yang tidak dipakai dibuang. Build berikutnya lebih lama sekali karena mulai dari awal.', 'Unused build layer cache is removed. The next build takes longer once because it starts from scratch.'),
                'Bersihkan',
              )
            }
          />
          {stopped.length ? (
            <ActBtn
              k="clean.prune.containers"
              danger
              label={tr(`Hapus ${stopped.length} container berhenti`, `Delete ${stopped.length} stopped containers`)}
              onClick={() =>
                void prune(
                  'containers',
                  tr(`Hapus ${stopped.length} container berhenti?`, `Delete ${stopped.length} stopped containers?`),
                  tr(`${stopped.map((s) => s.name).join(', ')}. Container compose dibuat ulang saat stack-nya dinaikkan lagi; container yang dibuat tangan (docker run) hilang beserta lapisan tulisnya. Volume tidak ikut terhapus.`, `${stopped.map((s) => s.name).join(', ')}. Compose containers are recreated when their stack is brought up again; hand-made containers (docker run) are gone along with their writable layer. Volumes are not deleted.`),
                  tr('Hapus container', 'Delete containers'),
                )
              }
            />
          ) : null}
        </BtnRow>
        <Note>{tr('Image yang dipakai container berhenti baru muncul di daftar image setelah container-nya dihapus.', 'Images used by stopped containers only show in the image list after those containers are deleted.')}</Note>
      </FoldBody>
    </Fold>
  )
}
