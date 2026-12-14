# Fase 12 — Katalog app ala app store

**Status: ✅ 12V, 12A, 12B selesai 13 Desember 2026; 12C selesai 14
Desember 2026 (rilis v0.21.0). Ditutup 14 Desember 2026: 12D (opsional) dan
app yang sengaja belum masuk dipindah ke
[`15-sisa-pekerjaan.md`](15-sisa-pekerjaan.md).**

## Permintaan

Menu APT sekarang: kotak cari + daftar hasil teks. Pemilik server ingin
tampilan seperti app store di TrueNAS: rekomendasi yang tinggal dipasang,
berkategori, enak dilihat — bukan harus tahu nama paketnya dulu.

## Dua rak, bukan satu

Yang di TrueNAS disebut "Apps" sebenarnya **container** (Immich, Jellyfin,
Nextcloud…), bukan paket sistem. Di issboard keduanya sudah punya mesin:

| Rak | Isinya | Dipasang lewat | Contoh |
|---|---|---|---|
| **Alat sistem** | paket APT pilihan | job APT yang ada (simulasi → jalankan) | restic, rclone, btop, ncdu, tmux, fail2ban, sanoid, smartmontools, iperf3, rsync, nfs-kernel-server, samba |
| **App** | templat compose pilihan | stack yang ada (dataset sendiri, `.env`, `docker compose config`) | Immich, Jellyfin, OpenCloud, Vaultwarden, Uptime Kuma, Forgejo, Paperless-ngx, Syncthing, AdGuard Home, Home Assistant |

Usul: satu menu **Katalog** dengan dua tab. Kotak cari APT yang sekarang
tetap ada di bawah untuk paket yang tidak ada di katalog.

## Bentuk tampilan

- Kisi kartu: ikon, nama, satu kalimat "untuk apa", kategori, lencana
  **terpasang** / **ada pembaruan**. Klik kartu → lembar rincian: deskripsi
  pendek, ukuran unduhan, yang ikut terpasang, tombol **Pasang**.
- Kategori: Backup, Pemantauan, Media, Berkas & sinkron, Jaringan,
  Keamanan, Pengembang, Rumah pintar.
- Rak "Disarankan untuk server ini", dari keadaan host: ada ZFS tapi tanpa
  sanoid → sanoid; backup bawaan menyala tanpa restic → restic; ada disk
  tanpa smartmontools → smartmontools.

## Pasang app (rak App)

Formulir pendek, sisanya dari templat:

1. Nama stack (bawaan nama app), tempat data (dataset baru di pool, atau
   folder biasa), port (bawaan dari templat, dicek bentrok dengan port yang
   sudah dipakai).
2. Kata sandi dan rahasia di `.env` **dibangkitkan** — tidak pernah
   ditampilkan di layar kecuali diminta, sama seperti `.env` stack sekarang.
3. Dibuat sebagai stack biasa: sesudahnya bisa diperbarui, dilihat log,
   disunting, atau dilepas seperti stack lain. Katalog hanya cara membuatnya.
4. **Langsung masuk backup**: Postgres-nya terdeteksi seperti biasa, folder
   datanya ditawarkan untuk ditambahkan ke daftar folder backup. Ini nilai
   lebih yang tidak dimiliki app store biasa.
5. Versi image dipin di templat (bukan `latest`); "Perbarui image" tetap
   keputusan pemilik.

## Batas yang dipegang

- **CSP tetap `default-src 'self'`**: ikon ikut di dalam binary (SVG kecil;
  sumber berlisensi bebas seperti Simple Icons CC0, atau inisial berwarna
  pastel bila tidak ada). Tidak ada gambar dari internet.
- **Kubernetes tidak**, Podman tetap ditunda (lingkup yang sama dengan menu
  Docker).
- Paket dari **repo luar** (misalnya Tailscale, Cloudflare) tidak di rak
  pertama: menambah repo luar butuh verifikasi kunci per vendor, seperti yang
  sudah dilakukan untuk repo resmi Docker. → 14 Des 2026: **Tailscale**
  masuk (lihat "Repo vendor" di bawah).
- Katalog bukan pasar terbuka: daftarnya dikurasi di repo issboard dan
  ditinjau tiap rilis.

## Menu APT: progres dan upgrade pilihan (dicatat 13 Desember 2026)

