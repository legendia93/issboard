import { useState } from 'react'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { getJSON, usePoll } from '@/lib/api'
import { bytes } from '@/lib/format'
import { useAdmin } from './ctx'
import { Code, Guide, Have, More, Step } from './guide'
import { Note, SectionHead } from './ui'

interface Disk {
  name: string
  size_bytes: number
  rotational: boolean
  removable?: boolean
  model?: string
  ids: string[]
  pool?: string
  pool_name?: string
  in_use?: string
}
interface Disks {
  disks: Disk[]
  zfs: boolean
  error?: string
  demo?: boolean
}

const KERNEL_NAME = /^(\/dev\/)?(sd[a-z]+|vd[a-z]+|hd[a-z]+|xvd[a-z]+|nvme\d+n\d+)(p?\d+)?$/

/* Tabel disk host ini: nama kernel (berubah-ubah) di samping nama by-id
   (tetap). Inilah jawaban "pakai yang mana" untuk zpool create / replace. */
function DiskTable({ disks }: { disks: Disk[] }) {
  if (!disks.length) return <Note>Tidak ada disk terbaca dari /sys/block.</Note>
  return (
    <div className="grid gap-2">
      {disks.map((d) => {
        const id = d.ids[0]
        const kern = d.pool_name ? KERNEL_NAME.test(d.pool_name) : false
        return (
          <div key={d.name} className="grid gap-1 rounded-md border bg-card px-3 py-2.5 text-sm">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-mono font-semibold text-foreground">{d.name}</span>
              <span className="text-muted-foreground">
                {bytes(d.size_bytes)} · {d.rotational ? 'HDD' : 'SSD'}
                {d.model ? ` · ${d.model}` : ''}
              </span>
              {d.in_use && !d.pool ? (
                <Badge variant="secondary" className="ml-auto" title={d.in_use}>
                  dipakai · {d.in_use}
                </Badge>
              ) : d.pool ? (
                <Badge variant={kern ? 'warn' : 'outline'} className="ml-auto" title={`di zpool status: ${d.pool_name}`}>
                  {d.pool}
                  {kern ? ' · nama sdX' : ''}
                </Badge>
              ) : (
                <Badge variant="secondary" className="ml-auto">
                  tidak di pool
                </Badge>
              )}
            </div>
            {id ? (
              <code className="break-all font-mono text-xs text-foreground">/dev/disk/by-id/{id}</code>
            ) : (
              <span className="text-xs text-warn">tidak punya nama by-id (disk virtual?) — pakai /dev/disk/by-path atau by-partuuid</span>
            )}
          </div>
        )
      })}
    </div>
  )
}

/* Panduan ZFS dari nol — memasang, mengenali disk, membuat pool, dataset,
   zvol, snapshot, scrub, ARC. Tiap langkah menunjukkan keadaan host ini. */
