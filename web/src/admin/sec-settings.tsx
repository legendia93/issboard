import { useCallback, useEffect, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Check, Field, Input, Select, Textarea } from '@/components/ui/form'
import { getJSON } from '@/lib/api'
import type { Settings } from '@/lib/types'
import { useAdmin } from './ctx'
import { BtnRow, SectionHead, SubmitBtn } from './ui'
import { tr } from '@/lib/i18n'

const SECRET = ['ISSBOARD_TELEGRAM_TOKEN', 'ISSBOARD_NTFY_TOPIC', 'ISSBOARD_NTFY_TOKEN'] as const
const PLAIN = ['ISSBOARD_TELEGRAM_CHAT_ID', 'ISSBOARD_NTFY_URL'] as const
const SELECTS = ['notify_min_level', 'notify_backup', 'alert_repeat', 'idle_timeout', 'snap_keep_days'] as const

const OPTIONS: Record<(typeof SELECTS)[number], [string, string][]> = {
  notify_min_level: [
    ['warn', tr('Semua temuan (perhatian + kritis)', 'All findings (warning + critical)')],
    ['crit', tr('Hanya yang kritis', 'Critical only')],
  ],
  notify_backup: [
    ['on', tr('Kirim: malam yang lolos + uji pulih', 'Send: successful nights + restore tests')],
    ['off', tr('Jangan kirim (kegagalan tetap dikabari)', "Don't send (failures are still reported)")],
  ],
  alert_repeat: [
    ['1h0m0s', tr('1 jam', '1 hour')],
    ['6h0m0s', tr('6 jam', '6 hours')],
    ['12h0m0s', tr('12 jam', '12 hours')],
    ['24h0m0s', tr('24 jam', '24 hours')],
    ['48h0m0s', tr('2 hari', '2 days')],
    ['168h0m0s', tr('7 hari', '7 days')],
  ],
  snap_keep_days: [
    ['7', tr('7 hari', '7 days')],
    ['14', tr('14 hari', '14 days')],
    ['30', tr('30 hari', '30 days')],
    ['90', tr('90 hari', '90 days')],
    ['0', tr('Jangan pernah (hapus sendiri)', 'Never (delete them yourself)')],
  ],
  idle_timeout: [
    ['1m0s', tr('1 menit', '1 minute')],
    ['5m0s', tr('5 menit', '5 minutes')],
    ['15m0s', tr('15 menit', '15 minutes')],
    ['30m0s', tr('30 menit', '30 minutes')],
    ['1h0m0s', tr('1 jam', '1 hour')],
  ],
}

const LABELS: Record<string, string> = {
  notify_min_level: tr('Kirim notifikasi untuk', 'Send notifications for'),
  notify_backup: tr('Kabar backup harian', 'Daily backup report'),
  alert_repeat: tr('Ingatkan lagi temuan yang masih ada setiap', 'Remind about open findings every'),
  idle_timeout: tr('Dashboard berhenti sendiri setelah menganggur', 'Dashboard stops itself after idling'),
  snap_keep_days: tr(
    'Snapshot buatan issboard (issboard_…, pra-konversi, pra-pembaruan) dihapus setelah',
    'Snapshots made by issboard (issboard_…, pre-conversion, pre-update) are deleted after',
  ),
  snapshot_exempt: tr('Dataset yang tidak perlu snapshot', 'Datasets that need no snapshots'),
  pools: tr('Pool yang ditampilkan', 'Pools shown'),
  clean_keep: tr('Image Docker yang tidak boleh dibersihkan', 'Docker images never offered for cleaning'),
}

/* Diambil saat bagian ini dibuka dan sesudah menyimpan, BUKAN tiap 15 detik:
   form diisi dari jawabannya. Nilai rahasia tidak pernah datang dari server —
   hanya petunjuk empat karakter terakhir — jadi kolomnya selalu kosong. */