Dua permintaan untuk menu Paket (APT) yang sudah ada, dikumpulkan di sini
karena rak Alat sistem (12A) memakai job APT yang sama.

- **Progres saat upgrade.** Sekarang halaman cuma menampilkan log mentah
  (`journalctl -n 300`) tiap 2 detik. Usul: `apt-get` dijalankan dengan
  `-o APT::Status-Fd=3`, fd 3 berupa pipe yang dibaca job
  (`runAptJob` → `aptGet`), dan baris terakhir `dlstatus:`/`pmstatus:`
  ditulis ke berkas kecil (mis. `/run/issboard/apt-progress`). `jobStatus`
  ikut mengirim `{fase, persen, paket}`, lalu `JobLog` menampilkan bilah
  progres "Mengunduh 4/11 · Memasang 37% · openssl". Baris status **tidak**
  dicampur ke log: puluhan baris per paket akan mendorong log asli keluar
  dari batas 300 baris.
- **Upgrade pilihan.** Daftar "bisa di-upgrade" diberi kotak centang
  (bawaan: semua, keamanan disorot). Operasi baru `upgrade-some` →
  `apt-get install --only-upgrade <paket…>`: tidak pernah memasang paket
  baru selain dependensi, dan paket yang belum terpasang ditolak. Melewati
  jalur yang sama dengan operasi lain: `ValidatePkgs` (batas `AptMaxPkgs`
  perlu dinaikkan atau dikecualikan untuk operasi ini), simulasi, pagar
  `blockedRemovals`, lalu simulasi ulang di dalam job.

## Tab "Terpasang" dan versi (dicatat 13 Desember 2026)

- **Tab Terpasang di Katalog**, di samping Alat sistem dan App: semua yang
  sudah terpasang dari katalog, plus versinya.
  - Alat sistem: versi terpasang dari `dpkg-query -W` (sudah ada di data
    APT sebagai `Installed`), dan versi kandidat bila ada pembaruan
    (`Candidate`) → lencana **ada pembaruan** + tombol Perbarui (memakai
    upgrade pilihan di atas, satu paket).
  - App: versi = tag image yang dipin di stack (`image:` dari
    `docker compose config`), dibandingkan dengan pin di templat katalog
    issboard yang sedang berjalan. Tag lebih baru di templat → lencana
    **ada pembaruan**; "Perbarui" tetap keputusan pemilik (ganti tag +
    pull + up, lewat jalur stack yang ada).
  - Stack/paket yang dipasang di luar katalog tidak ikut tab ini (tetap di
    menu Docker / APT), supaya tab ini tidak jadi daftar `dpkg -l` kedua.
    Penanda asal-katalog: label compose `issboard.catalog=<id>@<versi>`
    untuk App; untuk Alat sistem cukup "nama paket ada di katalog dan
    terpasang".
- **Versi issboard sendiri** — ✅ selesai 13 Desember 2026 (12V).
  - `internal/version`: `Version` diisi `-X …/internal/version.Version=$VERSION`
    di `build-deb.sh` dan `build-tarball.sh` (VERSION yang sama dengan nama
    paket); commit dan waktu build dari info VCS Go, jadi `go build` lokal
    tampil `dev` tapi tetap bisa dilacak.
  - `/api/v1/status` membawa `issboard: {version, commit, built, dirty}`.
    Terbuka seperti isi status lainnya (versi kernel dan paket sudah ada di
    sana), jadi dashboard tanpa login pun menampilkannya.
  - Tampil: `v0.15.0` kecil di sebelah judul header dashboard dan sidebar
    kelola; kaki sidebar/laci HP: `issboard v0.15.0 · 1090d1e`; tooltip =
    versi · commit · waktu build.
  - `-version` di ketiga binary.
  - Versi agent **tidak** perlu kartu sendiri: agent selalu dipasang dari
    paket yang sama dengan issboard di host yang sama, jadi versinya sama.

## Keputusan

A1, A2, dan A4 dikerjakan dengan **usulan bawaannya** (pemilik: "lanjutkan",
13 Desember 2026); masih bisa diubah:

- A1 → Alat sistem dulu (12A, selesai), App menyusul (12B).
- A2 → katalog di dalam binary: `internal/catalog/catalog.go`.
- A3 → daftar awal = isi tabel rak Alat sistem di atas; restic, rclone,
  sanoid, rsync, Samba, NFS, smartmontools, btop, ncdu, iperf3, fail2ban,
  tmux. Dikonfirmasi pemilik 13 Desember 2026.
