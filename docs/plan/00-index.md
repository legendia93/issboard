# Rencana issboard — indeks

Daftar pekerjaan yang belum selesai, supaya tidak hilang antar sesi.
Alasan **kenapa** bentuknya begini ada di [`../design.md`](../design.md);
di sini hanya **apa** yang dikerjakan dan **urutannya**.

> Repo ini publik. Jangan pernah menulis hostname, alamat IP, nama pool, atau
> nama app milik mesin nyata di folder ini. Konteks nyata ada di
> `docs/konteks-lokal/` yang diabaikan `.gitignore`.

## Keputusan yang mendasari urutan ini

Ditetapkan 18 Agustus 2026:

1. **Nama tetap `issboard`.** Tidak jadi diganti meski repo akan publik.
2. **issboard TIDAK jadi daemon.** Riwayat untuk sparkline ditulis oleh
   **agent bertimer** ke file, lalu issboard **membacanya** — pola yang sama
   dengan cache SMART. Alasannya efisiensi: RAM idle tetap **0 MB**.
   Perbandingannya ada di [`02-agent.md`](02-agent.md).
3. **Tema Nothing OS**, di-port dari proyek `lookna`, ditambah aksen pastel.
   Aturannya: **sehat itu pastel, bermasalah itu pekat.**
4. **UI dikerjakan lebih dulu**, karena tidak bergantung apa pun dan justru
   memaksa bentuk API matang sebelum agent dibangun di atasnya.
5. **Podman didukung** lewat path socket yang bisa dikonfigurasi, ditandai
   **belum diuji** — belum ada mesin untuk memverifikasi.
6. Video/konten **bukan pemicu jadwal**. Dikerjakan saat app-nya sudah jadi.

## Fase

| Fase | Berkas | Status |
|---|---|---|
| 1 | [`01-ui-nothing-os.md`](01-ui-nothing-os.md) — tema, bento, mode demo | ✅ selesai |
| 2 | [`02-agent.md`](02-agent.md) — riwayat + notifikasi (ntfy, Telegram) | ✅ selesai |
| 3 | [`03-sparkline.md`](03-sparkline.md) — grafik mengisi ruang fase 1 | ✅ selesai |
| 4 | [`04-distribusi.md`](04-distribusi.md) — test, `.deb`, Docker, multi-distro | ✅ selesai |
| 5 | [`05-pemasangan.md`](05-pemasangan.md) — pasang di mesin sungguhan | ✅ selesai |
| 6 | [`06-kebijakan-snapshot.md`](06-kebijakan-snapshot.md) — cakupan & umur snapshot | ✅ selesai |
| 7 | [`07-autentikasi.md`](07-autentikasi.md) — syarat sebelum endpoint bermutasi | ✅ terpasang |
| 8 | [`08-panel-zfs.md`](08-panel-zfs.md) — panel kelola: container, scrub, SMART, ARC, jadwal, dataset, snapshot, sanoid | ✅ terpasang |
| 9 | [`09-hub-app.md`](09-hub-app.md) — pintu depan: kartu app + yang perlu ditindak, backup & DB semua app, UI shadcn + aksen Nothing OS, Cloudflare Tunnel (lihat terbuka, kelola login) | 🟡 9A terpasang (11 Des 2026, tata letak grid `+40`); 9B ✅ (App-A, app-b, app-c; 11 Des 2026); 9C ✅ (`+46`/`+48`, 11 Des 2026); 9D ✅ (11 Des 2026); 9E ✅ (`dash.contoh.example`, 11 Des 2026) |
| 10 | [`10-server-dari-nol.md`](10-server-dari-nol.md) — dipasang di server kosong: APT, disk & zpool/zvol, pasang Docker + stack, jaringan & dasar host, rilis GitHub, backup bawaan, dua bahasa | ✅ `v0.10.0`–`v0.17.0`, terpasang di host (13 Des 2026); sisa uji VM kecil |
| 11 | [`11-healthchecks.md`](11-healthchecks.md) — menu Healthchecks: hubungkan akun, check dibuat otomatis, status di dashboard, detak server | ⬜ plan, menunggu keputusan |
| 12 | [`12-katalog-app.md`](12-katalog-app.md) — katalog ala app store: alat sistem (APT) dan app (stack Docker) yang direkomendasikan | ⬜ diskusi, menunggu keputusan |

Enam fase pertama sudah selesai, dan issboard **sudah berjalan di host
sungguhan** sejak 21 Agustus 2026. Fase 7 dan 8 dijadwalkan 25 Agustus 2026 dan
dikerjakan 29 September 2026: autentikasi bawaan, lalu panel **kelola** —
aksi container, scrub, SMART self-test, batas ARC, dan jadwal otomatis. Keduanya
**belum dipasang** di host sungguhan; fase 5 membuktikan itu langkah yang
menemukan cacat sendiri.

