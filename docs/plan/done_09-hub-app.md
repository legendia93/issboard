# Fase 9 — issboard sebagai pintu depan: kartu app, backup, tampilan baru

**Status: ✅ 9A–9E selesai dan terpasang (11 Desember 2026). Rincian per
bagian ada di [indeks](00-index.md).**
Konteks nyata (nama app, domain, port) ada di `docs/konteks-lokal/` (tidak masuk git).

## Masalah

Host menjalankan beberapa app web. Masing-masing punya **panel master** sendiri
(tenant, tagihan, pesan, dll.). Untuk tahu "ada yang perlu diurus atau tidak",
pemilik server harus membuka panel itu satu per satu. Sementara itu, beberapa hal
yang sebenarnya urusan **host** — status backup, ukuran dan koneksi database —
malah tinggal di panel salah satu app, sehingga app lain tidak terpantau.

## Keputusan

1. **issboard = monitoring + pintu ke master, bukan pengganti master.** Aksi
   bisnis (konfirmasi pembayaran, kelola tenant) tetap di master masing-masing app.
   issboard hanya **membaca** ringkasan dan menautkan langsung ke halaman yang
   perlu ditindak. Master app tidak saling mengelola, issboard juga tidak.
2. **Master tidak dibuka di dalam iframe.** Domain app berbeda dari domain
   issboard, jadi cookie login master di dalam iframe menjadi cookie pihak ketiga
   (diblokir Safari/iOS dan Chrome baru), dan melonggarkannya melemahkan login
   master. Di HP navigasinya juga bertumpuk dua lapis. Gantinya: **daftar yang
   perlu ditindak tampil di issboard**, tombolnya membuka halaman tujuan di master
   — HP: tab yang sama (Kembali → issboard), desktop: tab baru.
3. **Komunikasi lewat API baca-saja di loopback.** Tiap app membuka
   `GET /api/ops/summary`, dilindungi token per app, dipanggil issboard ke
   `127.0.0.1:<port>` — tidak lewat internet. issboard tidak memegang kredensial
   DB app dan endpoint ini tidak bisa menulis apa pun.
4. **Bukan metrik app.** `design.md` §2 tetap berlaku: issboard tidak menduplikasi
   metrik/grafik yang sudah punya UI di app-nya. Kartu app hanya **vonis + angka
   yang perlu ditindak + tautan**.
5. **Backup dan database dipantau di issboard, untuk semua app.** Status backup
   ditulis skrip di host, jadi issboard membacanya langsung. Halaman backup/DB di
   master app dihapus setelah issboard punya penggantinya (rincian per tenant yang
   sifatnya bisnis boleh tetap di app).
6. **Tampilan: pola shadcn + aksen Nothing OS.** Tema fase 1 bagus tapi layout
   sekarang susah dibaca. Tata letak, teks, kartu, dan form mengikuti pola shadcn
   (Tailwind, terang/gelap); **font teks Plus Jakarta Sans**, sama dengan app
   utama (`@fontsource-variable/plus-jakarta-sans`, ikut di-embed). Font dot-matrix dan
   aturan "sehat itu pastel, bermasalah itu pekat" dipertahankan **hanya untuk
   vonis utama dan angka besar**.