- Rak App mulai dengan **Immich** dan **Vaultwarden**, lalu "semua app yang
  populer di kalangan homelabber" (pemilik, 13 Desember 2026) — lihat
  daftar di catatan 12B.
- A4 → sementara **inisial berwarna pastel** untuk semua (belum ada SVG merek
  di repo; menambah Simple Icons = berkas SVG kecil + catatan lisensi).

Pertanyaan asli, untuk rujukan:

- **A1 — rak mana dulu.** Alat sistem saja (cepat, semua mesinnya sudah
  ada), App saja, atau keduanya? (usul: Alat sistem dulu sebagai 12A, App
  sebagai 12B)
- **A2 — sumber katalog.** Ikut di dalam binary (berubah hanya saat
  upgrade issboard, tanpa internet) atau diambil dari GitHub Pages yang
  ditandatangani seperti repo apt (bisa bertambah tanpa rilis)? (usul: di
  dalam binary dulu)
- **A3 — daftar awal.** Isi tabel di atas sudah cocok, atau ada yang mau
  ditambah/dibuang?
- **A4 — ikon.** Ikon merek (Simple Icons) atau seragam gaya issboard
  (inisial/ikon lucide per kategori)? (usul: ikon merek bila ada lisensinya,
  inisial bila tidak)

## Urutan bila disetujui

| Langkah | Isi |
|---|---|
| 12V | ✅ versi issboard ditanam di binary, tampil di sebelah judul dan kaki sidebar |
| 12A | ✅ rak Alat sistem: data katalog, kisi kartu, lembar rincian, lencana terpasang, rak "disarankan" — memakai job APT yang ada; sekalian progres APT dan upgrade pilihan (bagian di atas), tab Terpasang untuk alat sistem |
| 12B | ✅ rak App: format templat, formulir pasang, rahasia dibangkitkan, cek port, dataset otomatis, label asal-katalog + versi app di tab Terpasang |
| 12C | ✅ integrasi backup otomatis untuk app yang baru dipasang |
| 12D | (opsional) katalog dari GitHub Pages bertanda tangan → dipindah ke [15](15-sisa-pekerjaan.md) |

## Catatan 12A (selesai 13 Desember 2026)

- Menu **Sistem → Katalog**: tab Alat sistem (rak "Disarankan", filter
  kategori, kisi kartu, rincian di atas kisi dengan Pasang/Perbarui/Hapus)
  dan tab Terpasang (versi, `terpasang → kandidat`, Perbarui satu atau
  semua).
- Rak "Disarankan" (`hint` di katalog): `zfs` → ZFS terpasang; `disks` →
  selalu; `backup` → ada Postgres terdeteksi. Hanya yang belum terpasang dan
  punya kandidat.
- `GET /api/v1/catalog` → helper `apt.info` (dpkg-query + apt-cache policy,
  hanya baca, maks. 100 nama). Katalog divalidasi test: nama paket lolos
  `ValidPkgName`, kategori ada, teks dua bahasa lengkap.
- Upgrade pilihan: op `upgrade-some` → `apt-get install --only-upgrade`,
  maks. 500 paket, paket yang belum terpasang ditolak (`pkgsInstalled`).
  Menu Paket: kotak centang, "Pilih semua / Keamanan saja"; semua tercentang
  = `upgrade` biasa.
- Progres: `apt-get -o APT::Status-Fd=3`, baris terakhir ke
  `/run/issboard-apt-progress.json` (dihapus saat apt-get selesai),
  `job.status` apt mengirim `progress {phase, percent, pkg}` selama
  berjalan; `JobLog` menampilkan bilahnya. Hanya untuk operasi berencana
  (upgrade, full-upgrade, install, remove, upgrade-some), bukan `update`.
- Mode demo: "Jalankan" memicu job apt pura-pura 12 detik supaya bilah
  progres bisa dilihat.

## Catatan 12B (selesai 13 Desember 2026)

- Templat di `internal/catalog/apps/<id>/{compose.yaml,env}`, metadata di
  `internal/catalog/apps.go`. Immich **v3.4.2** (dari docker-compose.yml
  rilis resmi; versi dipin di compose, bukan di .env; tanpa
  `container_name`), Vaultwarden **1.37.5**. Tag diperiksa ada di registry
  saat ditulis.