Fase 6 mengerjakan item pertama dari daftar "di luar fase" di bawah, dan jadi
fase pertama yang aturannya diuji lawan data host sungguhan **selagi** ditulis,
bukan sesudahnya. Hasilnya di [`06-kebijakan-snapshot.md`](06-kebijakan-snapshot.md):
21 dataset diperiksa, **nol temuan palsu**, satu temuan sungguhan — 84 GiB yang
tidak tercakup aturan snapshot apa pun dan tidak pernah disebut alat lain mana
pun di mesin itu. Terpasang sore itu juga, dan hasil di mesinnya sendiri sama
persis dengan prediksinya.

Dengan itu, ketiga sisa fase 5 yang menunggu waktu sudah lunas: notifikasi
Telegram **benar-benar terkirim**, `alert_repeat` 24 jam **terpicu empat kali**,
dan riwayat 24 jam **terisi penuh tanpa lubang**. Yang tersisa di bawah
menunggu keputusan, bukan waktu.

Fase 5 tidak ada di rencana awal. Ia ditambahkan setelah kenyataan
membuktikannya perlu: pemasangan pertama menemukan **enam cacat** yang tidak
satu pun bisa muncul di mesin pengembangan — termasuk satu yang mematikan
dashboard sepenuhnya, dan satu alarm kritis palsu di menit pertama. Rinciannya
di [`05-pemasangan.md`](05-pemasangan.md); yang tersisa di bawah belum pernah
dijadwalkan, dan sebagiannya menunggu keputusan, bukan menunggu waktu.

## Arah berikutnya, ditetapkan 25 Agustus 2026

Dashboard akan **bisa mengatur**, bukan cuma melihat: side panel ZFS — snapshot,
scrub, dataset, sanoid. Itu fase 8.

Fase 7 ada di depannya **bukan sebagai saran, tapi sebagai syarat**. Selama ini
yang menjaga issboard bukan kekuatan pembatasnya, melainkan **tidak adanya jalur
mutasi sama sekali** (`design.md` §8). Panel itu mencabut satu-satunya pembatas
yang benar-benar bekerja; autentikasi harus sudah berdiri sebelum ia dicabut,
bukan sesudah.

## Arah berikutnya, ditetapkan 9 Desember 2026

issboard jadi **pintu depan** semua app di host: tiap app tampil sebagai kartu
(vonis, versi, daftar yang perlu ditindak, tautan ke master-nya) lewat API
baca-saja di loopback; backup dan database semua app dipantau di sini. Tampilan
pindah ke pola shadcn dengan Nothing OS sebagai aksen, karena layout sekarang
susah dibaca. Ini **mengubah keputusan 3 di atas** (tema Nothing OS) menjadi
aksen saja. Rincian: [`09-hub-app.md`](09-hub-app.md).

## Papan sisa pekerjaan (13 Desember 2026)

| Status | Butir | Di mana |
|---|---|---|
| ✅ | Fase 1–10, termasuk backup bawaan (`v0.16.0`) dan menu Image + dua bahasa (`v0.17.0`) | berkas fase masing-masing |
| ⬜ | Healthchecks dari halaman kelola | [11](11-healthchecks.md) |
| ⬜ | Katalog app ala app store | [12](12-katalog-app.md) |
| ⬜ | Uji VM sisa: Ubuntu 22.04, arm64, ZFS DKMS, NM/netplan sungguhan | [10](10-server-dari-nol.md) |
| ✅ | Host sungguhan pindah ke repo apt issboard (13 Des 2026) | [10](10-server-dari-nol.md) |
| ⬜ | Dua bahasa untuk galat server, log job, notifikasi | sengaja ditunda (keputusan 13 Des) |
| ⬜ | Podman | ditunda (keputusan 12 Des) |
| ⬜ | Butir "di luar fase" di bawah | — |

## Di luar fase (belum dijadwalkan)

Dari `design.md` bagian 10, masih menunggu:

- ~~Perbandingan konfigurasi snapshot dengan dataset nyata~~ — selesai di fase 6
- ~~Autentikasi~~ — dijadwalkan sebagai fase 7
- Panel versi app + deteksi drift antara config dan container yang jalan
- Fase arsip & unduhan backup
- Replikasi: snapshot yang ada tapi tidak pernah pergi ke luar mesin tetap
  satu disk dari hilang (muncul dari fase 6)
