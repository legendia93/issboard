import { useRef, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Check, Field, Input } from '@/components/ui/form'
import { StatusDot } from '@/components/StatusDot'
import { bytes, cn, pct, relTime, relWhen } from '@/lib/format'
import { useAdmin } from './ctx'
import { ActBtn, BtnRow, KV, Note, SectionHead, SubmitBtn } from './ui'
import { tr } from '@/lib/i18n'

const GIB = 1024 ** 3

/* ---------- ARC ---------- */
export function SecArc() {
  const { manage, act, note, guard } = useAdmin()
  const a = manage?.arc
  const [gib, setGib] = useState('')
  const [persist, setPersist] = useState(true)

  if (!a || !a.present) {
    return (
      <>
        <SectionHead title={tr('Memori ARC', 'ARC memory')} />
        <Card className="p-4 md:p-5">
          <Note>{manage ? tr('ZFS tidak termuat di host ini.', 'ZFS is not loaded on this host.') : tr('Memuat…', 'Loading…')}</Note>
        </Card>
      </>
    )
  }
  const persisted = a.persisted || []
  // Berkas milik orang lain sudah mengatur nilai permanen: issboard tidak
  // menyuntingnya, jadi pilihan "permanen" dimatikan di depan dan jalan
  // keluarnya ditulis — daripada membiarkan orang menekan lalu ditolak.
  const asing = persisted.find((p) => !p.ours)
  const value = gib || ((a.param || a.c_max) / GIB).toFixed(1)

  const submit = (reset: boolean) => {
    if (!guard('arc', true)) return
    const per = persist && !asing
    const v = reset ? 0 : Math.round(parseFloat(value) * GIB)
    if (!reset && !(v > 0)) return note(false, 'arc', tr('Isi batas ARC dalam GiB, misalnya 4.', 'Enter the ARC limit in GiB, e.g. 4.'))
    const kata = reset ? tr('kembali ke bawaan ZFS', 'back to the ZFS default') : tr(`batas ARC jadi ${bytes(v)}`, `ARC limit to ${bytes(v)}`)
    void act('arc', 'api/v1/arc', { max_bytes: v, persist: per }, {
      title: tr('Ubah batas ARC?', 'Change the ARC limit?'),
      text:
        tr(`Atur ${kata}. Terpakai sekarang ${bytes(a.size_bytes)}. `, `Set ${kata}. Currently used ${bytes(a.size_bytes)}. `) +
        (v && v < a.size_bytes ? tr('ARC akan menyusut bertahap, dan bacaan dari disk bertambah. ', 'The ARC will shrink gradually, and disk reads will increase. ') : '') +
        (per
          ? tr('Nilai juga ditulis ke /etc/modprobe.d supaya berlaku setelah reboot. Kalau root filesystem ada di ZFS, perlu `update-initramfs -u` juga.', 'The value is also written to /etc/modprobe.d so it survives a reboot. If the root filesystem is on ZFS, `update-initramfs -u` is needed too.')
          : tr('Hanya berlaku sampai reboot.', 'Only until the next reboot.')),
      okLabel: reset ? tr('Kembalikan ke bawaan', 'Reset to default') : tr('Terapkan batas', 'Apply limit'),
    })
  }

  return (
    <>
      <SectionHead title={tr('Memori ARC', 'ARC memory')}>
        {tr('Cache baca ZFS di RAM. Batas yang lebih kecil memberi ruang ke container; bacaan dari disk bertambah.', 'ZFS read cache in RAM. A smaller limit leaves room for containers; disk reads increase.')}
      </SectionHead>
      <div className="grid gap-4 lg:grid-cols-2 lg:items-start">
        <Card className="grid gap-4 p-4 md:p-5">
          <div className="flex items-baseline gap-2">
            <span className="text-4xl font-semibold leading-none tabular-nums">{bytes(a.size_bytes)}</span>
            <span className="text-sm text-muted-foreground">{tr('terpakai dari batas', 'used of limit')} {bytes(a.c_max)}</span>
          </div>
          <div className="h-2 overflow-hidden rounded-full bg-muted">
            <div className="h-full rounded-full bg-[var(--p-sky-fill)]" style={{ width: `${Math.min(100, pct(a.size_bytes, a.c_max))}%` }} />
          </div>
          <KV
            rows={[
              ['Parameter', a.param ? bytes(a.param) : tr('0 (bawaan ZFS)', '0 (ZFS default)')],
              [
                tr('Setelah reboot', 'After reboot'),
                persisted.length ? persisted.map((p) => `${bytes(p.value)} — ${p.file}`).join(' · ') : tr('bawaan ZFS (tidak diatur di modprobe.d)', 'ZFS default (not set in modprobe.d)'),
              ],
              [tr('Rentang', 'Range'), `${bytes(a.lower)} – ${bytes(a.upper)}`],
              ['RAM', bytes(a.mem_total)],
            ]}
          />
          {/* ZFS diam-diam mengabaikan nilai di luar batasnya: bedanya ditulis, bukan ditebak. */}
          {a.param && a.param !== a.c_max ? (
            <Alert tone="warn">
              {tr(`zfs_arc_max ${bytes(a.param)} tapi batas yang berlaku ${bytes(a.c_max)} — ZFS tidak memakai nilai itu.`, `zfs_arc_max ${bytes(a.param)} but the effective limit is ${bytes(a.c_max)} — ZFS is not using that value.`)}
            </Alert>
          ) : null}
          {persisted.length > 1 ? (
            <Alert tone="warn">{tr('zfs_arc_max diatur di lebih dari satu berkas; yang terakhir menurut abjad yang menang.', 'zfs_arc_max is set in more than one file; the last one alphabetically wins.')}</Alert>
          ) : null}
        </Card>

        <Card className="p-4 md:p-5">
          <form
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault()
              submit(false)
            }}
          >
            <h2 className="text-base font-semibold">{tr('Ubah batas', 'Change limit')}</h2>
            <Field label={tr('Batas maksimum (GiB)', 'Maximum limit (GiB)')} htmlFor="arc-gib" help={tr(`Antara ${(a.lower / GIB).toFixed(1)} dan ${(a.upper / GIB).toFixed(1)} GiB.`, `Between ${(a.lower / GIB).toFixed(1)} and ${(a.upper / GIB).toFixed(1)} GiB.`)}>
              <Input
                id="arc-gib"
                type="number"
                step="0.5"
                inputMode="decimal"
                min={(a.lower / GIB).toFixed(1)}
                max={(a.upper / GIB).toFixed(1)}
                value={value}
                onChange={(e) => setGib(e.target.value)}
              />
            </Field>
            <Check
              label={tr('Simpan permanen (berlaku setelah reboot)', 'Save permanently (survives reboot)')}
              checked={persist && !asing}
              disabled={!!asing}
              onChange={(e) => setPersist(e.target.checked)}
            />
            {asing ? (
              <Note>
                {tr(
                  `Nilai permanen sudah diatur di ${asing.file}, berkas yang tidak ditulis issboard. Perubahan dari sini hanya berlaku sampai reboot. Untuk mengubahnya permanen, sunting berkas itu di host, atau hapus baris zfs_arc_max di sana supaya issboard boleh mengelolanya.`,
                  `A permanent value is already set in ${asing.file}, a file issboard does not write. Changes from here only last until reboot. To change it permanently, edit that file on the host, or remove its zfs_arc_max line so issboard may manage it.`,
                )}
              </Note>
            ) : null}
            <BtnRow>
              <SubmitBtn label={tr('Terapkan batas', 'Apply limit')} k="arc" />
              <Button variant="outline" onClick={() => submit(true)}>
                {tr('Kembalikan ke bawaan', 'Reset to default')}
              </Button>
            </BtnRow>
          </form>
        </Card>
      </div>
    </>
  )
}