- Penanda asal-katalog: `x-issboard-catalog: <id>@<versi>` di puncak
  compose (bukan label service — terbaca tanpa Docker menyala).
  `Stack.Catalog` diisi saat daftar stack dipindai.
- Pasang (`POST /api/v1/catalog/apps/install`, kelas S): nama stack belum
  ada (termasuk proyek compose eksternal), pool tersedia, port 1024–65535
  dan tidak sedang LISTEN (`/proc/net/tcp{,6}`), `.env` dirender di
  issboard dengan rahasia `crypto/rand` (A-Za-z0-9) — tidak pernah lewat
  peramban. Lalu `stack.save` + `compose up -d` (job stack).
- Data: `stack.save` menerima `subs` — dataset anak
  `<pool>/stacks/<nama>/<sub>` (recordsize per sub; Immich: `library` 1M,
  `postgres` 16K; Vaultwarden: `data`), atau folder biasa di /srv/stacks.
  Folder biasa yang sudah ada tidak ditimpa mount.
- Perbarui (`POST /api/v1/catalog/apps/update`, kelas S): compose ditulis
  ulang dengan versi templat sekarang (`.issboard-bak` untuk yang lama),
  `.env` tetap, lalu `pull` + `up`. Konfirmasi menyebut tautan catatan
  rilis — versi besar bisa butuh langkah manual.
- Tab Terpasang: kartu App (stack, versi terpasang → versi templat,
  jalan/total) di atas kartu Alat sistem.

### Terbuka

- ~~Tata letak di iss~~ → akar stack bisa diatur (lihat di bawah).
- ~~Port yang dipakai stack yang sedang **mati** tidak terdeteksi (hanya yang
  LISTEN).~~ → 14 Des 2026: Pasang juga menolak port yang dipesan container
  berhenti (`HostConfig.PortBindings` lewat socket Docker), dengan nama
  stack-nya. ~~Stack yang container-nya sudah dihapus (`down`) tetap tidak
  terlihat.~~ → 14 Des 2026: helper `stack.ports` membaca
  `compose config --format json` stack terkelola yang tanpa container, dan
  Pasang menolak port-nya ("dipesan stack X yang sedang di-down").
- ~~12C: Postgres Immich belum otomatis ditawarkan ke backup.~~ → 12C di bawah.

### 12C — app langsung masuk backup (14 Desember 2026)

Katalog → Terpasang → **Backup…** di tiap app (dari katalog maupun yang
dipasang manual):

- **Postgres** milik proyek itu (dari cache DB) → `PG_STACKS`, dump malam.
- **Berkas**: `.env`, berkas compose, dan sub folder data dari templat →
  satu sumber `<stack>-berkas`. `postgres` (sudah lewat dump) dan `cache`
  tidak ditawarkan. Sub media (recordsize 1M: `library`, `media`, `music`, …)
  tidak dicentang bawaan karena bisa jauh melebihi kuota 10 GB.
- Server menghitung daftarnya (`GET /api/v1/catalog/apps/backup`); yang
  dikirim balik hanya pilihan dari daftar itu (`POST`, kelas S). Helper
  `backup.add` menggabungkan ke `backup.env` lewat jalur simpan yang sama —
  tujuan, kunci, sandi, dan sumber lain tetap. `backup.env` yang tujuannya
  ditulis tangan dan tidak dikenali ditolak, bukan dibuang.
- Proyek yang belum dikelola (folder tidak diketahui): hanya Postgres.

### Rak App diperluas (13 Desember 2026)

17 app, tiap templat dari contoh compose/instalasi Docker **resmi** pada
tag rilis terbaru hari itu (sumber tertulis di kepala compose.yaml dan
tampil di halaman), tag image diperiksa ada di registry, dan semuanya lolos
`docker compose config` (`ISSBOARD_COMPOSE_CHECK=1 go test
./internal/catalog -run Compose`).

