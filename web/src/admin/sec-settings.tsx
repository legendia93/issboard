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

const SECRET = ['ISSBOARD_TELEGRAM_TOKEN', 'ISSBOARD_NTFY_TOPIC', 'ISSBOARD_NTFY_TOKEN'] as const
const PLAIN = ['ISSBOARD_TELEGRAM_CHAT_ID', 'ISSBOARD_NTFY_URL'] as const
const SELECTS = ['notify_min_level', 'notify_backup', 'alert_repeat', 'idle_timeout'] as const

const OPTIONS: Record<(typeof SELECTS)[number], [string, string][]> = {
  notify_min_level: [
    ['warn', 'Semua temuan (perhatian + kritis)'],
    ['crit', 'Hanya yang kritis'],
  ],
  notify_backup: [
    ['on', 'Kirim: malam yang lolos + uji pulih'],
    ['off', 'Jangan kirim (kegagalan tetap dikabari)'],
  ],
  alert_repeat: [
    ['1h0m0s', '1 jam'],
    ['6h0m0s', '6 jam'],
    ['12h0m0s', '12 jam'],
    ['24h0m0s', '24 jam'],
    ['48h0m0s', '2 hari'],
    ['168h0m0s', '7 hari'],
  ],
  idle_timeout: [
    ['1m0s', '1 menit'],
    ['5m0s', '5 menit'],
    ['15m0s', '15 menit'],
    ['30m0s', '30 menit'],
    ['1h0m0s', '1 jam'],
  ],
}