/* ---------- sanoid ----------
   Potongan config ditawarkan untuk dataset yang oleh server dinilai tidak
   tercakup (temuan snap.uncovered.*): keputusannya tetap dari internal/health. */
export function SecSanoid() {
  const { status, manage, act } = useAdmin()
  const pol = status?.snap_policy || {}
  const timer = (manage?.schedule?.timers || []).find((t) => t.unit.startsWith('sanoid'))
  const uncovered = (status?.findings || []).filter((f) => (f.key || '').startsWith('snap.uncovered.')).map((f) => f.subject || '')
  const tpl = pol.templates?.[0] || 'ISI_TEMPLATE'
  const snippet = uncovered.map((n) => `[${n}]\n\tuse_template = ${tpl}\n`).join('\n')

  return (
    <>
      <SectionHead title="Sanoid">{tr('issboard membaca sanoid.conf tapi tidak pernah menulisnya — berkas itu milik sanoid.', 'issboard reads sanoid.conf but never writes it — that file belongs to sanoid.')}</SectionHead>
      <div className="grid gap-4">
        <Card className="grid gap-4 p-4 md:p-5">
          <KV
            rows={[
              [tr('Berkas', 'File'), pol.present ? pol.source : tr('tidak ada — perbandingan cakupan mati', 'missing — coverage comparison is off')],
              ['Template', pol.templates?.length ? pol.templates.join(', ') : '—'],
              [
                'Timer',
                timer
                  ? tr(`${timer.unit}: terakhir ${timer.last ? relTime(timer.last) : 'belum pernah'} · berikut ${timer.next ? relWhen(timer.next) : '—'}`, `${timer.unit}: last ${timer.last ? relTime(timer.last) : 'never'} · next ${timer.next ? relWhen(timer.next) : '—'}`)
                  : tr('sanoid.timer tidak terlihat', 'sanoid.timer not found'),
              ],
            ]}
          />
          <div>
            <ActBtn
              root
              label={tr('Jalankan sanoid sekarang', 'Run sanoid now')}
              k="sanoid.run"
              onClick={() =>
                act('sanoid.run', 'api/v1/sanoid/run', null, {
                  title: tr('Jalankan sanoid sekarang?', 'Run sanoid now?'),
                  text: tr('Menyalakan sanoid.service sekarang — persis yang dijalankan timernya: membuat snapshot yang jatuh tempo dan memangkas yang kedaluwarsa menurut sanoid.conf.', 'Starts sanoid.service now — exactly what its timer runs: takes due snapshots and prunes expired ones according to sanoid.conf.'),
                  okLabel: tr('Jalankan sanoid', 'Run sanoid'),
                })
              }
            />
          </div>
        </Card>
        {pol.present && uncovered.length ? (
          <Card className="grid gap-3 p-4 md:p-5">
            <h2 className="text-base font-semibold">{tr('Tidak tercakup', 'Not covered')} ({uncovered.length})</h2>
            <Note>
              {tr(
                `Tempel ke ${pol.source}, ganti template kalau perlu, lalu jalankan sanoid. Kalau memang tidak perlu snapshot, daftarkan di snapshot_exempt (bagian Pengaturan).`,
                `Paste into ${pol.source}, change the template if needed, then run sanoid. If it really needs no snapshots, list it in snapshot_exempt (Settings section).`,
              )}
            </Note>
            <Snippet text={snippet} />
          </Card>
        ) : pol.present ? (
          <Note>{tr('Semua dataset yang berisi tercakup kebijakan.', 'All datasets with data are covered by a policy.')}</Note>
        ) : null}
      </div>
    </>
  )
}

