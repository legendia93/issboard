import { Settings2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { AppHeader } from '@/components/AppHeader'
import { PageSkeleton } from '@/components/Skeleton'
import { Alert } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { getJSON, useLocal, useNow, usePoll } from '@/lib/api'
import { relTime } from '@/lib/format'
import type { History, Level, Status } from '@/lib/types'
import { Findings, HostCard, Verdict } from './host'
import { SectionTitle, SparkCtx } from './parts'
import { collectLive } from './spark'
import { Containers, Datasets, Disks, Pools } from './storage'

const REFRESH_MS = 15000
// Riwayat ditulis agent tiap menit; menariknya lebih sering hanya membaca berkas yang sama.
const HISTORY_MS = 60000
const RANK: Record<Level, number> = { ok: 0, warn: 1, crit: 2 }

/* Dashboard — pola Dashboard / Overview: sekilas, hanya baca. Tidak ada satu
   pun tombol yang mengubah host; semua aksi di halaman kelola.
   Vonis TIDAK dihitung di sini: aturannya di internal/health (Go), dipakai
   juga oleh agent untuk notifikasi. Halaman ini hanya menggambar hasilnya. */
export function Dashboard() {
  const [d, setD] = useState<Status | null>(null)
  const [hist, setHist] = useState<History | null>(null)
  const [err, setErr] = useState('')
  const [range, setRange] = useLocal('issboard-range', 'fine', ['fine', 'coarse'] as const)
  useNow(5000)

  // Riwayat dimuat lebih dulu dari snapshot pertama supaya kotak sparkline
  // tidak berkedip kosong sesaat.
  usePoll(async () => {
    try {
      setHist(await getJSON<History>('api/v1/history'))
    } catch (e) {
      setHist({ note: 'Riwayat gagal dimuat: ' + (e as Error).message })
    }
  }, HISTORY_MS)
  usePoll(async () => {
    try {
      const s = await getJSON<Status>('api/v1/status')
      collectLive(s)
      setD(s)
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }, REFRESH_MS)

  // Tingkat terburuk per subjek, supaya tiap kartu menyalakan titiknya sendiri.
  const worst = useMemo(() => {
    const m = new Map<string, Level>()
    for (const f of d?.findings || []) {
      if (f.subject && RANK[f.level] > RANK[m.get(f.subject) || 'ok']) m.set(f.subject, f.level)
    }
    return m
  }, [d])

  const updated = err ? `Gagal memuat: ${err}` : d ? `Diperbarui ${relTime(d.collected_at)}` : 'Memuat…'
  const rangeTitle =
    range === 'coarse' ? 'Grafik 24 jam: 48 titik berjarak 30 menit' : 'Grafik 1 jam: 60 titik berjarak 1 menit'

  return (
    <SparkCtx.Provider value={{ hist, range }}>
      <AppHeader host={d?.host?.hostname} demo={d?.demo} updated={updated}>
        <Button
          variant="outline"
          size="sm"
          title={rangeTitle}
          aria-label={`Rentang grafik: ${range === 'coarse' ? '24 jam' : '1 jam'}. ${rangeTitle}`}
          onClick={() => setRange(range === 'coarse' ? 'fine' : 'coarse')}
        >
          {range === 'coarse' ? '24 jam' : '1 jam'}
        </Button>
        {/* Halaman sendiri di tab yang sama: dashboard tetap halaman baca. */}
        <a className={buttonVariants({ variant: 'outline', size: 'sm' })} href="admin.html">
          <Settings2 aria-hidden />
          Kelola
        </a>
      </AppHeader>

      <main className="mx-auto max-w-[1200px] px-4 pb-12 pt-5 md:px-6 md:pt-8">
        <div className="mb-6">
          <h1 className="text-2xl font-semibold tracking-tight">Kesehatan host</h1>
          <p className="mt-1 text-sm text-muted-foreground">
            Ringkasan host, penyimpanan, dan container. Data dikumpulkan hanya selama halaman ini terbuka.
          </p>
        </div>

        {/* Rail ditulis lebih dulu: di HP vonis dan temuan terbaca pertama; di
            layar lebar pindah ke kolom kanan dan menempel saat menggulung. */}
        <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_340px] lg:items-start">
          <aside className="grid gap-4 lg:sticky lg:top-20 lg:order-2">
            <Verdict d={d} />
            <Findings list={d?.findings || []} />
          </aside>

          <div className="grid min-w-0 gap-10 lg:order-1">
            {!d ? <PageSkeleton /> : null}
            {d ? (
              <>
                <section>
                  <SectionTitle note={hist?.note}>Host</SectionTitle>
                  <HostCard h={d.host} sys={d.system} />
                </section>
                <Pools pools={d.pools || []} worst={worst} />
                <Disks smart={d.smart} worst={worst} />
                <Containers cs={d.containers || []} worst={worst} />
                <Datasets ds={d.datasets || []} pol={d.snap_policy} worst={worst} />
              </>
            ) : null}
            {/* Kegagalan per bagian tidak disembunyikan: layar yang terlihat sehat
                karena buta lebih berbahaya daripada layar yang mengaku tidak tahu. */}
            {d?.errors?.length ? (
              <Alert tone="warn">
                Catatan pengumpulan: {d.errors.join(' · ')}
              </Alert>
            ) : null}
          </div>
        </div>
      </main>
    </SparkCtx.Provider>
  )
}