const LABELS: Record<string, string> = {
  notify_min_level: 'Kirim notifikasi untuk',
  notify_backup: 'Kabar backup harian',
  alert_repeat: 'Ingatkan lagi temuan yang masih ada setiap',
  idle_timeout: 'Dashboard berhenti sendiri setelah menganggur',
  snapshot_exempt: 'Dataset yang tidak perlu snapshot',
  pools: 'Pool yang ditampilkan',
  clean_keep: 'Image Docker yang tidak boleh dibersihkan',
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
      <SectionHead title="Pengaturan">
        Kredensial notifikasi disimpan di /etc/issboard/agent.env (0600, root) dan tidak pernah dikirim balik ke browser — yang
        terlihat hanya empat karakter terakhirnya. Pengaturan aplikasi ditulis ke /etc/issboard/settings.conf, yang menimpa
        /etc/issboard.yaml tanpa menyuntingnya.
      </SectionHead>
      {s?.error ? <Alert tone="crit" className="mb-4">Pengaturan gagal dimuat: {s.error}</Alert> : null}
      {s?.notify_error ? <Alert tone="warn" className="mb-4">Kredensial notifikasi tidak terbaca: {s.notify_error}</Alert> : null}
      {!s ? (
        <p className="text-sm text-muted-foreground">Memuat…</p>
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
      <Field label={label} htmlFor={'nf-' + k} help={n[k]?.set ? `Terisi (${n[k]?.hint}). Kosongkan kalau tidak ingin mengubah.` : 'Belum diisi.'}>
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
    if (!keys.length) return note(false, 'settings.notify', 'Belum ada yang diubah.')
    const label = (k: string) => k.replace('ISSBOARD_', '').toLowerCase().replace(/_/g, ' ')
    const ok = await act('settings.notify', 'api/v1/settings/notify', { values }, {
      title: 'Simpan pengaturan notifikasi?',
      text:
        'Yang berubah: ' +
        keys.map((k) => label(k) + (values[k] === '' ? ' (dihapus)' : '')).join(', ') +
        '. Ditulis ke /etc/issboard/agent.env dan berlaku di putaran agent berikutnya. Temuan yang sudah pernah dikabari tidak dikirim ulang ke kanal baru — pakai "Kirim pesan uji" untuk memastikan kanalnya bekerja.',
      okLabel: 'Simpan notifikasi',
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
          <h2 className="text-base font-semibold">Notifikasi</h2>
          <div className="mt-2 flex flex-wrap gap-1.5">
            <Badge variant={tg ? 'outline' : 'warn'}>{tg ? 'Telegram aktif' : 'Telegram mati'}</Badge>
            <Badge>{nt ? 'ntfy aktif' : 'ntfy mati'}</Badge>
            {!tg && !nt ? <Badge variant="crit">Tidak ada kanal — alert tidak terkirim ke mana pun</Badge> : null}
          </div>
        </div>

        <fieldset className="grid gap-4">
          <legend className="mb-3 text-xs font-semibold uppercase tracking-wide text-muted-foreground">Telegram</legend>
          {secretField('ISSBOARD_TELEGRAM_TOKEN', 'Token bot', 'Hapus token bot')}
          <Field label="Chat ID" htmlFor="nf-chat" help="Contoh: -1001234567890">
            <Input id="nf-chat" inputMode="numeric" spellCheck={false} value={vals.ISSBOARD_TELEGRAM_CHAT_ID} onChange={(e) => set('ISSBOARD_TELEGRAM_CHAT_ID', e.target.value)} />
          </Field>
        </fieldset>

        <fieldset className="grid gap-4">
          <legend className="mb-3 text-xs font-semibold uppercase tracking-wide text-muted-foreground">ntfy</legend>
          <Field label="Server" htmlFor="nf-url" help="Kosong = https://ntfy.sh">
            <Input id="nf-url" type="url" spellCheck={false} value={vals.ISSBOARD_NTFY_URL} onChange={(e) => set('ISSBOARD_NTFY_URL', e.target.value)} />
          </Field>
          {secretField('ISSBOARD_NTFY_TOPIC', 'Topik', 'Hapus topik')}
          {secretField('ISSBOARD_NTFY_TOKEN', 'Token (opsional)', 'Hapus token ntfy')}
        </fieldset>

        <p className="text-sm text-muted-foreground">Perubahan berlaku di putaran agent berikutnya (paling lama 1 menit).</p>
        <BtnRow>
          <SubmitBtn label="Simpan notifikasi" k="settings.notify" />
          <Button
            variant="outline"
            onClick={() =>
              guard('settings.notify.test', true) &&
              act('settings.notify.test', 'api/v1/settings/notify/test', null, {
                title: 'Kirim pesan uji?',
                text: 'Mengirim satu pesan uji ke semua kanal yang terisi, lewat agent dengan pengaturan yang sama dengan timernya. Tidak ada temuan yang ditandai sudah dikabari.',
                okLabel: 'Kirim pesan uji',
              })
            }
          >
            Kirim pesan uji
          </Button>
        </BtnRow>
      </form>
    </Card>
  )
}

function srcText(src?: string) {
  if (!src) return 'Bawaan program.'
  if (src.endsWith('settings.conf')) return `Diatur dari halaman ini (${src}).`
  return `Dari ${src}.`
}

function AppForm({ s, reload }: { s: Settings; reload: () => Promise<void> }) {
  const { act, note, guard } = useAdmin()
  const app = Object.fromEntries((s.app || []).map((a) => [a.key, a]))
  const orig = {
    notify_min_level: app.notify_min_level?.value || '',
    notify_backup: app.notify_backup?.value || 'on',
    alert_repeat: app.alert_repeat?.value || '',
    idle_timeout: app.idle_timeout?.value || '',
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
            title="Hapus nilai ini dari settings.conf; /etc/issboard.yaml atau bawaan berlaku lagi"
            onClick={async () => {
              if (!guard('settings.app', true)) return
              await act('settings.app', 'api/v1/settings/app', { values: { [key]: '' } }, {
                title: `Kembalikan ${LABELS[key].toLowerCase()}?`,
                text: 'Nilai dari halaman ini dihapus dari settings.conf; nilai di /etc/issboard.yaml (atau bawaan program) berlaku lagi.',
                okLabel: 'Kembalikan nilai',
              })
              await reload()
            }}
          >
            Kembalikan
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
    if (!keys.length) return note(false, 'settings.app', 'Belum ada yang diubah.')
    const ok = await act('settings.app', 'api/v1/settings/app', { values }, {
      title: 'Simpan pengaturan aplikasi?',
      text:
        'Yang berubah: ' +
        keys.map((k) => LABELS[k].toLowerCase()).join(', ') +
        '. Ditulis ke /etc/issboard/settings.conf. Dashboard memakainya sekarang; agent di putaran berikutnya.' +
        (values.pools !== undefined ? ' Pool yang tidak ditampilkan juga tidak bisa dikelola dari sini.' : '') +
        (values.idle_timeout ? ' Batas menganggur berlaku mulai proses dashboard berikutnya.' : ''),
      okLabel: 'Simpan pengaturan',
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
        <h2 className="text-base font-semibold">Aplikasi</h2>
        {SELECTS.map((k) => {
          // Nilai tulisan tangan di config bisa di luar pilihan: tampilkan apa
          // adanya, jangan diam-diam diganti pilihan terdekat.
          const opts = OPTIONS[k].some(([o]) => o === v[k]) || !v[k] ? OPTIONS[k] : [...OPTIONS[k], [v[k], `${v[k]} (dari berkas)`] as [string, string]]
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
              Satu per baris; pola/* ikut anak-anaknya. {source('snapshot_exempt')}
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
              Dipakai skrip host (backup, dump) walau tidak ada container-nya — Pembersih tidak menawarkannya. Satu per baris:{' '}
              <span className="font-mono">alpine</span>, <span className="font-mono">postgres:*</span>,{' '}
              <span className="font-mono">restic/*</span>. Kosong = bawaan. {source('clean_keep')}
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
            <p className="text-sm text-muted-foreground">Tidak ada pool terbaca.</p>
          )}
          <p className="text-sm text-muted-foreground">Tidak ada yang dicentang = semua pool. {source('pools')}</p>
        </fieldset>
        <div>
          <SubmitBtn label="Simpan pengaturan" k="settings.app" />
        </div>
      </form>
    </Card>
  )
}