export function SecSettings() {
  const [s, setS] = useState<Settings | null>(null)
  const load = useCallback(async () => {
    try {
      setS(await getJSON<Settings>('api/v1/settings'))
    } catch (e) {
      setS({ error: (e as Error).message })
    }
  }, [])
  useEffect(() => {
    void load()
  }, [load])

  return (
    <>
      <SectionHead title={tr('Pengaturan', 'Settings')}>
        {tr(
          'Kredensial notifikasi disimpan di /etc/issboard/agent.env (0600, root) dan tidak pernah dikirim balik ke browser — yang terlihat hanya empat karakter terakhirnya. Pengaturan aplikasi ditulis ke /etc/issboard/settings.conf, yang menimpa /etc/issboard.yaml tanpa menyuntingnya.',
          'Notification credentials are stored in /etc/issboard/agent.env (0600, root) and never sent back to the browser — only their last four characters are shown. App settings are written to /etc/issboard/settings.conf, which overrides /etc/issboard.yaml without editing it.',
        )}
      </SectionHead>
      {s?.error ? <Alert tone="crit" className="mb-4">{tr('Pengaturan gagal dimuat', 'Failed to load settings')}: {s.error}</Alert> : null}
      {s?.notify_error ? <Alert tone="warn" className="mb-4">{tr('Kredensial notifikasi tidak terbaca', 'Notification credentials unreadable')}: {s.notify_error}</Alert> : null}
      {!s ? (
        <p className="text-sm text-muted-foreground">{tr('Memuat…', 'Loading…')}</p>
      ) : s.error ? null : (
        // key: isi ulang form dari nol tiap kali data baru dimuat.
        <div className="grid gap-4 xl:grid-cols-2 xl:items-start">
          <NotifyForm key={'n' + JSON.stringify(s.notify)} s={s} reload={load} />
          <AppForm key={'a' + JSON.stringify(s.app)} s={s} reload={load} />
        </div>
      )}
    </>
  )
}