| Kategori | App (versi) |
|---|---|
| Foto & media | Immich v3.4.2, Jellyfin 12.4, Navidrome 0.65.0, Audiobookshelf 2.39.0 |
| Berkas & dokumen | Nextcloud 35.0.4 (Postgres 17 + Redis + cron), Paperless-ngx 3.6.0 (Postgres 18 + Valkey, OCR ind+eng), OpenCloud 9.1.2, Syncthing 2.2.0 |
| Jaringan & DNS | Pi-hole 2026.11.0, AdGuard Home v1.0.2, Nginx Proxy Manager 2.17.1, Cloudflare Tunnel 2026.12.0 |
| Pemantauan & dasbor | Uptime Kuma 2.5.13, Homepage v2.10.0 |
| Keamanan | Vaultwarden 1.37.5 |
| Rumah | Home Assistant 2026.12.2, Mealie v3.33.0, FreshRSS 1.31.0 |
| Pengembang | Portainer CE 2.45.5, Forgejo 17.0.3 |

- Model port: satu app bisa punya beberapa port; `Env` kosong = port tetap
  (DNS 53, 80/443 NPM, app jaringan host). Semua dicek bentrok — TCP dari
  `/proc/net/tcp*` (LISTEN), UDP dari `/proc/net/udp*`. Port 53 yang sudah
  dipakai diberi petunjuk systemd-resolved/dnsmasq.
- Placeholder `.env`: `{{<ENV port>}}`, `{{SECRET}}` (acak per kemunculan),
  `{{TZ}}` (zona waktu host), `{{HOST}}` (location.hostname peramban,
  divalidasi) — untuk domain tepercaya Nextcloud, Homepage, BASE_URL Mealie.
- Halaman menyebut **container yang dibuat** (dibaca dari compose templat),
  jaringan host / privileged bila ada, sumber templat, dan cara masuk
  pertama kali (akun admin otomatis → kata sandi di `.env`; wizard; atau
  akun bawaan Mealie).
- Socket Docker tidak dipasang ke app mana pun (Homepage tanpa integrasi
  Docker) — itu setara root di host.
- **Tidak masuk dulu**: Stirling-PDF v3 (compose resminya membangun dari
  sumber, image siap pakainya belum jelas), wg-easy v15 (jaringan IPv6
  khusus; Tailscale mungkin lebih cocok), *arr/unduhan.

### Akar stack pilihan dan logo (13 Desember 2026)

Keputusan pemilik: akar stack **bisa diatur**, supaya app katalog di iss
ikut pola `tank-main/prod/<app>` + `tank-main/prod/db/<app>`.

- Stack → **Akar stack**: daftar akar (`/srv/stacks`, `<pool>/stacks`, dan
  pilihan), tombol "Jadikan akar stack" untuk dataset `<pool>/<x>` yang
  ter-mount, dan "Lepas". Disimpan sebagai `stack_datasets` di
  settings.conf, hanya lewat `stack.root` (helper memeriksa dataset ada dan
  ter-mount; maks 8). Melepas tidak menyentuh isinya.
- Stack di akar pilihan terbaca seperti stack lain (`-p` = nama folder),
  jadi proyek compose yang sudah ada di `tank-main/prod/*` ikut terkelola
  begitu akarnya didaftarkan. Folder `db` di akar yang punya `<akar>/db`
  tidak dianggap stack, dan nama stack `db` ditolak di sana.
- Stack baru di akar pilihan: dataset `<akar>/<nama>` dibuat (atau dataset
  kosong yang sudah dibuat lebih dulu dipakai — pola "buat dataset dulu");
  folder/dataset yang sudah berisi ditolak.
- **Database terpisah**: bila `<akar>/db` ada, folder data 16K app
  (satu-satunya, `StackDBSub`) dibuat sebagai `<akar>/db/<nama>` dan path
  absolutnya ditulis ke `.env` sebagai `DB_DIR`; templat memakai
  `${DB_DIR:-./postgres}`. Helper memastikan mountpoint dataset itu sama
  dengan `DB_DIR`. Stack lama yang DB-nya di `./postgres` tetap di sana.
- Pasang app: pilihan Tempat = akar pilihan → `<pool>/stacks` → `/srv/stacks`,
  pratinjau dataset menyebut `<akar>/db/<nama>` untuk database.
- **Logo**: `apps/<id>/logo.svg` (Homepage: `logo.png` 128 px) dari
  homarr-labs/dashboard-icons (Apache-2.0, `apps/LOGO.md`), ditanam di
  binary dan disajikan `GET /api/v1/catalog/logo/{id}` (CSP sendiri
  `default-src 'none'; sandbox`, nosniff). Test menolak skrip, `on*`,
  `<foreignObject>`, `<image>`, dan tautan luar di SVG. Tanpa logo → inisial
  pastel.

