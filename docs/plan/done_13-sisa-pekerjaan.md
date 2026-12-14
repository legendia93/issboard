# 13 — Sisa pekerjaan

**Status: ✅ ditutup 14 Desember 2026.** Butir yang masih terbuka (uji,
vdev, enkripsi native, replikasi, arsip backup, drift, yang ditunda) dipindah
ke [`15-sisa-pekerjaan.md`](15-sisa-pekerjaan.md); tabel di bawah dibiarkan
sebagai catatan.

Semula: **kumpulan butir lepas.** Dipindahkan dari sisa fase 10
([`done_10-server-dari-nol.md`](done_10-server-dari-nol.md)) dan daftar
"di luar fase" di [`00-index.md`](00-index.md) pada 13 Desember 2026, supaya
fase 10 bisa ditutup dan sisa kerja tidak menumpuk di satu plan. Tiap butir
yang tumbuh besar dipecah jadi plan sendiri.

## Koreksi UI (dari pemakaian)

| | Butir |
|---|---|
| ✅ | (`v0.19.0`) Dataset → rincian: daftar Snapshot bisa dilipat. Dataset seperti `prod` punya 83 snapshot, dan daftarnya terlalu panjang (sekarang dipotong di 50, tanpa lipatan). Usul: dilipat bawaan dengan ringkasan "83 snapshot · terakhir 54 mnt lalu", 5 terbaru tampil, sisanya di balik "lainnya" |
| ✅ | Log job (APT/stack) dilipat setelah selesai. Unit systemd-nya tetap `active (exited)` sampai job berikutnya, jadi log lama terus terbuka di halaman. Yang selesai dengan baik kini satu baris + "lihat log"; yang berjalan atau gagal tetap terbuka |
| ✅ | Alert: 2+ app kehilangan WhatsApp bersamaan → pesan dibuka catatan "kemungkinan gangguan WhatsApp/Meta, jangan restart/hapus sesi". 14 Des 2026 panoto, ngiri, aksflow putus bersamaan (stream error 503 dari server WA), dan alertnya terbaca seperti tiga app rusak |
| ✅ | Disk & folder → folder yang dipantau: `/tank-cctv/lookna` terbaca "0 files · 37K". **Bukan bug** (14 Des 2026): folder kamera `cam_*` dan `.nvr` memang kosong — ZFS juga mencatat 216K, dan log konversi pagi itu menyebut "7 entri, 0 MiB" sebelum disalin. "Permission denied" hanya terlihat dari user ssh biasa; pengukur berjalan sebagai root dan tidak mencatat yang tak terbaca |

## Folder biasa → dataset (13 Desember 2026)

| | Butir |
|---|---|
| ✅ | Dataset → Folder biasa: tampil, ukur, hapus (`v0.18.0`) |
| ✅ | "Jadikan dataset": job `dir-convert` — snapshot induk, hentikan container pemakai + satu proyek compose, rename folder lama, `zfs create` di path yang sama, `rsync -aHAX`, bandingkan, nyalakan lagi; gagal = dikembalikan (`v0.19.0`) |
| ✅ | Jenis folder biasa: **menumpang** (app di dataset yang bukan miliknya — akar stack, `db`, pool, atau dataset app lain; satu-satunya yang diperingatkan), data app di dataset sendiri, isi data container, sisa konversi. Pemilik dataset = proyek compose yang working dir-nya mountpoint dataset itu. Ringkasan semua dataset (`GET /api/v1/folders`) + hapus sisa konversi sekaligus (`POST /api/v1/folders/destroy-old`, kelas S: nama `*.issboard-lama-*`, dataset pengganti ada, tidak dipakai container) |
| ✅ | Jadikan dataset sekaligus (`POST /api/v1/folders/convert-many`): job `dir-convert` menerima 1–16 folder (`dataset/nama`), dikelompokkan per proyek; tiap kelompok — snapshot induk, container berhenti sekali, semua folder disalin + dibandingkan, nyalakan lagi — bergantian. Gagal = folder itu dikembalikan, yang sudah selesai tetap, job berhenti |
| ✅ | Konversi di iss (13 Des 2026): `prod/sinola`, `prod/ngiri`, `prod/panoto`, `prod/db/ngiri`, `prod/db/panoto`, `prod/db/aksflow`, plus `db/backup`, `db/restic-cache`, `db/run`, `db/arsip-skrip-lama-…` — isi sama persis, container sehat |
| ✅ | Hapus folder `*.issboard-lama-*` (prod: 3, db: 7) setelah app terbukti sehat — sudah bersih di iss (dicek 14 Des 2026) |

