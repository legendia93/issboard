# 13 — Sisa pekerjaan

**Status: ⬜ kumpulan butir lepas.** Dipindahkan dari sisa fase 10
([`done_10-server-dari-nol.md`](done_10-server-dari-nol.md)) dan daftar
"di luar fase" di [`00-index.md`](00-index.md) pada 13 Desember 2026, supaya
fase 10 bisa ditutup dan sisa kerja tidak menumpuk di satu plan. Tiap butir
yang tumbuh besar dipecah jadi plan sendiri.

## Koreksi UI (dari pemakaian)

| | Butir |
|---|---|
| ⬜ | Dataset → rincian: daftar Snapshot bisa dilipat. Dataset seperti `prod` punya 83 snapshot, dan daftarnya terlalu panjang (sekarang dipotong di 50, tanpa lipatan). Usul: dilipat bawaan dengan ringkasan "83 snapshot · terakhir 54 mnt lalu", 5 terbaru tampil, sisanya di balik "lainnya" |
| ⬜ | Disk & folder → folder yang dipantau: `/tank-cctv/lookna` terbaca "0 files · 37K", padahal isinya rekaman CCTV. Pengukur tidak bisa membaca `recordings/.nvr` dan folder kamera (izin) |

## Uji (sisa fase 10)

| | Butir |
|---|---|
| ⬜ | Uji VM: Ubuntu 22.04, arm64, pasang ZFS lewat DKMS, jaringan NetworkManager/netplan di mesin sungguhan |
| ⬜ | Belum terbukti di host: lama satu putaran `dirs` di pool HDD besar |
| ⬜ | Belum terbukti di host: `/home` dengan `ProtectHome=read-only` |

## Fitur fase 10 yang sengaja belum dikerjakan

| | Butir |
|---|---|
| ⬜ | `zfs rollback` |
| ⬜ | Menambah vdev ke pool (tidak bisa dibatalkan untuk raidz) |
| ⬜ | Enkripsi native (penanganan passphrase saat boot belum dirancang) |

## Ditunda karena keputusan

| | Butir | Keputusan |
|---|---|---|
| ⬜ | Podman | ditunda, 12 Des 2026 |
| ⬜ | Dua bahasa untuk galat server, log job, notifikasi | ditunda, 13 Des 2026 |

## Di luar fase, belum dijadwalkan

| | Butir |
|---|---|
| ⬜ | Panel versi app + deteksi drift antara config dan container yang jalan |
| ⬜ | Fitur arsip & unduhan backup |
| ⬜ | Replikasi: snapshot yang tidak pernah pergi ke luar mesin tetap satu disk dari hilang (muncul dari fase 6) |