### Katalog dan Paket (APT) jadi satu menu (13 Desember 2026)

Keputusan pemilik: dua menu digabung jadi **Katalog & paket** dengan tab
Pembaruan · Alat sistem · App · Terpasang · Cari paket. `useApt` (sec-apt.tsx)
memegang keadaan APT, rencana, dan job "apt" untuk seluruh halaman, jadi alat
sistem, pembaruan, dan cari paket berbagi satu log dan satu bilah progres.
Tab tercermin di hash (`#katalog/pembaruan`, `#katalog/cari`, …); `#apt`
lama dialihkan ke tab Pembaruan. Tanpa tab di hash, Pembaruan terbuka
sendiri bila ada pembaruan keamanan, selain itu Alat sistem.

### Temuan di iss sesudah v0.20.0 (13 Desember 2026)

- **App yang dipasang manual** (Immich v2.7.5 di `/tank-main/self/immich`)
  tidak bertanda terpasang, karena hanya stack bertanda katalog yang
  dikenali. Sekarang app juga dikenali dari **image container** milik app
  itu sendiri (image yang tag-nya `{{VERSION}}` di templat): tampil di
  Terpasang sebagai "dipasang manual" beserta versi tag image-nya, tanpa
  tombol Perbarui (compose-nya bukan milik katalog).
- **restic disarankan** padahal backup issboard di iss sudah memakai image
  Docker `restic/restic:0.18.1`. Alat dengan `Image` kini dicek ke image di
  host: lencana "lewat Docker", tidak masuk rak Disarankan, dan rinciannya
  menjelaskan bahwa paketnya hanya untuk perintah di terminal.

### Perbarui app yang dipasang manual (13 Desember 2026)

Keputusan pemilik: app manual bisa diperbarui dari Katalog → Terpasang
("Perbarui versi…"), dengan cara yang meminimalkan gagal:

- **Hanya versi image milik app** yang diubah, di tempat versinya ditulis:
  variabel `.env` (`IMMICH_VERSION`) atau tag di compose (baris itu saja,
  kutip dan komentar utuh). Compose tidak ditimpa templat; image pendamping
  (Postgres, Redis, …) tidak pernah disentuh — dibandingkan dengan templat
  dan ditandai bila beda.
- Syarat: proyeknya stack yang dikelola (akar stack atau "Kelola dari sini").
- Pemeriksaan sebelum lompat versi mayor (`App.Checks`; Immich: pgvecto.rs
  ditolak, variabel ML yang dihapus di v3 diperingatkan), panduan upgrade
  resmi, dan centang "sudah membaca". `MajorStep` (Nextcloud): satu mayor
  sekali jalan. Turun versi ditolak.
- Urutan job (`stack image-update`): tarik image baru dulu (gagal = tidak
  ada yang berubah) → `compose stop` → snapshot ZFS dataset milik stack
  (konsisten karena container mati) → salin berkas lama
  (`.issboard-pre-update-…`, pemilik dan mode dipertahankan) → tulis versi
  baru → `up -d`. Catatan di `/etc/issboard/stack-updates/<stack>.json`.
- Dataset yang di-snapshot: folder stack + bind mount container-nya, kecuali
  pool, akar stack (dan `<akar>/db`), sistem, atau yang dipakai proyek lain.
  Folder data yang tidak ikut snapshot disebut, dengan tautan **Jadikan
  dataset**; melanjutkan tanpa snapshot butuh centang tersendiri.
- **Kembalikan**: stop → `zfs rollback -r` snapshot tadi → berkas lama → up.
- Pembaruan app buatan katalog kini juga mempertahankan image pendamping
  yang sudah terpasang.
- Templat Immich memakai `postgres:18-vectorchord0.5.3` (data di
  `/var/lib/postgresql`), bukan PG14 bawaan compose resmi; v3 mendukung
  Postgres ≥14 dan VectorChord ≥0.3 <2.

