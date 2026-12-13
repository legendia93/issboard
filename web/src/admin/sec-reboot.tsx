import { useCallback, useEffect, useState } from 'react'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Field, Input } from '@/components/ui/form'
import { getJSON, usePoll } from '@/lib/api'
import { relWhen } from '@/lib/format'
import type { RebootInfo } from '@/lib/types'
import { useAdmin } from './ctx'
import { ActBtn, BtnRow, KV, Note, SectionHead, SubmitBtn } from './ui'
import { tr } from '@/lib/i18n'

const pad = (n: number) => String(n).padStart(2, '0')
const local = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
const fmt = (iso: string) =>
  new Date(iso).toLocaleString(tr('id-ID', 'en-GB'), { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })

/* Jam 03:00 berikutnya — usulan bawaan: saat paling sepi. */
function nextThree() {
  const d = new Date()
  d.setHours(3, 0, 0, 0)
  if (d.getTime() < Date.now() + 10 * 60_000) d.setDate(d.getDate() + 1)
  return local(d)
}

function uptime(s: number) {
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  return d ? tr(`${d} hari ${h} jam`, `${d} d ${h} h`) : tr(`${h} jam ${Math.floor((s % 3600) / 60)} mnt`, `${h} h ${Math.floor((s % 3600) / 60)} min`)
}

/* Semua reboot lewat `shutdown -r +N`: "sekarang" = satu menit lagi, dan
   tiap jadwal bisa dibatalkan sampai detik terakhir. */