function Snippet({ text }: { text: string }) {
  const [label, setLabel] = useState(tr('Salin', 'Copy'))
  const ref = useRef<HTMLPreElement>(null)
  // Clipboard API hanya ada di secure context; tailnet melayani HTTP polos.
  // Cadangannya: pilih teksnya supaya cukup satu ketuk "salin" dari sistem.
  const copy = () => {
    const done = () => {
      setLabel(tr('Tersalin', 'Copied'))
      window.setTimeout(() => setLabel(tr('Salin', 'Copy')), 1500)
    }
    const select = () => {
      if (!ref.current) return
      const r = document.createRange()
      r.selectNodeContents(ref.current)
      const s = window.getSelection()
      s?.removeAllRanges()
      s?.addRange(r)
      setLabel(tr('Teks terpilih — salin manual', 'Text selected — copy it manually'))
    }
    if (navigator.clipboard && window.isSecureContext) navigator.clipboard.writeText(text).then(done, select)
    else select()
  }
  return (
    <>
      <pre ref={ref} className="overflow-x-auto rounded-lg bg-muted p-4 font-mono text-sm">
        {text}
      </pre>
      <div>
        <Button variant="outline" size="sm" onClick={copy}>
          {label}
        </Button>
      </div>
    </>
  )
}

/* ---------- jadwal ---------- */
export function SecSchedule() {
  const { manage } = useAdmin()
  const head = (
    <SectionHead title={tr('Jadwal otomatis', 'Schedules')}>
      {tr(
        'Timer systemd, cron, dan smartd yang menyangkut penyimpanan — dijejerkan, karena Debian menjadwalkan scrub lewat cron, bukan timer.',
        'Storage-related systemd timers, cron and smartd side by side, because Debian schedules scrubs via cron, not timers.',
      )}
    </SectionHead>
  )
  if (!manage || manage.error) {
    return (
      <>
        {head}
        <Card className="p-4 md:p-5">
          <Note>{manage ? tr(`Gagal memuat: ${manage.error}`, `Failed to load: ${manage.error}`) : tr('Memuat…', 'Loading…')}</Note>
        </Card>
      </>
    )
  }
  const s = manage.schedule || {}
  const timers = s.timers || []
  const cron = s.cron || []
  return (
    <>
      {head}
      <div className="grid gap-4">
        {(s.notes || []).map((n) => (
          <Alert key={n} tone="warn">
            {n}
          </Alert>
        ))}
        {(s.errors || []).map((e) => (
          <Note key={e}>{e}</Note>
        ))}
        <Card className="p-4 md:p-5">
          <h2 className="mb-3 text-base font-semibold">{tr('Timer systemd', 'systemd timers')}</h2>
          {!timers.length ? (
            <Note>{tr('Tidak ada timer terkait penyimpanan.', 'No storage-related timers.')}</Note>
          ) : (
            <ul className="divide-y rounded-lg border">
              {timers.map((t) => (
                <li key={t.unit} className="grid gap-1 px-4 py-3 sm:grid-cols-[minmax(0,1fr)_9rem_9rem] sm:items-center">
                  <span className="break-all font-mono text-sm">{t.unit}</span>
                  <span className="text-sm text-muted-foreground">{tr('Berikut', 'Next')}: {t.next ? relWhen(t.next) : '—'}</span>
                  <span className="text-sm text-muted-foreground">{tr('Terakhir', 'Last')}: {t.last ? relTime(t.last) : tr('belum pernah', 'never')}</span>
                </li>
              ))}
            </ul>
          )}
          {s.other_timers ? <p className="mt-3 text-sm text-muted-foreground">+ {s.other_timers} {tr('timer lain yang tidak menyangkut penyimpanan.', 'other timers unrelated to storage.')}</p> : null}
        </Card>
        <Card className="p-4 md:p-5">
          <h2 className="mb-3 text-base font-semibold">Cron</h2>
          {!cron.length ? (
            <Note>{tr('Tidak ada baris cron terkait ZFS/SMART.', 'No ZFS/SMART cron lines.')}</Note>
          ) : (
            <ul className="divide-y rounded-lg border">
              {cron.map((c, i) => (
                <li key={i} className={cn('grid gap-1 px-4 py-3', c.inactive && 'opacity-70')}>
                  <p className="flex flex-wrap items-center gap-2 font-mono text-sm font-medium">
                    {c.schedule}
                    {c.inactive ? <Badge>{tr('tidak aktif', 'inactive')}</Badge> : null}
                  </p>
                  <p className="break-all font-mono text-sm text-muted-foreground">{c.command}</p>
                  <p className="text-xs text-muted-foreground">
                    {c.file}
                    {c.user ? ` · ${c.user}` : ''}
                    {c.inactive ? ` · ${c.inactive}` : ''}
                  </p>
                </li>
              ))}
            </ul>
          )}
        </Card>
        <Card className="p-4 md:p-5">
          <h2 className="mb-3 text-base font-semibold">smartd</h2>
          {!s.smartd ? (
            <Note>{tr('smartd.conf tidak ditemukan.', 'smartd.conf not found.')}</Note>
          ) : (
            <div className="grid gap-2">
              <Note>
                {s.smartd.file}
                {s.smartd.self_tests ? tr(' — menjadwalkan self-test sendiri (-s)', ' — schedules its own self-tests (-s)') : ''}
              </Note>
              {(s.smartd.lines || []).map((l) => (
                <p key={l} className="break-all font-mono text-sm text-muted-foreground">
                  {l}
                </p>
              ))}
            </div>
          )}
        </Card>
      </div>
    </>
  )
}

