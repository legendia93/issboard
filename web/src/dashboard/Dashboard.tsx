import { Settings2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { AppHeader } from '@/components/AppHeader'
import { Skeleton } from '@/components/Skeleton'
import { Button, buttonVariants } from '@/components/ui/button'
import { getJSON, useLocal, useNow, usePoll } from '@/lib/api'
import { relTime } from '@/lib/format'
import { RANK } from '@/lib/sections'
import type { Apps, History, Level, Status } from '@/lib/types'
import { AppsRow } from './apps'
import { KpiTiles, StatusFab, StatusTile, SystemInfo } from './host'
import { SparkCtx } from './parts'
import { collectLive } from './spark'
import { BackupTile, DbTile } from './db'
import { DiskTile, FsTile, PoolTile, SetupTile } from './storage'
import { tr } from '@/lib/i18n'

const REFRESH_MS = 15000
// Riwayat ditulis agent tiap menit; menariknya lebih sering hanya membaca berkas yang sama.
const HISTORY_MS = 60000

/* Dashboard — grid satu layar untuk dipantau, hanya baca. Tidak ada satu
   pun tombol yang mengubah host; semua aksi di halaman kelola.

   Tata letak ≥1024px (4 kolom):
     [ KPI ×6 (3 kolom × 2 baris)            ][ Status host ]
     [ App ][ App ][ App ][ App ]   ← hanya bila daftar app diatur (9B)
     [ Pool ZFS + rekap dataset ][ Disk SMART               ]
     [ Database (Postgres)      ][ Backup                   ]  ← bila cache DB ada (9C)
   Container dan dataset hanya rekap; yang bermasalah tampil di ubin Status.
   HP: Status lebih dulu, lalu KPI 2 kolom, Pool, Disk.

   Vonis TIDAK dihitung di sini: aturannya di internal/health (Go), dipakai
   juga oleh agent untuk notifikasi. Halaman ini hanya menggambar hasilnya.

   embedded: bagian pertama halaman kelola. Tanpa kepala halaman sendiri —
   kepala, tema, dan jalan keluar milik shell kelola; info sistem dan tombol
   rentang grafik pindah ke baris kecil di atas grid. */
export function Dashboard({ embedded }: { embedded?: boolean } = {}) {
  const [d, setD] = useState<Status | null>(null)
  const [hist, setHist] = useState<History | null>(null)
  const [err, setErr] = useState('')
  const [apps, setApps] = useState<Apps | null>(null)
  const [range, setRange] = useLocal('issboard-range', 'fine', ['fine', 'coarse'] as const)
  useNow(5000)

  // Riwayat dimuat lebih dulu dari snapshot pertama supaya kotak sparkline
  // tidak berkedip kosong sesaat.
  usePoll(async () => {
    try {
      setHist(await getJSON<History>('api/v1/history'))
    } catch (e) {
      setHist({ note: tr('Riwayat gagal dimuat: ', 'History failed to load: ') + (e as Error).message })
    }
  }, HISTORY_MS)
  // Kartu app: endpoint terpisah, supaya app yang lambat (maks. 2 detik)
  // tidak menahan vonis host. Gagal dimuat = baris disembunyikan, bukan
  // menutupi host.
  usePoll(async () => {
    try {
      setApps(await getJSON<Apps>('api/v1/apps'))
    } catch {
      setApps(null)
    }
  }, REFRESH_MS)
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

  // Tingkat terburuk per subjek, supaya tiap baris menyalakan titiknya sendiri.
  // Hitungan per bagian dari AWALAN KUNCI, bukan dari nama subjek: dataset
  // akar bernama sama dengan pool-nya, jadi temuan pool (mis. stripe) tidak
  // boleh ikut terhitung sebagai temuan dataset.
  const { worst, hot, ctrIssues, dsIssues, coverNotes } = useMemo(() => {
    const worst = new Map<string, Level>()
    const hot = new Set<string>()
    const ctr = new Set<string>()
    const ds = new Set<string>()
    let cover = 0
    for (const f of d?.findings || []) {
      if (f.subject && RANK[f.level] > RANK[worst.get(f.subject) || 'ok']) worst.set(f.subject, f.level)
      if (f.subject && f.key.startsWith('smart.temp.')) hot.add(f.subject)
      if (f.key.startsWith('ctr.')) ctr.add(f.subject || f.key)
      if (f.key.startsWith('snap.')) ds.add(f.subject || f.key)
      if (f.key.startsWith('backup.orphan.') || f.key === 'backup.list') cover++
    }
    return { worst, hot, ctrIssues: ctr.size, dsIssues: ds.size, coverNotes: cover }
  }, [d])

  const updated = err ? tr(`Gagal memuat: ${err}`, `Failed to load: ${err}`) : d ? tr(`Diperbarui ${relTime(d.collected_at)}`, `Updated ${relTime(d.collected_at)}`) : tr('Memuat…', 'Loading…')
  const rangeTitle = range === 'coarse' ? tr('Grafik 24 jam: 48 titik berjarak 30 menit', 'Charts 24 h: 48 points 30 minutes apart') : tr('Grafik 1 jam: 60 titik berjarak 1 menit', 'Charts 1 h: 60 points 1 minute apart')

  const rangeBtn = (
    <Button
      variant="outline"
      size="sm"
      title={rangeTitle}
      aria-label={`${tr('Rentang grafik', 'Chart range')}: ${range === 'coarse' ? tr('24 jam', '24 h') : tr('1 jam', '1 h')}. ${rangeTitle}`}
      onClick={() => setRange(range === 'coarse' ? 'fine' : 'coarse')}
    >
      <span className="sm:hidden">{range === 'coarse' ? tr('24j', '24h') : tr('1j', '1h')}</span>
      <span className="max-sm:hidden">{range === 'coarse' ? tr('24 jam', '24 h') : tr('1 jam', '1 h')}</span>
    </Button>
  )

  const zfsOn = !d?.components || d.components.zfs === 'on'

  return (
    <SparkCtx.Provider value={{ hist, range }}>
      {embedded ? (
        <div className="mb-3 flex items-center gap-3">
          <div className="min-w-0 flex-1">
            <SystemInfo sys={d?.system} h={d?.host} />
          </div>
          {rangeBtn}
        </div>
      ) : (
      <AppHeader host={d?.host?.hostname} demo={d?.demo} build={d?.issboard} updated={updated} wide sub={<SystemInfo sys={d?.system} h={d?.host} />}>
        {rangeBtn}
        {/* Halaman sendiri di tab yang sama: dashboard tetap halaman baca. */}
        <a className={buttonVariants({ variant: 'outline', size: 'sm' })} href="admin.html">
          <Settings2 aria-hidden />
          <span className="max-sm:sr-only">{tr('Kelola', 'Manage')}</span>
        </a>
      </AppHeader>
      )}

      <main className={embedded ? '' : 'mx-auto max-w-[1440px] px-3 pb-8 pt-3 sm:px-4 md:px-6 md:pt-4'}>
        <h1 className="sr-only">{tr('Kesehatan host', 'Host health')}</h1>
        <div className="grid gap-3 sm:gap-4 md:grid-cols-2 lg:grid-cols-4">
          {/* ≥1024px: ubin kanan atas yang mengisi tinggi grid KPI dan menggulung
              isinya sendiri (absolute), jadi daftar temuan panjang tidak
              meninggikan baris. Di bawah itu: tombol mengambang (StatusFab). */}
          <div className="hidden lg:relative lg:col-start-4 lg:row-start-1 lg:block">
            <StatusTile d={d} className="lg:absolute lg:inset-0" />
          </div>

          <div className="grid grid-cols-3 gap-2 sm:gap-4 md:col-span-2 lg:col-span-3 lg:col-start-1 lg:row-start-1">
            {d ? (
              <KpiTiles h={d.host} sys={d.system} cs={d.containers || []} ctrIssues={ctrIssues} comp={d.components} />
            ) : (
              Array.from({ length: 6 }, (_, i) => <Skeleton key={i} className="h-16 sm:h-36" />)
            )}
          </div>

          {apps?.configured ? <AppsRow d={apps} className="md:col-span-2 lg:col-span-4" /> : null}

          {d ? (
            <>
              {/* Tanpa ZFS, Filesystem mengambil tempat Pool. Komponen yang belum
                  terpasang = ubin Penyiapan (bukan error). */}
              {zfsOn ? (
                <PoolTile pools={d.pools || []} ds={d.datasets || []} dsIssues={dsIssues} worst={worst} className="lg:col-span-2" />
              ) : (
                <FsTile list={d.filesystems || []} worst={worst} className="lg:col-span-2" />
              )}
              <DiskTile smart={d.smart} worst={worst} hot={hot} className="lg:col-span-2" />
              {d.components?.zfs === 'missing' || d.components?.docker === 'missing' ? (
                <SetupTile comp={d.components} className="lg:col-span-2" />
              ) : null}
              {d.db?.present ? (
                <>
                  <DbTile db={d.db} worst={worst} className="lg:col-span-2" />
                  {d.db.backup.off ? null : <BackupTile db={d.db} findings={coverNotes} className="lg:col-span-2" />}
                </>
              ) : null}
              {/* Dengan ZFS, Filesystem paling akhir: pasangan Database/Backup tidak terpecah. */}
              {zfsOn ? <FsTile list={d.filesystems || []} worst={worst} className="lg:col-span-2" /> : null}
            </>
          ) : (
            <>
              <Skeleton className="h-64 lg:col-span-2" />
              <Skeleton className="h-64 lg:col-span-2" />
            </>
          )}
        </div>

        {hist?.note ? <p className="mt-3 px-1 text-xs text-muted-foreground">{hist.note}</p> : null}
        {/* ruang supaya tombol mengambang tidak menutupi baris terakhir */}
        <div className="h-14 lg:hidden" aria-hidden />
      </main>
      <StatusFab d={d} updated={updated} failed={!!err} className="lg:hidden" />
    </SparkCtx.Provider>
  )
}
