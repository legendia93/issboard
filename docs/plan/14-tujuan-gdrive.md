# 14 — Google Drive sebagai tujuan backup

**Status: 🟡 ditulis 14 Desember 2026; G1–G4 disetujui sesuai usul. Langkah
1–7 dikerjakan hari itu (belum dirilis, belum diuji dengan akun Google
sungguhan).**

Tambahan dari pemakaian: **penjaga kuota** — repo dijaga di bawah 75% kuota
(`QUOTA_LIMIT_PCT`), retensi diperketat bertahap bila lewat, minimal 3 harian
tetap disimpan.

## Yang sudah ada (`v0.16.0`)

Backup bawaan (`internal/backup`) mengirim staging (dump Postgres + folder)
ke **R2 dan/atau B2** lewat restic dengan backend S3. Ada dua cara restic
dijalankan, dipilih lewat `RESTIC_MODE`: biner di host (`native`), image
`restic/restic` (`docker`), atau `auto` (biner kalau ada, kalau tidak Docker).

## Kenapa Google Drive

Banyak pemilik server rumahan sudah punya ruang Drive (15 GB gratis, atau
2 TB dari Google One) dan tidak mau membuka akun R2/B2. restic bisa menulis
ke Drive lewat backend `rclone:`, sehingga yang didapat sama persis dengan
R2/B2: punya versi, deduplikasi, terenkripsi di sisi klien, retensi, dan uji
pulih. Google hanya melihat blob yang terenkripsi.

## Docker atau host — temuan

| | restic di host (apt) | restic lewat Docker |
|---|---|---|
| Kecepatan | sama: yang membatasi unggahan adalah jaringan; overhead `docker run` ±1 dtk × beberapa panggilan per malam | sama |
| RAM saat diam | 0 | 0 (container `--rm`) |
| Versi | ikut distro (Debian 13: 0.18.0) | dipatok `0.18.1`, sama di semua distro |
| Pembaruan keamanan | ikut `apt upgrade` | menunggu issboard menaikkan patokan |
| Backend `rclone:` (Drive) | **langsung jalan** kalau `rclone` ada di host | **tidak jalan**: image restic tidak memuat rclone, jadi harus ada image gabungan atau biner rclone di-mount |

Kesimpulan: untuk R2/B2 keduanya setara. Untuk Drive, **restic di host**
jauh lebih sederhana. Image Docker tetap jadi cadangan untuk distro yang
tidak punya paket restic.

**Jebakan pindah mode:** lewat Docker staging terlihat sebagai `/data`,
sedangkan di host jalurnya `…/staging`. `restic forget` bawaan mengelompokkan
per host+jalur, jadi snapshot `/data` yang lama tidak akan pernah di-prune.
Perbaikannya: `forget --group-by host,tags`. Ini wajib dikerjakan sebelum
mode mana pun diganti.

## Rencana

1. **`forget --group-by host,tags`** supaya mode Docker dan host berbagi
   satu kelompok retensi. Uji dulu dengan `--dry-run` terhadap repo sungguhan.
2. **Tujuan ketiga `GD`** di `backup.env` (`GD_REPOSITORY='rclone:issboard-gd:<folder>'`,
   `GD_PASSWORD`, `GD_QUOTA_GB`). Mesin, riwayat, uji pulih, dan temuan
   memperlakukannya sama dengan R2/B2. `order` di `uji.go` dan `Load` di
   `config.go` dibuat dari daftar, bukan dua nama yang ditulis tetap.
3. **rclone.conf milik issboard** (root, 0600, di bawah `/etc/issboard/`)
   berisi satu remote `issboard-gd` (type `drive`). restic diberi
   `RCLONE_CONFIG=…`, jadi tidak mengganggu `~/.config/rclone` milik user.
4. **Hubungkan dari UI** (Database & backup → Tujuan → Google Drive):
   - Langkah 1: jalankan `rclone authorize "drive"` di laptop/HP yang punya
     browser (perintahnya bisa disalin dari halaman).
   - Langkah 2: tempel token JSON yang dihasilkan. issboard memvalidasinya
     dengan `rclone about issboard-gd:` dan menampilkan kuota terpakai/total.
   - Client ID dan secret sendiri bersifat opsional (dilipat): client ID
     bawaan rclone dipakai bersama semua orang dan sering kena batas.
   - Token tidak pernah dikirim balik ke browser, sama seperti kunci R2/B2.
5. **Prasyarat terlihat:** kalau `restic` atau `rclone` belum ada di host,
   kartu Drive menampilkan tombol "Pasang" yang membuka job APT di Katalog.
   Tidak ada fallback Docker untuk tujuan ini (lihat tabel di atas).
6. **Kuota & temuan:** ✅ tiap malam `rclone about` dibaca; tanpa
   `GD_QUOTA_GB`, kuota GD = total − (terpakai − repo), yaitu ruang yang
   benar-benar tersisa untuk backup sesudah Gmail/Foto. Penjaga 75% dan
   temuan kuota memakai angka itu. Token dicabut/kedaluwarsa (`invalid_grant`)
   → pesan "tempel token baru" pada temuan kirim-gagal yang sudah kritis.
   Bukan lewat agent: backup malam sudah membacanya, cukup sekali sehari. `rclone about` dibaca oleh agent (dicache, seperti
   SMART). Sisa ruang Drive < 10 % → perhatian. Token kedaluwarsa/dicabut →
   kritis, dengan tautan "hubungkan ulang".
7. ✅ **Batas Drive** ditampilkan di halaman: unggah 750 GB/hari. Backup awal
   yang besar akan lanjut sendiri di malam berikutnya, karena restic
   melanjutkan dari pack yang sudah terunggah.

## Keputusan yang ditunggu

- **G1** — scope OAuth: `drive.file` (rclone hanya bisa melihat berkas
  yang ia buat sendiri) atau `drive` (seluruh Drive)? (usul: `drive.file`,
  karena token yang bocor tidak membuka isi Drive lainnya)
- **G2** — rclone dari apt (Debian 13: 1.60, rilis 2022) atau `.deb` resmi
  rclone.org? (usul: apt dulu, karena backend Drive di 1.60 sudah stabil;
  tampilkan versinya)
- **G3** — Drive boleh jadi satu-satunya tujuan, atau hanya sebagai tujuan
  kedua di samping R2/B2? (usul: boleh sendiri; tetap 3-2-1 bila memungkinkan)
- **G4** — "sync folder biasa" lewat `rclone sync` (cermin tanpa versi) ikut
  disediakan? (usul: tidak; restic sudah mencakup kebutuhannya, dan cermin
  ikut menyalin kerusakan atau penghapusan)

## Yang sengaja tidak

- Alur OAuth di dalam issboard (redirect ke issboard): butuh client ID
  terdaftar dan URL publik. `rclone authorize` di perangkat lain sudah cukup.
- OneDrive, Dropbox, dan backend rclone lain: nanti bentuknya sama
  (`rclone:` + satu remote), tapi tidak dikerjakan sebelum Drive terbukti.