Temuan di iss: database Immich ada di **folder** `/tank-main/self/db/immich`
di dalam dataset bersama `tank-main/self/db`, jadi tidak ikut snapshot.
Jadikan dataset dulu (Dataset → tank-main/self/db → Jadikan dataset) sebelum
memperbarui Immich ke v3.
- Bind mount **hanya-baca** (mis. Jellyfin `/tank-main/media:ro`) tidak
  pernah di-snapshot atau diputar balik — sebelumnya Kembalikan bisa
  memutar balik seluruh koleksi media. Tetap dihitung "dipakai" bila
  proyek lain memasangnya.
- Jellyfin 10.11 → 12: langsung (didukung rilis 12.0); langkah manual dari
  catatan rilis tampil sebagai peringatan (plugin non-bawaan, nama pengguna
  beda huruf besar/kecil, pindai ulang pustaka, klien /emby lama).
- Diuji baca-saja di iss: Jellyfin → baris 3 compose, snapshot
  `tank-main/self/jellyfin`; Immich → `IMMICH_VERSION`, database di folder
  `tank-main/self/db/immich` tidak ikut (perlu Jadikan dataset).

### OpenCloud, Portainer, Cloudflare Tunnel (13 Desember 2026)

Ditambahkan atas permintaan pemilik; ketiganya sudah dipasang manual di
iss, jadi kini dikenali dan bisa diperbarui dari tab Terpasang.

| App | Versi | Sumber |
|---|---|---|
| OpenCloud | 9.1.2 (`opencloudeu/opencloud`, bukan `-rolling`) | opencloud-compose cabang stable-9.1 |
| Portainer CE | 2.45.5 (LTS) | docs.portainer.io, instal Docker Linux |
| Cloudflare Tunnel | 2026.12.0 (`cloudflare/cloudflared`) | dokumen Cloudflare Tunnel (tunnel dengan token) |

- **Pemilik folder data**: sub boleh berakhiran `@<uid>` (`data:1M@1000`).
  Helper meng-`chown` folder/dataset yang **baru dibuat** ke uid=gid itu
  (OpenCloud berjalan sebagai 1000:1000); yang sudah ada tidak disentuh.
- **Socket Docker** (Portainer): `App.DockerSock` wajib dinyatakan bila
  compose memasang `docker.sock` — tes menolak yang tidak cocok — dan
  formulir memperingatkan "setara root, jangan dibuka ke internet".
- **Isian** (`App.Inputs`): Cloudflare Tunnel meminta token di formulir
  (kolom sandi). Dicek satu baris tanpa spasi/kutip dan berbentuk base64,
  langsung ke `.env` lewat helper, tidak dicatat dan tidak dikembalikan.
- App tanpa port (tunnel, jaringan host) boleh; tautan **Buka** hanya bila
  ada port web. Port `https` (OpenCloud, Portainer: sertifikat buatan
  sendiri) membuat tautan https.
- Rencana pembaruan manual memperingatkan tag mengambang (`lts`,
  `latest`): versi yang jalan tidak terbaca, jadi turun versi tidak bisa
  dicegah otomatis (Portainer di iss: `lts` = 2.39.5 → 2.45.5).

### Repo vendor: Tailscale (14 Desember 2026)

- `ops.VendorRepos`: daftar tertutup repo APT resmi vendor — Docker (dipindah
  ke sini dari `addDockerRepo`) dan Tailscale
  (`pkgs.tailscale.com/stable/{distro}`, kunci
  `2596A99EAAB33821893C0A79458CA832957F5868`, dicocokkan dengan keyring
  skrip resmi di iss). Kunci diunduh, sidik jari dicocokkan, baru ditulis ke
  `/etc/apt/keyrings/<id>.asc` + `sources.list.d/<id>.sources`.
- Op APT `repo` (kelas S, `POST /api/v1/apt/repo`): tambah repo lalu
  `apt update` dalam job apt. Repo yang sudah ada di sumber APT (dikenali
  dari host-nya, walau ditulis skrip vendor dengan nama lain — seperti di
  iss) tidak ditulis ulang.
- Kartu Alat sistem **Tailscale** (Jaringan, `Repo: "tailscale"`): belum ada
  repo → lencana "perlu repo" + tombol **Tambah repo Tailscale…** (konfirmasi
  menyebut alamat dan sidik jari); sesudahnya Pasang seperti alat lain.
  Login (`tailscale up`) tetap di terminal — issboard tidak menyimpan akun.
- Di iss: Tailscale 1.106.5 sudah terpasang dari repo resmi, jadi langsung
  terbaca terpasang dan pembaruannya ikut tab Terpasang.