7. **Akses dari internet lewat Cloudflare Tunnel, tanpa Cloudflare Access (untuk
   sekarang).** Ditetapkan pemilik 9 Desember 2026: dashboard **terbuka untuk
   dilihat**, **login wajib untuk kelola** (fase 7). Konsekuensi yang diterima dan
   cara menahannya:
   - Tanpa login, kartu app hanya menampilkan **vonis + jumlah** (mis. "3 menunggu
     konfirmasi"). **Rincian `items`** (nama tenant, nominal) dan tautan ke master
     hanya tampil setelah login — data bisnis tidak terbuka ke publik.
   - Rate limit login fase 7 dihitung per alamat; di balik tunnel semua permintaan
     datang dari `cloudflared`, jadi alamat diambil dari `CF-Connecting-IP`
     **hanya bila** permintaan datang dari alamat tunnel yang dikenal (bukan dari
     header sembarang).
   - Cloudflare Access tetap opsi yang bisa dipasang belakangan tanpa mengubah kode.
   - **Tailscale tetap jalur cadangan** — kalau `cloudflared` berjalan di Docker,
     jalur internet ikut mati tepat saat Docker bermasalah.
8. **Tetap satu binary, tetap socket activation.** Frontend baru di-*build*
   (Node hanya di mesin build) lalu di-`embed`; server tetap tanpa runtime, RAM
   idle tetap 0 MB.

## Kontrak `/api/ops/summary`

Satu bentuk untuk semua app, supaya issboard tidak tahu detail tiap app.

```jsonc
{
  "app": "contoh",            // id pendek
  "name": "Contoh",           // nama tampilan
  "version": "1.2.3",
  "status": "ok",             // ok | warn | crit
  "masterUrl": "https://contoh.example/master",
  "checks": [                 // hal yang dicek app sendiri (WA tersambung, antrean, dll.)
    { "id": "wa", "label": "WhatsApp", "status": "ok", "detail": "tersambung" }
  ],
  "todo": [                   // yang perlu ditindak manusia; kosong = tidak ada
    {
      "id": "payments-pending",
      "label": "Pembayaran menunggu konfirmasi",
      "count": 3,
      "severity": "warn",
      "items": [ { "title": "Usaha A", "subtitle": "Rp 150.000 · 2 jam lalu",
                   "url": "https://contoh.example/master/tagihan/123" } ],
      "url": "https://contoh.example/master/tagihan"
    }
  ],
  "generatedAt": "2026-12-09T10:00:00Z"
}
```

- Header `Authorization: Bearer <token>`; token per app, disimpan di config issboard
  (file `0600`), dicocokkan app dengan perbandingan waktu-konstan.
- `items` dibatasi (mis. 5 teratas); sisanya lewat `url`.
- Tanpa data pribadi berlebih: nama usaha/tenant + nominal cukup, tanpa nomor HP/email.
- issboard memanggil semua app paralel saat halaman dibuka, timeout 2 detik. App yang
  tidak menjawab = temuan (kartu merah, "tidak menjawab"), bukan diabaikan.

## Langkah

| Langkah | Isi | Status |
|---|---|---|
| **9A** | Revamp UI: Vite + React + Tailwind + shadcn di `web/`, hasil build di-embed. Fitur sama dengan sekarang (dashboard, kelola, login, pengaturan). Lolos 375px & 1280px. Mode demo tetap jalan. | ✅ terpasang 11 Des 2026 (`+33`), tata letak dirombak lagi hari yang sama (`+40`) — lihat "Hasil 9A" |
| **9B** | Kontrak `/api/ops/summary` + token. Dipasang di app pertama dulu, lalu app lain. issboard: config daftar app (id, url loopback, token), kartu app + daftar yang perlu ditindak + tautan ke master. | ✅ terpasang 11 Des 2026: App-A (`+42`), app-b, app-c; lookna tanpa kartu — lihat "Hasil 9B" |
| **9C** | Backup & database **semua container Postgres** di issboard (lihat bagian "Database & backup semua container"): cache dari timer host, status backup dipindah ke folder netral, container tanpa backup = merah. Lalu hapus halaman backup/DB dari master app. || ✅ 11 Des 2026: issboard `+46`/`+48`, status backup di `/kolam/prod/db/status.json`, App-A v0.86 tanpa halaman Backup (Monitor DB dipangkas) — lihat "Hasil 9C" |
| **9D** | `issboard-agent` ikut memanggil `/api/ops/summary`: app tidak menjawab / `crit` / `todo` baru → notifikasi (Telegram), dengan aturan ulang yang sama dengan alert host. | ✅ 11 Des 2026: `+49` terpasang, App-A v0.87; temuan `app.*` + masa tahan 2 menit; alarm koneksi App-A dimatikan (K-286) — lihat "Hasil 9D" |
| **9E** | Publikasi lewat Cloudflare Tunnel (tanpa Access): lihat terbuka, kelola & rincian app wajib login; `CF-Connecting-IP` untuk rate limit dari alamat tunnel saja; issboard bisa dijangkau `cloudflared` tanpa membuka loopback ke jaringan lain; Tailscale tetap. | ✅ 11 Des 2026: `dash.contoh.example` lewat `cloudflared` host → `127.0.0.1:9955`; header frame `+51` — lihat "Hasil 9E" |

## Database & backup semua container (9C)

Ditetapkan pemilik server 11 Desember 2026.

- **Cakupan: semua container Postgres di host, bukan hanya app pertama.** Daftar
  tidak ditulis tangan: semua container yang berjalan dengan image Postgres
  ditemukan lewat Docker — dicocokkan dari nama image yang mengandung `postgres`
  (bukan hanya `postgres:*`: ada app yang memakai image Postgres turunan dari vendornya), dengan label
  container sebagai penentu bila ada yang salah tebak. App baru otomatis ikut; Postgres milik layanan non-app
  (mis. foto, berkas) ikut juga.
- **Cara baca (Q-2): timer di host menulis cache**, pola yang sama dengan SMART
  dan backup (*poll = baca cache*). Unit root (atau `issboard-agent`) tiap 1 menit
  menjalankan `docker exec <ctr> psql` dengan **daftar kueri tetap, baca-saja**,
  timeout 2 detik per container, lalu menulis JSON. issboard hanya membaca file
  itu: tidak menjalankan perintah di container, tidak memegang password DB, RAM
  idle tetap 0. Data paling lambat 1 menit. Port TCP + role `pg_monitor` bisa
  ditambahkan belakangan bila butuh hak lebih sempit; `postgres_exporter` tidak
  dipakai (menduplikasi metrik, §2 `design.md`).
- **Isi per container:** hidup/mati, versi Postgres (versi mayor tertinggal dari
  app lain = catatan di kartu), koneksi terpakai vs `max_connections`, koneksi
  per database & per role, ukuran tiap database, query/transaksi menggantung lama.
- **Dua lapis.** Data instance dibaca host (di atas). Data yang hanya diketahui
  app (pemakaian pool, koneksi tenant terbuka, galat koneksi) dikirim app lewat
  `/api/ops/summary` sebagai cek `db`; issboard tidak menebaknya dari luar.
- **Backup:** dump & kirim ke luar mesin sudah berjalan dari host untuk semua
  stack. Yang dipindah hanya **lokasi status** (sekarang di folder storage app
  pertama) ke folder netral di host, lalu ditampilkan issboard: umur, ukuran,
  tujuan luar mesin, basi > 26 jam, hasil uji pulih. Setiap container Postgres
  yang ditemukan tetapi **tidak ada di daftar backup = temuan merah**.
- **Alarm (9D):** alarm koneksi hampir penuh pindah ke `issboard-agent` untuk
  semua container, dengan aturan ulang yang sama. Alarm koneksi di app dimatikan
  setelah itu supaya tidak dobel; galat pool tetap dikirim app.
- Halaman backup/DB teknis di master app dihapus setelah pengganti di issboard
  jalan; rincian per tenant yang sifatnya bisnis boleh tetap di app.

Urutan: 9A dulu (tidak bergantung apa pun, dan memaksa bentuk UI kartu app matang),
9B–9C bisa bergantian, 9D setelah 9B, 9E kapan saja setelah fase 7 terpasang.

## Hasil 9A (11 Desember 2026)

- `web/` = sumber Vite (React 19, Tailwind 4, Plus Jakarta Sans, ikon Lucide);
  `web/dist/` = hasil build, di-embed (`//go:embed all:web/dist`) dan di-commit.
  Berkas vanilla lama (`app.js`, `admin.js`, `*.css`) dihapus.
- Dua halaman tetap: `index.html` (dashboard, pola Dashboard — hanya baca) dan
  `admin.html` (kelola, pola Settings: navigasi bagian menempel di kiri, di HP
  jadi satu tombol menu; layar masuk = kartu di tengah). URL, hash bagian, dan
  API tidak berubah.
- Komponen gaya shadcn ditulis sendiri tanpa Radix/sonner (keduanya menyuntik
  `<style>` → diblokir CSP). Dialog konfirmasi = `<dialog>` asli (fokus
  terkurung, kembali ke pemicu); tooltip tombol ikon murni CSS.
- Aset hasil Vite (`assets/`, nama ber-hash) tidak ditandai `?v=` lagi oleh
  `assets.go` dan disajikan immutable; `assetsInlineLimit: 0` karena CSP
  memblokir `data:` (subset font sempat tersisip sebagai data URI).
- Uji: demo di 375 & 1280 (terang/gelap): tanpa galat konsol/CSP, tanpa
  overflow; dialog hapus (fokus, Tab terkurung, salah ketik nama, Esc → fokus
  kembali), tooltip saat fokus, validasi nama dataset saat blur. `go test ./...` lolos.
- Bentuk akhir dari keputusan 6: angka besar memakai sans tabular, **bukan**
  dot-matrix (52↔92); dot-matrix hanya kata "Sehat" di kartu vonis.

### Rombakan tata letak (11 Desember 2026, `+36`…`+40`, terpasang)

Pemilik: tampilan `+33` "sangat tidak enak dilihat & dimonitor" — kartu disk
setinggi ~230px, container dan dataset ditampilkan lengkap, halaman panjang.
Diputuskan: dashboard = **grid satu layar**, kelola = **shell panel master app
utama** (warna tetap).

- **Dashboard ≥1024px, 4 kolom:** baris atas 6 ubin KPI seukuran (CPU, memori,
  ARC, load, swap, **rekap** container) + ubin Status host di kanan atas
  (vonis + temuan, isi digulung di dalam ubin, tiap temuan menaut ke bagian
  kelolanya). Baris bawah: Pool ZFS (satu baris per pool + rekap dataset) dan
  Disk SMART (baris tabel, bukan kartu). Container & dataset tidak lagi
  didaftar di dashboard — yang bermasalah muncul sebagai temuan.
- **HP:** Status host jadi **tombol mengambang** kanan bawah (jumlah temuan
  berwarna; "Gagal memuat" saat polling gagal); diketuk → lembar `<dialog>`
  yang ikut tema aktif. KPI 3 kolom tanpa keterangan/grafik, bar pool sebaris
  dengan nama. Informasi sistem pindah ke header: baris kecil di bawah nama
  app (distro · uptime ▾), diketuk → panel lengkap.
- **Kelola:** sidebar buatan sendiri (bukan sidebar shadcn — butuh Radix):
  terbuka ≥1280px, rail ikon 768–1279px, grup Host/Sistem, lencana jumlah
  temuan per bagian (dari awalan kunci temuan `pool.`/`smart.`/`snap.`/`ctr.`,
  `web/src/lib/sections.ts`). HP: top bar + tab bawah 4 bagian + lembar
  "Lainnya". Hash bagian (`admin.html#pool` dst.) tidak berubah.
- **Terbukti di host (`+38`):** grid selesai di 637px pada 375×667 dan 400×700,
  696px pada 1280×800; tanpa galat konsol, tanpa overflow.
- **Pelajaran:** hitungan per bagian harus dari **awalan kunci** temuan, bukan
  nama subjek — dataset akar bernama sama dengan pool-nya, sehingga temuan pool
  (stripe) sempat terhitung "dataset bermasalah" (diperbaiki di `+39`).
- Kelola → Container (`+40`): titik ikut temuan `ctr.*` terburuk (sebelumnya
  hanya dari state Docker, jadi "Up" tanpa network tetap abu-abu), judul
  temuannya ditulis di baris itu, dan yang bermasalah diurutkan di atas.
- **Terbukti di host (`+40`):** socket, agent, helper aktif; rekap dataset
  "19 · 1 bermasalah" (benar, hanya satu dataset tanpa kebijakan); 0 temuan container,
  jadi daftar container tetap abu-abu semua — memang begitu seharusnya.

## Hasil 9B (11 Desember 2026, terpasang untuk app pertama `+42`)

- **Daftar app:** `apps_file` (bawaan `/etc/issboard/apps.conf`), satu app per
  baris `id url token`. Berkas terpisah karena memuat token: `0640
  root:issboard`, bukan di `/etc/issboard.yaml`. Tidak ada = tanpa baris app;
  rusak = galat terlihat di dashboard, bukan diam.
- **`internal/apps`:** semua app dipanggil paralel, 2 detik per app, tanpa proxy
  lingkungan dan **tanpa mengikuti redirect** (redirect bisa membawa token).
  Jawaban dibersihkan: tingkat tak dikenal → `warn`, tautan hanya `http(s)`
  absolut (`javascript:` dari app yang disusupi tidak lolos), teks dipotong,
  `items` ≤ 5, todo `count` 0 dibuang, dan **vonis kartu tidak pernah lebih
  ringan dari cek/todo terburuk**. Gagal = kartu merah dengan sebabnya
  (tidak menjawab / token ditolak / endpoint belum ada / galat N).
- **`GET /api/v1/apps`:** cache 10 detik di proses (dashboard menarik tiap 15
  detik, tiap ringkasan = kueri di DB app); tanpa sesi `masterUrl`,
  `todo[].url`, dan `todo[].items` dibuang di server (keputusan 7). Endpoint
  terpisah dari `/status`, supaya app lambat tidak menahan vonis host.
- **Dashboard:** baris "App" di antara KPI dan Pool/Disk, hanya bila daftar app
  diatur. ≥768px kartu per app (4 kolom di ≥1024px): cek yang tidak sehat,
  lalu todo dengan jumlah; rincian dilipat per todo (`<details>`). HP: satu
  ubin, satu baris per app (vonis + ringkasan sebaris), diketuk untuk membuka.
  Tautan: HP tab yang sama, desktop tab baru. Tanpa login: tautan "Masuk untuk
  rincian & tautan master".
- **Harga satu layar:** dengan 4 app, grid 1280×800 selesai di ±984px (sebelumnya
  696px), HP 375×667 ±975px (sebelumnya 637px) — baris app tidak muat di layar
  pertama. Diterima sementara; dicek ulang dengan data nyata setelah terpasang.
- **App pertama (App-A):** endpoint di repo app memakai ringkasan dasbor
  master-nya; cek `wa` & `db` (pool + galat koneksi milik app), todo antrean
  konfirmasi, masa tenggang, email (email `ok`: kabar, tidak menaikkan vonis).
  Backup & DB instance **tidak** dikirim app (9C, dibaca dari host). Endpoint
  404 tanpa token di env app **dan** bila ada `CF-Connecting-IP` (hanya
  loopback). Port app dibuka `127.0.0.1` saja.
- **Pasang:** token acak dibuat di host (tidak pernah keluar dari host) → `.env`
  app; compose app di host disunting manual (skrip deploy app tidak menyalin
  compose); deploy app; `apps.conf` ditulis skrip root yang membaca token dari
  `.env` app; paket issboard dipasang pemilik.
- **Terbukti di host (`+42`):** ringkasan dari loopback: tanpa token 401,
  dengan `CF-Connecting-IP` 404, dengan token 200 (±65 ms; issboard mencatat
  33 ms). Tanpa login, `/api/v1/apps` tidak membawa `masterUrl`/rincian.
  Dashboard 375×667 & 1280×800 lewat tailnet: tanpa galat konsol, tanpa
  overflow; dengan satu app grid selesai di 807px (HP) dan 854px (1280).
  Tampilan setelah masuk (rincian + tautan master) belum dicek di host — butuh
  kata sandi operator.
- **App kedua (app-b, 11 Des 2026):** endpoint dari DB master app: cek WA master,
  Telegram, tugas sistem yang sedang gagal; todo pembayaran diklaim, pembelian situs
  lunas belum di-provision, request upgrade/add-on, langganan habis ≤ 7 hari (kuning
  hanya bila ≤ 3 hari). Panel master app itu **tidak punya URL per halaman**, jadi
  semua tautan menuju halaman depan master. Port app sudah terbuka di host, tidak
  ada port baru. Terbukti di host: tanpa token 401, lewat tunnel 404, dengan token
  200 (±10 ms); dashboard 375×667 & 1280×800 tanpa galat konsol/overflow, grid
  selesai di 848px (HP) dan 854px (1280) — dua app di baris yang sama, tinggi tidak
  bertambah di desktop.
- **App ketiga (app-c, 11 Des 2026):** isi **sengaja sempit** atas arahan pemilik —
  app itu platform UMKM, jadi kartu master hanya memuat yang cuma bisa ditindak admin
  platform dan berhenti jalan bila didiamkan: cek WA gateway (terputus, atau OTP tidak
  lewat WA = merah) dan kurir menunggu verifikasi (kuning). Pesanan & toko tidak masuk
  (urusan toko). Port baru `127.0.0.1` saja. Terbukti di host: 401 / 404 tunnel /
  200 (±30 ms).
- **app-d tidak dapat kartu** (pemilik, 11 Des 2026).
- **Pelajaran isi kartu:** ukurannya "hanya admin yang bisa menindak, dan sesuatu
  berhenti jalan bila didiamkan" — bukan meniru dasbor master app. Kartu yang hampir
  selalu "sehat" itu memang tujuannya.
- **Terbukti dengan tiga app:** `/api/v1/apps` App-A 32 ms, app-b 7 ms, app-c 19 ms.
  1280×800: tiga kartu satu baris, grid tetap selesai di 854px; 375×667: 889px. Tanpa
  galat konsol/overflow. Tampilan setelah masuk belum dicek (butuh sandi operator).

## Hasil 9C (11 Desember 2026)

- **`issboard-db.timer`** (root, tiap menit) menjalankan `libexec/issboard-db-collect`
  (Python, `-I`): container Postgres dari `docker inspect` (image mengandung
  `postgres`, atau label `issboard.postgres=true`; `=false` mengecualikan), satu
  kueri baca-saja per container lewat `docker exec psql -U $POSTGRES_USER` dengan
  `statement_timeout` 2 detik → versi, koneksi vs `max_connections` (dikurangi slot
  superuser), koneksi per DB & role, ukuran tiap DB, query aktif & transaksi idle
  terlama. Ditulis atomik ke `/var/cache/issboard/db.json` (`0640 root:issboard`).
- **Backup tanpa mengubah skrip host dulu:** timer yang sama menyalin `status.json`
  backup (lokasi lama, dapat diubah lewat `ISSBOARD_BACKUP_STATUS`) dan membaca
  `PG_STACKS` dari `backup-lib.sh` **tanpa menjalankannya**. Pindah lokasi status
  cukup mengganti satu env saat halaman Backup master app dihapus.
- **Aturan (`internal/health/db.go`, dipakai agent juga):** `db.down`/`db.query`
  (merah), `db.conn` 70/90 %, `db.longquery` ≥ 5 mnt, `db.idletx` ≥ 10 mnt,
  `db.stale` (cache > 5 mnt); `backup.missing.<ctr>` merah (Postgres di luar
  PG_STACKS), `backup.orphan.<stack>` kuning (PG_STACKS menunjuk container yang
  hilang), `backup.stale` > 26 jam, `backup.failed`, `backup.target.<R2|B2>`,
  `backup.quota` 80/95 %, `backup.restore` (gagal merah; belum pernah / > 40 hari
  kuning). Cache tidak ada = diam (host tanpa Postgres). Versi mayor tertinggal =
  **catatan** di UI, bukan temuan.
- **UI:** dashboard baris baru di bawah Pool/Disk — ubin Database (satu baris per
  container: versi, bar koneksi, ukuran, lencana "tanpa backup") dan ubin Backup
  (malam terakhir, R2/B2, uji pulih, cakupan). Kelola → **Database & backup**
  (`admin.html#db`, grup Host, lencana dari awalan `db.`/`backup.`): tabel stack
  malam terakhir, tujuan + kuota, uji pulih, riwayat 14 malam, kartu per container.
- **Diuji:** `go test ./...`; kolektor dijalankan di host sebagai `deploy` (bukan
  timer): 4 container, 0,84 detik; aturan atas data host nyata → tepat satu temuan:
  `backup.orphan.nextcloud` (container Nextcloud sudah tidak ada, PG_STACKS masih
  memuatnya). Demo 375 & 1280 (dashboard + kelola): tanpa galat/overflow. Grid
  1280×800 demo selesai di 1222px (sebelumnya ±984 dengan 4 app).
- **Terbukti di host (`+46`):** timer aktif, cache `0640 root:issboard` diperbarui
  tiap menit (±0,2 dtk CPU, puncak 24 MB). Temuan pertama `backup.orphan.nextcloud`
  benar: container Nextcloud sudah diganti dan tidak punya Postgres, sementara
  PG_STACKS masih memuatnya (backup malam itu akan gagal). Atas izin pemilik baris
  itu dihapus dari skrip backup host; satu putaran kemudian temuan hilang dan
  cakupan 4/4. Dashboard 375×667 & 1280×800 tanpa galat/overflow; grid 1280
  selesai di 1092px (dari 854px), HP 1290px — dicek ulang bersama baris app.
- **Pindah lokasi status & halaman master (sore yang sama):** skrip backup host
  menulis `/kolam/prod/db/status.json` (netral; isi sama, dicek dengan menulis
  ke berkas uji). Pengumpul membaca lokasi itu, dengan lokasi lama di storage app
  pertama sebagai cadangan peralihan (`+48`). App-A v0.86 (K-285 di repo app):
  halaman & API Backup dihapus, Dashboard master tanpa kartu backup, Monitor DB
  dipangkas ke data yang hanya diketahui app (pemakaian untuk alarm, role/pool,
  galat koneksi, DB per usaha + yatim). Alarm koneksi app tetap sampai 9D.

## Hasil 9D (11 Desember 2026, terpasang `+49`, App-A v0.87)

- **Agent memanggil app.** Tiap siklus `issboard-agent` membaca `apps_file`
  (berkas yang sama dengan kartu app) dan memanggil semua `/api/ops/summary`
  paralel (2 detik per app). `apps.Findings` mengubah kartu jadi temuan biasa,
  jadi aturan ulangnya persis alert host (sekali, naik tingkat menembus, ulang
  24 jam, kabar pulih):
  - `app.down.<id>` (kritis) — tidak menjawab / token ditolak / bukan ringkasan;
  - `app.check.<id>.<cek>` — cek berstatus `warn`/`crit`;
  - `app.todo.<id>.<todo>` — todo `warn`/`crit` dengan jumlah > 0; rinciannya
    jumlah, sampai 3 nama butir, dan tautan ke master. Todo `ok` (mis. email
    belum dibaca) tidak dikabari. Key per **jenis** todo: "todo baru" = jenis
    yang tadinya kosong sekarang berisi; butir berikutnya di jenis yang sama
    menunggu pengingat 24 jam (dashboard tetap menampilkan jumlah terbaru);
  - `app.status.<id>` — vonis app lebih buruk dari semua cek & todo-nya.
- **Masa tahan 2 menit untuk temuan app** (`alert.Options.Hold`, hanya awalan
  `app.`): restart saat deploy tidak menghasilkan pasangan "KRITIS"–"PULIH".
  Temuan yang hilang sebelum masa tahan habis tidak pernah dikabari (dan tidak
  diumumkan pulih); yang bertahan dikabari dengan umur sejak pertama terlihat.
  Temuan host tidak ditahan. Mode demo tanpa masa tahan (state tidak disimpan).
- **Daftar app tidak terbaca** → siklus dianggap belum tuntas (`Settled=false`):
  temuan app yang "hilang" tidak diumumkan pulih.
- **Alarm koneksi DB.** `db.conn.<container>` (9C) sudah lewat agent untuk semua
  container. App-A (K-286 di repo app): `db-watch` berhenti mengirim alarm
  persen koneksi; galat pool/53300/DB tak terjangkau tetap dikirim app seketika.
  Cek `db` di summary App-A kini memakai galat **5 menit terakhir** — sebelumnya
  "sejak server jalan", yang lewat 9D akan jadi KRITIS diingatkan tiap hari
  sampai server di-restart.
- **Terpasang:** `+49` di host, agent membaca `apps.conf` tanpa galat; deploy
  App-A v0.87 (container restart) tidak mengirim pesan apa pun — masa tahan
  bekerja. Catatan: paket .deb memasang agent di `/usr/bin/issboard-agent`,
  bukan `/usr/local/bin` seperti unit di repo.

## Hasil 9E (11 Desember 2026)

- **Jalur:** `https://dash.contoh.example` → `cloudflared` **di host** (systemd,
  `--token-file /etc/cloudflared/token`, hostname diatur pemilik di dashboard
  Cloudflare) → `127.0.0.1:9955`. Bukan container `cloudflared` di `net_gateway`:
  issboard tetap loopback saja, dan jalurnya tidak ikut mati saat Docker
  bermasalah. Tailscale tetap jalur cadangan.
- **Diuji dari luar (pc-dev, lewat internet):**
  - tanpa login: dashboard & `/api/v1/status` terbuka (keputusan 7); kartu app
    tanpa `masterUrl`/`items`/`url`; `/api/v1/settings` 401; aksi kelola 401;
  - login dari `Origin` lain → 403; `/api/ops/summary` di domain ini → 404;
  - satu login salah tercatat `ip=<alamat publik pc-dev>`, bukan 127.0.0.1 —
    pembatas login dihitung per pengunjung (`CF-Connecting-IP`, dipercaya hanya
    dari loopback);
  - `/api/v1/*` `no-store` + `cf-cache-status: DYNAMIC`; aset ber-hash
    `immutable`.
- **Ditambal (`+51`):** halaman belum melarang dibingkai situs lain. Di internet
  itu membuka clickjacking tombol kelola → `frame-ancestors 'none'` +
  `X-Frame-Options: DENY`.
- **Belum terbukti dari sisi server:** flag `Secure` cookie bergantung pada
  `X-Forwarded-Proto: https` yang diteruskan `cloudflared`; dicek di peramban
  setelah login pertama lewat domain ini.

## Pertanyaan terbuka

- ~~**Q-1** Font teks~~ — Plus Jakarta Sans, sama dengan app utama (9 Des 2026).
- ~~**Q-2** Cara membaca DB di 9C~~ — **timer di host menulis cache** (11 Des 2026),
  lihat bagian "Database & backup semua container".
- ~~**Q-3** Cloudflare Access~~ — belum dipasang; dashboard terbuka, kelola wajib
  login (keputusan 7).