export function SecReboot() {
  const { status, act, note, guard } = useAdmin()
  const [r, setR] = useState<RebootInfo | null>(null)
  const [when, setWhen] = useState(nextThree)
  const load = useCallback(async () => {
    try {
      setR(await getJSON<RebootInfo>('api/v1/reboot'))
    } catch (e) {
      setR({ error: (e as Error).message } as RebootInfo)
    }
  }, [])
  useEffect(() => {
    void load()
  }, [load])
  usePoll(load, 15000, !!r?.at)

  const host = status?.host?.hostname || 'reboot'
  const akibat =
    tr('Semua container berhenti lalu naik lagi sesuai restart policy-nya, dashboard ini ikut mati 1–3 menit. Kalau host gagal boot, ia tidak bisa dijangkau dari jauh sampai ada yang datang ke mesinnya.', 'All containers stop and come back per their restart policy; this dashboard is down for 1–3 minutes too. If the host fails to boot, it is unreachable remotely until someone gets to the machine.')

  const schedule = async (at: number, title: string, text: string, okLabel: string, typeName?: string) => {
    if (!guard('reboot.schedule', true)) return
    await act('reboot.schedule', 'api/v1/reboot/schedule', { at }, { title, text, okLabel, typeName, danger: true })
    await load()
  }

  if (!r) {
    return (
      <>
        <SectionHead title="Reboot" />
        <Card className="p-4 md:p-5">
          <Note>{tr('Memuat…', 'Loading…')}</Note>
        </Card>
      </>
    )
  }
  if (r.error) return <Alert tone="crit">{tr('Gagal memuat', 'Failed to load')}: {r.error}</Alert>

  return (
    <>
      <SectionHead title="Reboot">
        {tr('Nyalakan ulang host — sekarang, atau terjadwal di jam sepi. Jadwal bisa dibatalkan sampai detik terakhir.', 'Restart the host — now, or scheduled at a quiet hour. A schedule can be cancelled until the last second.')}
      </SectionHead>
      <div className="grid gap-4 lg:grid-cols-2 lg:items-start">
        <Card className="grid gap-4 p-4 md:p-5">
          <KV
            rows={[
              [tr('Menyala', 'Uptime'), `${uptime(r.uptime)} (${tr('sejak', 'since')} ${fmt(r.booted_at)})`],
              [tr('Kernel jalan', 'Running kernel'), <span className="font-mono">{r.kernel}</span>],
              [tr('Kernel terbaru', 'Newest kernel'), <span className="font-mono">{r.newest || '—'}</span>],
            ]}
          />
          {r.needed ? <Alert tone="warn">{tr(`Kernel ${r.newest} sudah terpasang tapi belum dipakai — perlu reboot.`, `Kernel ${r.newest} is installed but not in use yet — reboot needed.`)}</Alert> : null}
          {r.apt_busy ? <Alert tone="warn">{tr('Pekerjaan apt dari Pembersih sedang berjalan. Reboot ditolak sampai selesai.', 'An apt job from the Cleaner is running. Reboot is refused until it finishes.')}</Alert> : null}
          {r.at ? (
            <Alert tone="warn">
              <div className="grid gap-3">
                <p>
                  <b>{r.mode === 'reboot' || !r.mode ? 'Reboot' : r.mode}</b> {tr('dijadwalkan', 'scheduled for')} {fmt(r.at)} ({relWhen(r.at)}).
                </p>
                <BtnRow>
                  <ActBtn
                    root
                    k="reboot.cancel"
                    label={tr('Batalkan jadwal', 'Cancel schedule')}
                    variant="default"
                    onClick={async () => {
                      await act('reboot.cancel', 'api/v1/reboot/cancel', {})
                      await load()
                    }}
                  />
                </BtnRow>
              </div>
            </Alert>
          ) : (
            <Note>{tr('Tidak ada reboot terjadwal.', 'No reboot scheduled.')}</Note>
          )}
        </Card>

        <div className="grid gap-4">
          <Card className="p-4 md:p-5">
            <form
              className="grid gap-4"
              onSubmit={(e) => {
                e.preventDefault()
                const t = new Date(when).getTime()
                if (!(t > Date.now() + 60_000)) return note(false, 'reboot.schedule', tr('Pilih waktu paling cepat 1 menit dari sekarang.', 'Pick a time at least 1 minute from now.'))
                if (t > Date.now() + 7 * 86400_000) return note(false, 'reboot.schedule', tr('Paling jauh 7 hari dari sekarang.', 'At most 7 days from now.'))
                void schedule(
                  Math.floor(t / 1000),
                  tr('Jadwalkan reboot?', 'Schedule reboot?'),
                  tr(`Host reboot ${fmt(new Date(t).toISOString())}. ${akibat}`, `Host reboots ${fmt(new Date(t).toISOString())}. ${akibat}`),
                  tr('Jadwalkan reboot', 'Schedule reboot'),
                )
              }}
            >
              <h2 className="text-base font-semibold">{tr('Jadwalkan', 'Schedule')}</h2>
              <Field label={tr('Waktu reboot', 'Reboot time')} htmlFor="rb-at" help={tr('Waktu perangkat ini. Sekali jalan; jadwal baru menggantikan yang lama.', "This device's time. One-off; a new schedule replaces the old one.")}>
                <Input id="rb-at" type="datetime-local" value={when} onChange={(e) => setWhen(e.target.value)} className="w-fit" />
              </Field>
              <SubmitBtn label={tr('Jadwalkan reboot', 'Schedule reboot')} k="reboot.schedule" />
            </form>
          </Card>
          <Card className="grid gap-3 p-4 md:p-5">
            <h2 className="text-base font-semibold">{tr('Sekarang', 'Now')}</h2>
            <Note>{tr('Reboot satu menit setelah dikonfirmasi — masih sempat dibatalkan dari sini.', 'Reboots one minute after confirming — still cancellable from here.')}</Note>
            <div>
              <Button
                variant="destructive-outline"
                onClick={() => void schedule(0, tr('Reboot host sekarang?', 'Reboot the host now?'), tr(`Host reboot 1 menit lagi. ${akibat}`, `Host reboots in 1 minute. ${akibat}`), tr('Reboot sekarang', 'Reboot now'), host)}
              >
                {tr('Reboot sekarang', 'Reboot now')}
              </Button>
            </div>
          </Card>
        </div>
      </div>
    </>
  )
}