function NotifyForm({ s, reload }: { s: Settings; reload: () => Promise<void> }) {
  const { act, note, guard } = useAdmin()
  const n = s.notify || {}
  const [vals, setVals] = useState<Record<string, string>>(() =>
    Object.fromEntries([...SECRET.map((k) => [k, '']), ...PLAIN.map((k) => [k, n[k]?.value || ''])]),
  )
  const [del, setDel] = useState<Record<string, boolean>>({})
  const set = (k: string, v: string) => setVals((x) => ({ ...x, [k]: v }))
  const tg = !!(n.ISSBOARD_TELEGRAM_TOKEN?.set && n.ISSBOARD_TELEGRAM_CHAT_ID?.set)
  const nt = !!n.ISSBOARD_NTFY_TOPIC?.set

  const secretField = (k: (typeof SECRET)[number], label: string, delLabel: string) => (
    <div className="grid gap-2">
      <Field label={label} htmlFor={'nf-' + k} help={n[k]?.set ? tr(`Terisi (${n[k]?.hint}). Kosongkan kalau tidak ingin mengubah.`, `Set (${n[k]?.hint}). Leave empty to keep it.`) : tr('Belum diisi.', 'Not set.')}>
        <Input
          id={'nf-' + k}
          type="password"
          autoComplete="new-password"
          spellCheck={false}
          value={vals[k]}
          disabled={!!del[k]}
          onChange={(e) => set(k, e.target.value)}
        />
      </Field>
      {n[k]?.set ? <Check label={delLabel} checked={!!del[k]} onChange={(e) => setDel((d) => ({ ...d, [k]: e.target.checked }))} /> : null}
    </div>
  )

  const submit = async () => {
    if (!guard('settings.notify', true)) return
    const values: Record<string, string> = {}
    for (const k of SECRET) {
      if (del[k]) values[k] = ''
      else if (vals[k].trim()) values[k] = vals[k].trim()
    }
    for (const k of PLAIN) if (vals[k].trim() !== (n[k]?.value || '')) values[k] = vals[k].trim()
    const keys = Object.keys(values)
    if (!keys.length) return note(false, 'settings.notify', tr('Belum ada yang diubah.', 'Nothing changed yet.'))
    const label = (k: string) => k.replace('ISSBOARD_', '').toLowerCase().replace(/_/g, ' ')
    const ok = await act('settings.notify', 'api/v1/settings/notify', { values }, {
      title: tr('Simpan pengaturan notifikasi?', 'Save notification settings?'),
      text:
        tr('Yang berubah: ', 'Changed: ') +
        keys.map((k) => label(k) + (values[k] === '' ? tr(' (dihapus)', ' (removed)') : '')).join(', ') +
        tr('. Ditulis ke /etc/issboard/agent.env dan berlaku di putaran agent berikutnya. Temuan yang sudah pernah dikabari tidak dikirim ulang ke kanal baru — pakai "Kirim pesan uji" untuk memastikan kanalnya bekerja.', '. Written to /etc/issboard/agent.env and applied on the next agent run. Findings already reported are not re-sent to a new channel — use "Send test message" to check the channel works.'),
      okLabel: tr('Simpan notifikasi', 'Save notifications'),
    })
    if (ok) await reload()
  }

  return (
    <Card className="p-4 md:p-5">
      <form
        className="grid gap-5"
        autoComplete="off"
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <div>
          <h2 className="text-base font-semibold">{tr('Notifikasi', 'Notifications')}</h2>
          <div className="mt-2 flex flex-wrap gap-1.5">
            <Badge variant={tg ? 'outline' : 'warn'}>{tg ? tr('Telegram aktif', 'Telegram on') : tr('Telegram mati', 'Telegram off')}</Badge>
            <Badge>{nt ? tr('ntfy aktif', 'ntfy on') : tr('ntfy mati', 'ntfy off')}</Badge>
            {!tg && !nt ? <Badge variant="crit">{tr('Tidak ada kanal — alert tidak terkirim ke mana pun', 'No channel — alerts go nowhere')}</Badge> : null}
          </div>
        </div>

        <fieldset className="grid gap-4">
          <legend className="mb-3 text-xs font-semibold uppercase tracking-wide text-muted-foreground">Telegram</legend>
          {secretField('ISSBOARD_TELEGRAM_TOKEN', tr('Token bot', 'Bot token'), tr('Hapus token bot', 'Remove bot token'))}
          <Field label="Chat ID" htmlFor="nf-chat" help={tr('Contoh: -1001234567890', 'Example: -1001234567890')}>
            <Input id="nf-chat" inputMode="numeric" spellCheck={false} value={vals.ISSBOARD_TELEGRAM_CHAT_ID} onChange={(e) => set('ISSBOARD_TELEGRAM_CHAT_ID', e.target.value)} />
          </Field>
        </fieldset>

        <fieldset className="grid gap-4">
          <legend className="mb-3 text-xs font-semibold uppercase tracking-wide text-muted-foreground">ntfy</legend>
          <Field label="Server" htmlFor="nf-url" help={tr('Kosong = https://ntfy.sh', 'Empty = https://ntfy.sh')}>
            <Input id="nf-url" type="url" spellCheck={false} value={vals.ISSBOARD_NTFY_URL} onChange={(e) => set('ISSBOARD_NTFY_URL', e.target.value)} />
          </Field>
          {secretField('ISSBOARD_NTFY_TOPIC', tr('Topik', 'Topic'), tr('Hapus topik', 'Remove topic'))}
          {secretField('ISSBOARD_NTFY_TOKEN', tr('Token (opsional)', 'Token (optional)'), tr('Hapus token ntfy', 'Remove ntfy token'))}
        </fieldset>

        <p className="text-sm text-muted-foreground">{tr('Perubahan berlaku di putaran agent berikutnya (paling lama 1 menit).', 'Changes apply on the next agent run (within 1 minute).')}</p>
        <BtnRow>
          <SubmitBtn label={tr('Simpan notifikasi', 'Save notifications')} k="settings.notify" />
          <Button
            variant="outline"
            onClick={() =>
              guard('settings.notify.test', true) &&
              act('settings.notify.test', 'api/v1/settings/notify/test', null, {
                title: tr('Kirim pesan uji?', 'Send a test message?'),
                text: tr('Mengirim satu pesan uji ke semua kanal yang terisi, lewat agent dengan pengaturan yang sama dengan timernya. Tidak ada temuan yang ditandai sudah dikabari.', 'Sends one test message to every configured channel, through the agent with the same settings as its timer. No findings are marked as reported.'),
                okLabel: tr('Kirim pesan uji', 'Send test message'),
              })
            }
          >
            {tr('Kirim pesan uji', 'Send test message')}
          </Button>
        </BtnRow>
      </form>
    </Card>
  )
}