/* ---------- riwayat aksi ---------- */
export function SecHistory() {
  const { history } = useAdmin()
  return (
    <>
      <SectionHead title={tr('Riwayat aksi', 'Action history')}>
        {tr('Hanya sesi browser ini. Catatan lengkap ada di journal host:', 'This browser session only. The full record is in the host journal:')} <code>journalctl -u issboard -u 'issboard-helper@*' | grep audit</code>
      </SectionHead>
      <Card>
        {!history.length ? (
          <p className="p-4 md:p-5 text-sm text-muted-foreground">{tr('Belum ada aksi di sesi ini.', 'No actions in this session yet.')}</p>
        ) : (
          <ul className="divide-y">
            {history.map((h, i) => (
              <li key={i} className="grid gap-1 px-4 md:px-5 py-3 sm:grid-cols-[minmax(0,14rem)_minmax(0,1fr)_auto] sm:items-center sm:gap-4">
                <span className="flex items-center gap-2 font-mono text-sm font-medium">
                  <StatusDot level={h.ok ? 'ok' : 'crit'} />
                  <span className="truncate">{h.key}</span>
                </span>
                <span className="break-words font-mono text-sm text-muted-foreground">{h.text}</span>
                <span className="text-xs text-muted-foreground">{h.at.toLocaleTimeString(tr('id-ID', 'en-GB'))}</span>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </>
  )
}