## Umur snapshot buatan issboard (14 Desember 2026)

Sanoid hanya memangkas `autosnap_` miliknya. Di host sungguhan ada 34
snapshot lain yang menumpuk (titik aman konversi, pra-pembaruan app, dan
snapshot bernama tangan dari Agustus, satu di antaranya 6,5 GB).

| | Butir |
|---|---|
| ✅ | `issboard-snap-expire.timer` (05.20, root): snapshot `…@issboard_<tgl>_<jam>[_tag]` dan `…@issboard-update-<tgl>-<jam>` yang lebih tua dari `snap_keep_days` dihapus satu per satu, tanpa `-r`. Bawaan **14 hari**, 0 = mati; diatur di Pengaturan. Yang di-hold atau punya clone dilewati; nama lain (dinamai orang) tidak pernah disentuh |
| ✅ | Rollback "Perbarui versi" app manual memakai snapshot `issboard-update-…`: lewat 14 hari snapshot-nya dihapus. Kini rencana menandai `last.gone`, tombol Kembalikan diganti penjelasan, helper menolak, dan job memeriksa **sebelum** `compose stop` — dulu `zfs rollback` gagal setelah stack dihentikan, dan stack tertinggal mati |
| ✅ | Hapus snapshot `jangkar-*` dan `immich-pindah-ok` di host — sudah tidak ada (dicek 14 Des 2026) |

## Uji (sisa fase 10)

| | Butir |
|---|---|
| ⬜ | Uji VM: Ubuntu 22.04, arm64, pasang ZFS lewat DKMS, jaringan NetworkManager/netplan di mesin sungguhan |
| ⬜ | Belum terbukti di host: lama satu putaran `dirs` di pool HDD besar |
| ⬜ | Belum terbukti di host: `/home` dengan `ProtectHome=read-only` |

## Fitur fase 10 yang sengaja belum dikerjakan

| | Butir |
|---|---|
| ✅ | `zfs rollback` (14 Des 2026) — lihat bagian di bawah |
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

## `zfs rollback` (14 Desember 2026)

Kelas C, dengan syarat minimal plan 08: ketik ulang nama, tampilkan yang
hilang, audit sebelum jalan.

- Dataset → rincian → tiap snapshot: **Putar balik…** → panel rencana dari
  helper (`snap.rollback-plan`, `GET /api/v1/snapshots/rollback-plan`): data
  yang ditulis sejak snapshot (`written@snap`), snapshot lebih baru yang
  ikut terhapus (`-r`) beserta perkiraan ruangnya, container yang dihentikan
  (proyek compose utuh), dataset anak yang **tidak** ikut, dan "tidak ada
  undo".
- Ditolak: snapshot lebih baru yang punya clone (butuh `-R`) atau di-hold;
  dataset yang ter-mount di `/`, `/var`, `/root`, `/usr`, `/etc`, `/boot`,
  … (OS yang sedang berjalan); jumlah snapshot lebih baru berubah sejak
  ditampilkan (sanoid membuat yang baru tiap jam).
- Jalan: `POST /api/v1/snapshots/rollback` (mutateS: kata sandi + ketik nama
  snapshot) → job `zfs-rollback`: periksa ulang → hentikan container (app
  dulu) → `zfs rollback [-r]` → nyalakan lagi (database dulu, ditunggu
  siap). Gagal rollback = container tetap dinyalakan lagi.
- Hentikan/nyalakan container dipakai bersama dengan job Jadikan dataset
  (`stopContainers`).
- Tidak ada titik aman sebelum rollback: snapshot apa pun yang dibuat saat
  itu lebih baru dari target dan ikut terhapus `-r`.
- Belum dicoba di host sungguhan.