function srcText(src?: string) {
  if (!src) return tr('Bawaan program.', 'Program default.')
  if (src.endsWith('settings.conf')) return tr(`Diatur dari halaman ini (${src}).`, `Set from this page (${src}).`)
  return tr(`Dari ${src}.`, `From ${src}.`)
}

function AppForm({ s, reload }: { s: Settings; reload: () => Promise<void> }) {
  const { act, note, guard } = useAdmin()
  const app = Object.fromEntries((s.app || []).map((a) => [a.key, a]))
  const orig = {
    notify_min_level: app.notify_min_level?.value || '',
    notify_backup: app.notify_backup?.value || 'on',
    alert_repeat: app.alert_repeat?.value || '',
    idle_timeout: app.idle_timeout?.value || '',
    snap_keep_days: app.snap_keep_days?.value || '14',
    snapshot_exempt: (app.snapshot_exempt?.value || '').split(',').map((x) => x.trim()).filter(Boolean).join('\n'),
    pools: (app.pools?.value || '').split(',').map((x) => x.trim()).filter(Boolean),
    clean_keep: (app.clean_keep?.value || '').split(',').map((x) => x.trim()).filter(Boolean).join('\n'),
  }
  const [v, setV] = useState(orig)

  const source = (key: string) => {
    const a = app[key]
    const ours = a?.source?.endsWith('settings.conf')
    return (
      <span className="flex flex-wrap items-center gap-2">
        {srcText(a?.source)}
        {ours ? (
          <Button
            variant="ghost"
            size="sm"
            className="h-auto min-h-0 px-1 py-0 underline md:h-auto"
            title={tr('Hapus nilai ini dari settings.conf; /etc/issboard.yaml atau bawaan berlaku lagi', 'Remove this value from settings.conf; /etc/issboard.yaml or the default applies again')}
            onClick={async () => {
              if (!guard('settings.app', true)) return
              await act('settings.app', 'api/v1/settings/app', { values: { [key]: '' } }, {
                title: tr(`Kembalikan ${LABELS[key].toLowerCase()}?`, `Reset ${LABELS[key].toLowerCase()}?`),
                text: tr('Nilai dari halaman ini dihapus dari settings.conf; nilai di /etc/issboard.yaml (atau bawaan program) berlaku lagi.', 'The value from this page is removed from settings.conf; the value in /etc/issboard.yaml (or the program default) applies again.'),
                okLabel: tr('Kembalikan nilai', 'Reset value'),
              })
              await reload()
            }}
          >
            {tr('Kembalikan', 'Reset')}
          </Button>
        ) : null}
      </span>
    )
  }

  const submit = async () => {
    if (!guard('settings.app', true)) return
    const values: Record<string, string> = {}
    for (const k of SELECTS) if (v[k] !== orig[k]) values[k] = v[k]
    if (v.snapshot_exempt.trim() !== orig.snapshot_exempt.trim()) {
      values.snapshot_exempt = v.snapshot_exempt.split('\n').map((x) => x.trim()).filter(Boolean).join(', ')
    }
    if (v.clean_keep.trim() !== orig.clean_keep.trim()) {
      values.clean_keep = v.clean_keep.split('\n').map((x) => x.trim()).filter(Boolean).join(', ')
    }
    // Urutan mengikuti daftar pool host, supaya mencentang ulang tidak terhitung perubahan.
    const pools = (s.pool_names || []).filter((p) => v.pools.includes(p))
    if ([...pools].sort().join(',') !== [...orig.pools].sort().join(',')) values.pools = pools.join(', ')
    const keys = Object.keys(values)
    if (!keys.length) return note(false, 'settings.app', tr('Belum ada yang diubah.', 'Nothing changed yet.'))
    const ok = await act('settings.app', 'api/v1/settings/app', { values }, {
      title: tr('Simpan pengaturan aplikasi?', 'Save app settings?'),
      text:
        tr('Yang berubah: ', 'Changed: ') +
        keys.map((k) => LABELS[k].toLowerCase()).join(', ') +
        tr('. Ditulis ke /etc/issboard/settings.conf. Dashboard memakainya sekarang; agent di putaran berikutnya.', '. Written to /etc/issboard/settings.conf. The dashboard uses it now; the agent on its next run.') +
        (values.pools !== undefined ? tr(' Pool yang tidak ditampilkan juga tidak bisa dikelola dari sini.', ' Pools that are not shown cannot be managed from here either.') : '') +
        (values.idle_timeout ? tr(' Batas menganggur berlaku mulai proses dashboard berikutnya.', ' The idle limit applies from the next dashboard process.') : ''),
      okLabel: tr('Simpan pengaturan', 'Save settings'),
    })
    if (ok) await reload()
  }

  return (
    <Card className="p-4 md:p-5">
      <form
        className="grid gap-5"
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <h2 className="text-base font-semibold">{tr('Aplikasi', 'App')}</h2>
        {SELECTS.map((k) => {
          // Nilai tulisan tangan di config bisa di luar pilihan: tampilkan apa
          // adanya, jangan diam-diam diganti pilihan terdekat.
          const opts = OPTIONS[k].some(([o]) => o === v[k]) || !v[k] ? OPTIONS[k] : [...OPTIONS[k], [v[k], tr(`${v[k]} (dari berkas)`, `${v[k]} (from file)`)] as [string, string]]
          return (
            <Field key={k} label={LABELS[k]} htmlFor={'as-' + k} help={source(k)}>
              <Select id={'as-' + k} value={v[k]} onChange={(e) => setV((x) => ({ ...x, [k]: e.target.value }))}>
                {opts.map(([o, l]) => (
                  <option key={o} value={o}>
                    {l}
                  </option>
                ))}
              </Select>
            </Field>
          )
        })}
        <Field
          label={LABELS.snapshot_exempt}
          htmlFor="as-exempt"
          help={
            <>
              {tr('Satu per baris; pola/* ikut anak-anaknya.', 'One per line; pattern/* includes its children.')} {source('snapshot_exempt')}
            </>
          }
        >
          <Textarea
            id="as-exempt"
            rows={4}
            spellCheck={false}
            value={v.snapshot_exempt}
            onChange={(e) => setV((x) => ({ ...x, snapshot_exempt: e.target.value }))}
          />
        </Field>
        <Field
          label={LABELS.clean_keep}
          htmlFor="as-keep"
          help={
            <>
              {tr('Dipakai skrip host (backup, dump) walau tidak ada container-nya — Pembersih tidak menawarkannya. Satu per baris:', 'Used by host scripts (backup, dump) even without a container — the Cleaner does not offer them. One per line:')}{' '}
              <span className="font-mono">alpine</span>, <span className="font-mono">postgres:*</span>,{' '}
              <span className="font-mono">restic/*</span>. {tr('Kosong = bawaan.', 'Empty = default.')} {source('clean_keep')}
            </>
          }
        >
          <Textarea
            id="as-keep"
            rows={4}
            spellCheck={false}
            value={v.clean_keep}
            onChange={(e) => setV((x) => ({ ...x, clean_keep: e.target.value }))}
          />
        </Field>
        <fieldset className="grid gap-1">
          <legend className="mb-1 text-sm font-medium">{LABELS.pools}</legend>
          {(s.pool_names || []).length ? (
            (s.pool_names || []).map((p) => (
              <Check
                key={p}
                label={<span className="font-mono">{p}</span>}
                checked={v.pools.includes(p)}
                onChange={(e) =>
                  setV((x) => ({ ...x, pools: e.target.checked ? [...x.pools, p] : x.pools.filter((y) => y !== p) }))
                }
              />
            ))
          ) : (
            <p className="text-sm text-muted-foreground">{tr('Tidak ada pool terbaca.', 'No pools found.')}</p>
          )}
          <p className="text-sm text-muted-foreground">{tr('Tidak ada yang dicentang = semua pool.', 'Nothing ticked = all pools.')} {source('pools')}</p>
        </fieldset>
        <div>
          <SubmitBtn label={tr('Simpan pengaturan', 'Save settings')} k="settings.app" />
        </div>
      </form>
    </Card>
  )
}