export function SecZfsGuide() {
  const { status } = useAdmin()
  const [d, setD] = useState<Disks | null>(null)
  const [err, setErr] = useState('')
  usePoll(async () => {
    try {
      setD(await getJSON<Disks>('api/v1/disks'))
      setErr('')
    } catch (e) {
      setErr((e as Error).message)
    }
  }, 60000)

  const pools = status?.pools || []
  const zfsOK = d ? d.zfs : !(status?.errors || []).some((e) => e.includes('zpool'))
  const kernPools = (status?.findings || []).filter((f) => f.key.startsWith('pool.devname.'))
  // Contoh mirror hanya dari dua disk yang benar-benar bebas (tidak di pool,
  // tidak ter-mount/swap/LVM — disk sistem tidak pernah ikut), sejenis
  // (SSD+SSD atau HDD+HDD), dan ukurannya beda ≤10%: mirror sebesar disk
  // terkecilnya, dan SSD yang dipasangkan HDD berjalan secepat HDD.
  const free = (d?.disks || []).filter((x) => !x.pool && !x.in_use && x.ids.length)
  let pair: Disk[] = []
  for (let i = 0; i < free.length && !pair.length; i++)
    for (let j = i + 1; j < free.length; j++) {
      const [a, b] = [free[i], free[j]]
      if (a.rotational === b.rotational && Math.abs(a.size_bytes - b.size_bytes) <= 0.1 * Math.max(a.size_bytes, b.size_bytes)) {
        pair = [a, b]
        break
      }
    }
  const ex = pair.length ? pair.map((x) => '/dev/disk/by-id/' + x.ids[0]) : ['/dev/disk/by-id/ata-MODEL_SERIAL1', '/dev/disk/by-id/ata-MODEL_SERIAL2']
  const policy = status?.snap_policy

  return (
    <>
      <SectionHead title="Panduan ZFS">
        Dari server kosong sampai pool yang terlindungi snapshot. Perintah di sini dijalankan sebagai root lewat SSH; tombol untuk sebagian besar langkah
        menyusul di fase 10. Tanda ✓ berarti host ini sudah memenuhinya.
      </SectionHead>

      <div className="grid gap-5">
        <Guide title="Langkah dasar">
          <Step n={1} title="Pasang ZFS" done={zfsOK}>
            <p>
              Debian: ZFS ada di komponen <code>contrib</code> dan dibangun sebagai modul DKMS — butuh header kernel, dan prosesnya beberapa menit.
            </p>
            <Code label="Debian 12/13">{`sudo sed -i 's/^Components: main.*/Components: main contrib/' /etc/apt/sources.list.d/debian.sources
sudo apt update
sudo apt install linux-headers-$(dpkg --print-architecture) zfs-dkms zfsutils-linux
sudo modprobe zfs && zpool version`}</Code>
            <Code label="Ubuntu">{`sudo apt install zfsutils-linux`}</Code>
            <More label="Secure Boot menyala?">
              <p>
                Modul DKMS harus ditandatangani. Saat pemasangan, apt meminta kata sandi MOK; setelah reboot, layar biru <b>MOK Manager</b> muncul di monitor
                fisik — pilih <i>Enroll MOK</i> dan masukkan kata sandi itu. Tanpa layar fisik (atau IPMI/KVM), matikan Secure Boot dulu. Cek:{' '}
                <code>mokutil --sb-state</code>.
              </p>
            </More>
            <Have ok={zfsOK}>{zfsOK ? 'zpool terpasang di host ini.' : 'zpool belum ada di host ini.'}</Have>
          </Step>

          <Step n={2} title="Kenali disk lewat by-id — jangan pernah lewat sdX" done={pools.length > 0 ? kernPools.length === 0 : undefined}>
            <p>
              Nama <code>sda</code>, <code>sdb</code>, <code>nvme0n1</code> dibagikan kernel menurut urutan disk terdeteksi saat boot. Urutan itu bisa
              berubah: disk ditambah, kabel pindah port, atau satu disk lambat bangun. ZFS tetap menemukan disknya lewat label, tapi saat satu disk rusak,{' '}
              <code>sdc</code> di <code>zpool status</code> belum tentu disk yang sama dengan sdc hari ini — dan yang dicabut bisa disk yang sehat.
            </p>
            <p>
              Nama di <code>/dev/disk/by-id/</code> memuat <b>model dan nomor seri</b>, yang juga tercetak di label fisik disk. Pakai itu di semua perintah
              zpool. Disk di host ini:
            </p>
            {err ? <p className="text-warn">Daftar disk gagal dimuat: {err}</p> : d ? <DiskTable disks={d.disks} /> : <Note>Memuat…</Note>}
            {kernPools.length ? (
              <More label={`Pindahkan pool yang masih memakai sdX (${kernPools.map((f) => f.subject).join(', ')})`}>
                <div className="grid gap-2">
                  <p>
                    Export lalu import ulang dengan <code>-d /dev/disk/by-id</code>. Pool tidak bisa dipakai beberapa detik: hentikan dulu container dan
                    layanan yang menulis ke pool itu.
                  </p>
                  {kernPools.map((f) => (
                    <Code key={f.key}>{`sudo zpool export ${f.subject}\nsudo zpool import -d /dev/disk/by-id ${f.subject}\nzpool status ${f.subject}   # anggota sekarang bernama ata-…/nvme-…`}</Code>
                  ))}
                </div>
              </More>
            ) : null}
          </Step>

          <Step n={3} title="Buat pool" done={pools.length > 0}>
            <p>Bawaan yang dianjurkan untuk server rumahan:</p>
            <Code>{`sudo zpool create \\
  -o ashift=12 -o autotrim=on \\
  -O compression=lz4 -O atime=off -O xattr=sa -O acltype=posixacl \\
  -O mountpoint=/kolam \\
  kolam mirror \\
  ${ex[0]} \\
  ${ex[1]}`}</Code>
            {pair.length ? (
              <p>
                Contoh di atas memakai <span className="font-mono">{pair[0].name}</span> dan <span className="font-mono">{pair[1].name}</span>: disk host
                ini yang tidak di pool, tidak ter-mount, sejenis, dan ukurannya mirip. <b>Isinya akan hilang</b> — pastikan memang kosong.
              </p>
            ) : (
              <p>Ganti dua jalur contoh dengan disk dari daftar di langkah 2 yang tidak berlabel "dipakai" atau nama pool. Disk yang dipakai sistem tidak pernah boleh masuk pool baru.</p>
            )}
            <ul className="grid list-disc gap-1 pl-5">
              <li>
                <b>mirror</b> (2 disk atau lebih) — satu disk boleh mati. <b>raidz1</b> (3+) satu, <b>raidz2</b> (4+) dua. Tanpa kata itu hasilnya{' '}
                <b>stripe</b>: satu disk mati, seluruh pool hilang.
              </li>
              <li>
                <code>ashift=12</code> (sektor 4K) tidak bisa diubah setelah pool dibuat. Hampir semua disk modern butuh ini, walau melapor 512 byte.
              </li>
              <li>
                <code>autotrim=on</code> untuk SSD; aman juga di HDD (diabaikan).
              </li>
              <li>
                Menambah disk ke mirror yang ada memakai <code>zpool attach</code>, <b>bukan</b> <code>zpool add</code> — yang kedua membuat stripe dan tidak
                bisa dibatalkan untuk raidz.
              </li>
            </ul>
            <Have ok={pools.length > 0}>{pools.length ? `Pool di host ini: ${pools.map((p) => p.name).join(', ')}.` : 'Belum ada pool.'}</Have>
          </Step>

          <Step n={4} title="Susun dataset per kegunaan">
            <p>
              Satu dataset per app/kegunaan, bukan satu folder besar: snapshot, kuota, dan properti berlaku per dataset. Buat dari bagian{' '}
              <a href="#dataset" className="underline">
                Dataset & snapshot
              </a>
              , atau:
            </p>
            <Code>{`sudo zfs create kolam/app
sudo zfs create -o recordsize=16K kolam/app/db      # Postgres/MySQL
sudo zfs create -o recordsize=1M  kolam/media       # berkas besar: video, foto, backup`}</Code>
          </Step>

          <Step n={5} title="Snapshot otomatis dengan sanoid" done={policy?.present}>
            <p>
              issboard membaca <code>/etc/sanoid/sanoid.conf</code> dan menandai dataset yang tidak tercakup atau snapshot-nya berhenti — tapi tidak
              menulis berkas itu.
            </p>
            <Code>{`sudo apt install sanoid
sudo tee /etc/sanoid/sanoid.conf >/dev/null <<'EOF'
[kolam]
  use_template = produksi
  recursive = yes

[template_produksi]
  hourly = 24
  daily = 30
  monthly = 6
  autosnap = yes
  autoprune = yes
EOF
sudo systemctl enable --now sanoid.timer`}</Code>
            <Have ok={!!policy?.present}>
              {policy?.present ? (
                <>
                  Kebijakan terbaca dari <code>{policy.source}</code> — lihat bagian{' '}
                  <a href="#sanoid" className="underline">
                    Sanoid
                  </a>
                  .
                </>
              ) : (
                'sanoid.conf belum ada — cakupan snapshot tidak diperiksa.'
              )}
            </Have>
          </Step>

          <Step n={6} title="Scrub berkala & batas ARC">
            <p>
              Debian sudah menjadwalkan scrub bulanan lewat <code>/etc/cron.d/zfsutils-linux</code> — lihat{' '}
              <a href="#jadwal" className="underline">
                Jadwal
              </a>
              . Scrub membaca ulang seluruh data untuk menemukan kerusakan senyap selagi salinan sehatnya masih ada.
            </p>
            <p>
              ARC (cache ZFS) memakai sampai separuh RAM. Di host yang juga menjalankan banyak container, batasi dari{' '}
              <a href="#arc" className="underline">
                Memori ARC
              </a>
              .
            </p>
          </Step>
        </Guide>

        <Guide
          title="Zvol — disk virtual di atas pool"
          intro="Zvol adalah perangkat blok (/dev/zvol/…), bukan folder. Dipakai untuk disk VM, iSCSI, atau filesystem lain (ext4/xfs) di atas ZFS. Untuk menyimpan berkas biasa, dataset lebih tepat."
        >
          <Step n={1} title="Buat zvol">
            <Code>{`sudo zfs create -s -V 50G -o volblocksize=16K kolam/vm/disk1
ls -l /dev/zvol/kolam/vm/disk1`}</Code>
            <ul className="grid list-disc gap-1 pl-5">
              <li>
                <code>-s</code> (sparse): ruang baru dipakai saat ditulis. Tanpa <code>-s</code>, 50G langsung dipesan dari pool. Sparse bisa membuat pool
                penuh diam-diam kalau total zvol melebihi isi pool.
              </li>
              <li>
                <code>volblocksize</code> tidak bisa diubah setelah dibuat: 16K untuk VM umum, 64K–128K untuk data besar berurutan.
              </li>
            </ul>
          </Step>
          <Step n={2} title="Pakai: format, atau berikan ke VM">
            <Code>{`sudo mkfs.ext4 /dev/zvol/kolam/vm/disk1
# fstab — pakai jalur /dev/zvol, bukan /dev/zdN (nomornya berubah, sama seperti sdX)
/dev/zvol/kolam/vm/disk1  /mnt/disk1  ext4  defaults,nofail,x-systemd.requires=zfs-volumes.target  0 2`}</Code>
          </Step>
          <Step n={3} title="Perbesar — hanya naik">
            <Code>{`sudo zfs set volsize=80G kolam/vm/disk1
sudo resize2fs /dev/zvol/kolam/vm/disk1   # ext4; untuk VM: perbesar partisi dari dalam VM`}</Code>
            <p>
              <b>Jangan pernah mengecilkan</b> <code>volsize</code>: filesystem di dalamnya terpotong dan datanya rusak.
            </p>
          </Step>
          <Step n={4} title="Snapshot & hapus">
            <p>
              Zvol ikut aturan sanoid seperti dataset. Snapshot zvol memesan ruang sebesar data yang berubah sejak snapshot — zvol yang sering ditulis dengan
              banyak snapshot cepat memakan pool.
            </p>
            <Code>{`sudo zfs destroy kolam/vm/disk1   # pastikan tidak ter-mount dan tidak dipakai VM`}</Code>
          </Step>
        </Guide>

        {d?.demo ? (
          <Card className="p-4">
            <Note>Mode demo: daftar disk di atas palsu.</Note>
          </Card>
        ) : null}
      </div>
    </>
  )
}
