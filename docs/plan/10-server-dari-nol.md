# Fase 10 — Server dari nol

**Status: ✅ selesai dan terpasang (`v0.10.0`–`v0.17.0`); sisa kecil di
"Sisa fase 10" di bawah. Catatan lama:** 🟡 rencana disetujui 12 Desember 2026 (K1–K4 sesuai usul, lihat
bawah); 10E langkah 1–2 terbit sebagai `v0.10.0`, `get.sh` belum diuji
di VM bersih. 10B sebagian besar jadi (lihat "10B dikerjakan"), dengan
mode sudo dan model job dari 10.0. 10A, 10C, 10D, dan layar Penyiapan
ditulis (lihat bagian "… dikerjakan"), belum dipasang di host. Sisa
10.0/10C/10D/10E (TOTP, pengguna admin, NetworkManager/netplan, IPv6, repo
apt, uji VM) ditulis — lihat "Sisa fase 10 dikerjakan".** Ditulis dari
arahan pemilik server hari itu:

1. Menu **disk**: buat, ubah, hapus zpool & zvol — supaya issboard bisa dipakai
   sejak server masih kosong, bukan baru setelah ZFS disiapkan dengan tangan.
2. Alur **Docker**: pasang Docker Engine, lalu bikin container/stack.
3. **APT**: update, upgrade, cari, pasang, hapus paket.
4. **Jaringan** dan semua yang perlu disetel saat menyiapkan server dari nol.
5. **Rilis di GitHub**, supaya bisa dipasang di mesin mana pun — Linux, fokus
   Debian dan turunannya.

## Apa yang berubah dari dasar issboard

Sampai fase 9, issboard menganggap host-nya **sudah jadi**: ZFS dan Docker
sudah ada, dan tugasnya melihat lalu merawat. Fase ini membalik urutan itu:
issboard dipasang **pertama**, lalu dipakai untuk menyiapkan sisanya.

Tiga akibat yang harus diterima sadar, bukan ditemukan belakangan:

1. **Login kelola jadi setara root, tanpa sisa.** Sejak fase 8 jaminan helper
   adalah "daftar aksi tertutup, tanpa *jalankan perintah ini*". Memasang paket
   apa saja (skrip `postinst` jalan sebagai root) dan menjalankan compose apa
   saja (bisa me-mount `/`) mengakhiri jaminan itu. Daftar aksinya tetap
   tertutup, tapi isinya sekarang mencakup hal yang setara shell root.
   design.md §8 sudah memilih "batasi akses, bukan kemampuan" — fase ini
   menagih separuh pertamanya. Lihat **10.0**.
2. **Aksi bisa berjalan bermenit-menit.** Helper sekarang satu permintaan,
   batas 60 detik. `apt full-upgrade` atau build DKMS ZFS jauh lebih lama.
3. **Aksi bisa memutus jalan masuknya sendiri.** IP, firewall, dan SSH yang
   salah setel membuat server tidak terjangkau dari HP — padahal dari HP itulah
   server ini paling sering diurus.

## 10.0 — Syarat sebelum aksi sistem (dikerjakan pertama)

Sama seperti fase 7 di depan fase 8: ini bukan saran, tapi syarat.

- **Kelas S (sistem)** untuk aksi yang setara root atau bisa memutus akses:
  pasang/hapus paket, upgrade, compose stack, jaringan, firewall, SSH, buat/
  hancurkan pool, hapus isi disk.
- Kelas S meminta **kata sandi diketik ulang** (mode sudo, berlaku 10 menit),
  bukan cukup sesi yang sudah terbuka di HP yang tergeletak.
- **TOTP (2FA)** bawaan, opsional tapi dianjurkan keras saat issboard
  dijangkau lewat Cloudflare Tunnel. ✅ *K1.*
- Pilihan `system_actions_from:` di config — `any` / `loopback+tailnet`,
  bawaan `any`, dengan peringatan selama TOTP mati. ✅ *K1.*
- Kata sandi yang diketik ulang adalah **kata sandi issboard**, bukan kata
  sandi root Linux. issboard tidak pernah meminta, menyimpan, atau meneruskan
  kata sandi root.

### Kapan root dibutuhkan

**Hanya sekali, saat memasang.** Sesudah itu tidak pernah lagi, termasuk untuk
aksi sistem — itu tugas `issboard-helper`, yang sudah root lewat systemd.

| Saat | Butuh root? | Kenapa |
|---|---|---|
| memasang paket | ✅ | `apt install`, membuat user `issboard`, menyalakan unit |
| membuat kata sandi pertama | ✅ — **di dalam langkah memasang** | `/etc/issboard/auth` milik root (0640 `root:issboard`); issboard sendiri tidak bisa menulisnya, dan itu disengaja |
| membuka halaman pertama kali | ❌ | SSH tunnel sebagai user biasa ke `127.0.0.1:9955` |
| semua aksi di halaman kelola | ❌ | lewat helper; kelas S meminta kata sandi issboard diketik ulang |
| lupa kata sandi | ✅ | `issboard -set-password` lagi — sama seperti reset lewat konsol |

Dulu kata sandinya perintah root **kedua** yang disebut di akhir keluaran
pemasangan, dan langkah itulah yang paling gampang terlewat. `get.sh`
sekarang menanyakannya langsung, lewat `/dev/tty`, selagi ia memang sedang
memegang root dan terminal.

Yang **sengaja tidak** dipakai: "pengunjung pertama jadi admin" ala Portainer.
Di server yang dijangkau lewat tunnel, pengunjung pertama belum tentu
pemiliknya.

Debian yang dipasang dengan kata sandi root biasanya **tidak punya sudo**.
Jalurnya `su -` (dengan minus — tanpa itu `/usr/sbin` tidak ada di PATH dan
dpkg menolak jalan; `get.sh` membetulkan PATH-nya sendiri kalau lupa).

### Model job untuk aksi yang lama

Pola yang sudah ada di Pembersih (`aptJob` di `internal/ops/server.go`)
dijadikan umum:

- Helper menjalankan aksinya sebagai **unit sementara** lewat
  `systemd-run --unit=issboard-job-<id> --collect`, lalu langsung menjawab
  dengan id job. Argumennya tetap dirakit helper dari daftar tertutup.
- UI membaca keadaan (`systemctl show`) dan keluarannya
  (`journalctl -u issboard-job-<id> -o cat`) sampai selesai.
- Satu job APT/dpkg pada satu waktu; kunci dpkg yang sibuk dilaporkan, bukan
  ditunggu diam-diam.
- **Job selamat dari restart issboard.** Penting, karena `apt upgrade` bisa
  meng-upgrade issboard sendiri di tengah jalan.
- Tetap nol proses saat tidak dipakai: setelah job selesai, tidak ada yang
  tersisa selain catatannya di journal.

### Layar "Penyiapan"

Mesin tanpa ZFS/Docker sekarang tampil sebagai deretan error di `errors[]`.
Untuk mesin yang memang baru, itu salah bingkai. Dashboard menampilkan daftar
periksa: *ZFS belum terpasang · belum ada pool · Docker belum terpasang ·
IP masih DHCP · SSH masih menerima kata sandi …*, masing-masing menaut ke
bagian kelola yang mengurusnya. Begitu semuanya beres, daftar itu hilang dan
dashboard kembali seperti sekarang.

## 10A — APT

| Aksi | Kelas | Catatan |
|---|---|---|
| `apt-get update` | A | job; tampilkan repo yang gagal |
| daftar yang bisa di-upgrade | baca | `apt list --upgradable`, tandai paket keamanan |
| `upgrade` / `full-upgrade` | S | job; selalu **simulasi dulu** (`-s`), tampilkan yang akan dipasang/dihapus, baru konfirmasi |
| cari paket | baca | `apt-cache search` + `policy`; tanpa root |
| pasang paket | S | nama harus ada sebagai kandidat di `apt-cache policy` (daftar-putih dari sistem, bukan regex) |
| hapus paket | S | nama harus terpasang (`dpkg-query`); simulasi dulu |
| `reboot-required` | baca | dari `/var/run/reboot-required.pkgs`, menaut ke Reboot yang sudah ada |
| unattended-upgrades | B | nyala/mati + pilih keamanan saja / semua |

Aturan yang dikunci test:

- `DEBIAN_FRONTEND=noninteractive`, `--force-confold`: tidak ada dialog yang
  menunggu selamanya di unit tanpa terminal, dan berkas config yang sudah
  disunting tidak ditimpa.
- Simulasi yang menghapus paket **Essential**, `Priority: required`,
  `openssh-server`, `zfsutils-linux`, `docker*`, atau issboard sendiri
  **ditolak**, bukan cuma diberi peringatan. Satu `apt remove` yang menarik
  ikut `openssh-server` di server tanpa layar adalah perjalanan ke lokasi.
- **Repo**: daftar tertutup yang dikenal — Debian `contrib`/`non-free`,
  `backports`, repo resmi Docker. Bukan isian URL bebas: repo sembarang adalah
  jalan memasukkan paket bertanda-tangan siapa saja.

## 10B — Disk & ZFS dari nol

### Disk

Daftar disk dari `lsblk -J -O` + `/dev/disk/by-id`, dengan status per disk:
**kosong · ada partisi/tanda tangan · anggota pool · ter-mount · disk sistem**.
Status itulah yang menentukan tombol apa yang muncul.

| Aksi | Kelas | Catatan |
|---|---|---|
| pasang ZFS | S | Debian: aktifkan `contrib`, `linux-headers-$(uname -r)`, `zfs-dkms`, `zfsutils-linux` — build DKMS bermenit-menit, jadi job. Ubuntu: cukup `zfsutils-linux`. **Secure Boot** butuh pendaftaran MOK di layar fisik — dideteksi (`mokutil --sb-state`) dan disebut sebelum mulai |
| hapus tanda tangan disk (`wipefs -a`) | **C** | hanya disk berstatus "ada partisi" yang tidak ter-mount, bukan anggota pool, bukan disk sistem; konfirmasi ketik **nomor seri** disk |
| buat pool | S | pilih disk lewat by-id (bukan `sdX`, yang berubah urutan saat boot); tata letak mirror / raidz1 / raidz2 / stripe. Bawaan: `ashift=12`, `compression=lz4`, `atime=off`, `autotrim=on` untuk SSD. Stripe diberi peringatan yang sama dengan temuan "tidak redundan" yang sudah ada |
| impor / ekspor pool | S | jalan pulang setelah instal ulang OS: pool lama tinggal diimpor |
| hancurkan pool | **C** | ditolak kalau ada dataset yang dipakai container atau ter-mount sedang dipakai; konfirmasi ketik nama pool |
| properti pool | B | daftar tertutup: `autotrim`, `comment`, `autoexpand` |

### Zvol

| Aksi | Kelas | Catatan |
|---|---|---|
| buat zvol | B | `zfs create -V <ukuran> [-s] -o volblocksize=…`; induk lewat daftar-putih seperti `ds.create` |
| perbesar | B | **hanya naik.** Mengecilkan zvol memotong filesystem di dalamnya |
| properti | B | daftar `ds.set` yang ada + `volsize` |
| hapus zvol | **C** | ditolak kalau `/sys/block/zdN/holders` tidak kosong atau ter-mount; konfirmasi ketik nama |

Sengaja **belum**: menambah vdev ke pool (tidak bisa dibatalkan untuk raidz),
enkripsi native (penanganan passphrase saat boot belum dirancang), ganti disk
rusak (`zpool replace`) — yang terakhir sangat berguna dan jadi kandidat
pertama sesudah fase ini.

## 10C — Docker & stack

**Pasang Docker Engine** (S, job). Dua jalur: paket Debian (`docker.io`,
`docker-compose`, ditandatangani Debian, tanpa repo luar) atau repo resmi
Docker (`docker-ce`, `docker-compose-plugin`, versi lebih baru). Dua-duanya
ditawarkan, bawaannya paket Debian. ✅ *K3.*

Setelah terpasang, helper menulis `/etc/docker/daemon.json` dengan bawaan
yang aman untuk server:

- `log-driver: local` dengan batas ukuran — log container yang tumbuh tanpa
  batas adalah cara paling umum disk server penuh.
- `data-root` boleh dipindah ke dataset ZFS khusus (`<pool>/docker`), dipilih
  saat pemasangan, bukan dipindah belakangan.
- Menambahkan user `issboard` ke grup `docker`, seperti yang sudah diandalkan
  fase 8.

**Stack = satu proyek compose di satu folder**, bawaannya
`/srv/stacks/<nama>/compose.yaml` — dan kalau ada pool, folder itu dataset
sendiri (`<pool>/stacks/<nama>`), supaya snapshot per stack langsung bisa.

| Aksi | Kelas | Catatan |
|---|---|---|
| buat stack (sunting `compose.yaml` + `.env`) | S | divalidasi `docker compose config` sebelum disimpan |
| `up -d` / `pull` / `down` / restart | S / B | job |
| log per service | baca | `docker compose logs --tail` |
| hapus stack | **C** | `down` tanpa `-v`; folder & dataset tidak ikut dihapus |

Container per stack di halaman kelola (sudah ada sejak `89bc191`) memakai
label `com.docker.compose.project` — stack buatan issboard otomatis tampil di
sana.

## 10D — Jaringan & dasar host

Urutan di layar Penyiapan mengikuti urutan orang menyiapkan server:

| Bagian | Isi | Kelas |
|---|---|---|
| identitas | hostname (`hostnamectl`), zona waktu (`timedatectl`), sinkron NTP | B |
| jaringan | per antarmuka: DHCP / IP statis, gateway, DNS | S + **pulihkan otomatis** |
| SSH | kunci `authorized_keys`; matikan login sandi & root — **hanya kalau sudah ada satu kunci** | S + pulihkan otomatis |
| firewall | nftables: daftar port masuk yang dibuka | S + pulihkan otomatis |
| pengguna | buat user admin + grup `sudo` | S |
| pembaruan | unattended-upgrades (lihat 10A) | B |
| swap | zram atau swapfile (bukan di ZFS) | B |
| locale | `locale-gen` | B |

**Backend jaringan dideteksi, bukan diasumsikan.** Debian server memakai
ifupdown (`/etc/network/interfaces`), Debian desktop NetworkManager, Ubuntu
netplan. issboard membaca ketiganya, dan menulis lewat yang memang dipakai
host itu. Urutan dukungan tulis: ifupdown, lalu NetworkManager, lalu netplan.
✅ *K4.*

**Pulihkan otomatis** (pola `netplan try` / checkpoint Cockpit), wajib untuk
jaringan, SSH, dan firewall:

1. Simpan salinan config lama.
2. Pasang timer `systemd-run --on-active=120` yang mengembalikan salinan itu.
3. Terapkan perubahan.
4. UI menyambung lagi (ke alamat baru kalau IP berubah) dan menampilkan
   tombol **Pertahankan**. Tombol itu membatalkan timer.
5. Kalau tidak ada yang menekan dalam 2 menit — karena memang sudah tidak
   terjangkau — config lama kembali sendiri.

Firewall juga **selalu menyisakan** port SSH dan jalan masuk issboard saat
itu; aturan yang menutup keduanya ditolak di helper, bukan cuma diperingatkan
di UI.

## 10E — Rilis di GitHub

Repo `legendia93/issboard` sudah publik; yang belum ada adalah **rilis** yang
bisa dipasang orang lain tanpa Go dan Node.

1. **GitHub Actions**: `go test ./...` di tiap push; tag `v*` membangun `.deb`
   dan tarball untuk `amd64`, `arm64`, `armhf` lewat `packaging/` yang sudah
   ada, lalu mengunggahnya ke GitHub Release bersama `SHA256SUMS`.
2. **Pasang satu baris**, dengan jalur yang bisa diperiksa dulu:
   ```bash
   curl -fsSLO https://github.com/legendia93/issboard/releases/latest/download/get.sh
   less get.sh && sudo sh get.sh
   ```
   `packaging/get.sh`: mendeteksi arsitektur, mengunduh `.deb`, mencocokkan
   `SHA256SUMS`, lalu `apt install`, lalu menanyakan kata sandi (lihat
   "Kapan root dibutuhkan"). Di akhir ia mencetak cara membuka issboard
   pertama kali **tanpa** membukanya ke jaringan (SSH tunnel ke
   `127.0.0.1:9955`). Versi terbaru dibaca dari alihan `/releases/latest`,
   bukan API GitHub yang dibatasi 60 permintaan/jam per IP.
   `install.sh` di akar repo tetap untuk memasang dari sumber.
3. **Repo apt di GitHub Pages** (bertanda tangan) supaya issboard ikut
   ter-upgrade lewat fitur APT-nya sendiri. Sesudah 1–2 berjalan.
4. **Matriks uji**: Debian 12 & 13, Ubuntu 24.04, di VM bersih — bukan cuma
   di mesin ini. Fase 5 membuktikan pemasangan di mesin lain selalu menemukan
   cacat yang tidak muncul di mesin pengembangan.
5. **Bahasa**: README Inggris dengan tautan ke versi Indonesia; UI dua bahasa
   menyusul, bukan syarat rilis pertama. ✅ *K2.*

## Uji pertama `get.sh`: pc-dev, 12 Desember 2026

Debian 13 tanpa ZFS, dengan Docker, belum pernah dipasangi issboard. Pemilik
menjalankan `sudo sh get.sh` dari rilis `v0.10.0`.

**Yang bekerja:** unduh dan checksum, `apt install`, user `issboard` (+ grup
`docker`), lima unit aktif, `issboard.service` tetap `static`, pertanyaan kata
sandi di akhir, dan `/etc/issboard/auth` `0640 root:issboard`. `/api/v1/health`
200. ZFS yang tidak ada dilaporkan di `errors[]`, bukan mati.

**Cacat yang ditemukan: vonis kritis di menit pertama.** Tiga temuan kritis
di mesin yang sehat, dan satu di antaranya palsu: **"Status backup tidak
terbaca"**. `libexec/issboard-db-collect` menebak jalur skrip backup milik
host produksi, yang tertulis mati di skrip — dan tidak ada di mesin lain mana
pun. Pemeriksaan "kode bersih dari nama host" sebelum rilis hanya mencari di
berkas berekstensi, jadi skrip tanpa ekstensi itu terlewat. Diperbaiki di
0.10.1: tanpa `ISSBOARD_BACKUP_STATUS` di `/etc/issboard/db.env`, bagian backup
ditulis `off`, aturannya diam, dan kartu Backup tidak tampil. Dua temuan
kritis lainnya benar: dua container Postgres dev yang memang berhenti.

Persis pola fase 5: cacat yang tidak mungkin muncul di mesin tempat fiturnya
ditulis.

## Kelola dirombak sebelum 10A (12 Desember 2026)

Arahan pemilik setelah uji di pc-dev, dikerjakan hari itu juga:

- **Dashboard jadi bagian pertama kelola**, sejajar dengan menu lain — bukan
  tombol di bar atas. Komponen dashboard yang sama (`embedded`), tanpa kepala
  halamannya sendiri. Halaman `/` tetap ada untuk pengunjung tanpa login.
- **Menu dikelompokkan**: Ringkasan · Docker · ZFS & disk · Host · issboard.
  Kelompok baru dari fase 10 (APT, jaringan) masuk sebagai kelompok sendiri.
- **Panduan DB & backup**: apa yang dideteksi otomatis, label
  `issboard.postgres`, bentuk `status.json`, `db.env`, `PG_STACKS` — tiap
  langkah menunjukkan keadaan host itu. Di depan selama backup belum diatur,
  di belakang (terlipat) sesudahnya.
- **Panduan ZFS**: pasang, kenali disk lewat by-id, buat pool, dataset, zvol,
  sanoid, scrub, ARC. Contoh `zpool create` diisi dua disk host itu yang
  benar-benar bebas — **bukan** disk sistem: versi pertamanya menyarankan
  NVMe sistem pc-dev sebagai "disk belum masuk pool", ketahuan dari
  tangkapan layar sebelum commit. Sejak itu tiap disk diberi `in_use`
  (ter-mount, swap, holders LVM/LUKS/RAID).
- **Temuan baru `pool.devname.*`** (perhatian): anggota pool bernama `sdX` /
  `nvmeXnY`. ZFS tetap menemukan disknya lewat label, tapi nama itu bisa
  tertukar antar boot — saat mengganti disk rusak, yang dicabut bisa disk
  yang sehat. Perbaikannya `zpool export` + `zpool import -d /dev/disk/by-id`.
  ⚠️ Host yang pool-nya dibuat dengan sdX akan melihat temuan ini begitu
  upgrade.
- **Stats per container dan per app** (stack compose): CPU, RAM tanpa page
  cache, jaringan, disk, proses — angkanya dicocokkan dengan `docker stats`
  di pc-dev. Hanya diambil selama bagian Container terbuka, dan butuh sesi.
- Ikut ketemu: ubin Database di dashboard melebar keluar layar HP 360px
  (nama container tidak terpotong di sel tabel). Diperbaiki.

## 10B dikerjakan (12 Desember 2026)

Arahan pemilik: halaman "Panduan ZFS" yang berisi perintah untuk disalin
terlalu panjang untuk diikuti — **ganti dengan tombol, penjelasan satu
kalimat**. Panduan yang tersisa selalu bisa dilipat.

- **Siapkan ZFS** (menggantikan Panduan ZFS): 4 langkah bernomor — pasang ZFS
  (job + log langsung), periksa disk (kosongkan disk berpartisi; pool yang
  masih sdX dipindah ke by-id dengan satu tombol), buat pool (centang disk
  kosong, bentuk yang sah untuk jumlahnya, kapasitas & toleransi dihitung
  sebelum kirim), impor pool lama. Satu lipatan menjelaskan ZFS · pool ·
  dataset · zvol.
- **Zvol**: daftar, buat (induk, ukuran, ukuran blok, tipis/dipesan),
  perbesar (hanya naik), hapus.
- **Pool & scrub**: per pool lipatan "lepas atau hapus pool" (+ pindah ke
  by-id bila perlu).
- **Mode sudo (K1)**: aksi kelas S dijawab 403 `sudo` → dialog kata sandi →
  aksinya diulang otomatis; izin 10 menit, terikat sesi, hilang saat keluar.
- **Model job**: `systemd-run --unit=issboard-job-<nama>`; status dari
  `systemctl show`, log dari journal per InvocationID. Satu job dulu:
  `zfs-install`.
- Konfirmasi: buat pool & hancurkan pool ketik nama pool; kosongkan disk
  ketik **nomor seri** (bukan sdX).
- **Panduan Database & backup** diarahkan ulang ke backup R2 + B2 dengan
  `contrib/backup-pg-restic.sh`, yang kini ikut paket di
  `/usr/share/issboard/`.

**Backup database lewat tombol** (permintaan pemilik di hari yang sama:
"db.env tidak bisa dibuat dari kelola?"). Di Database & backup:

- Pilih **backup bawaan** (R2 dan/atau B2) atau **skrip sendiri**.
- Bawaan, 4 langkah: kunci R2/B2 + kata sandi enkripsi (bisa dibuat acak) +
  centang container → `/etc/issboard/backup.env` (root 0600, di-source bash:
  nilai disaring ketat, kata sandi dikutip — diuji dengan bash sungguhan) dan
  `db.env` otomatis; siapkan repo (pasang restic+jq, `restic init`); backup
  sekarang & uji pulih (job, log langsung); jadwal `issboard-backup.timer`
  02.30 + `issboard-backup-uji.timer` tanggal 1 — keduanya tidak di-enable
  paket, dinyalakan dari halaman.
- Skrip sendiri: cukup jalur status.json (+ opsional berkas PG_STACKS) →
  `db.env`. Host prod yang skripnya di jalur lain diatur dari sini, tanpa SSH.
- Rahasia tidak pernah kembali ke peramban, tidak masuk log audit issboard
  maupun helper (field `backup` sengaja tidak dicatat) — keduanya dikunci test.

Belum: deteksi Secure Boot sebelum memasang, properti pool/zvol, uji di VM
bersih dengan disk kosong sungguhan, layar Penyiapan, TOTP (K1).

## 10A dikerjakan (12 Desember 2026)

Bagian baru **Paket (APT)** di kelompok menu **Sistem**:

- **Pembaruan**: daftar yang bisa di-upgrade (yang keamanan diurutkan
  di atas dan diberi tanda), paket yang ditahan, kapan daftar terakhir
  diperbarui, dan peringatan `reboot-required` yang menaut ke Reboot.
  Tombol *Perbarui daftar* (A), *Upgrade…* dan *Full-upgrade…* (S).
- **Cari & pasang**: `apt-cache search` (nama persis di atas), status
  terpasang/kandidat, lalu *Pasang…* atau *Hapus…* (S).
- **Pembaruan otomatis** (B): Mati · Keamanan saja · Semua pembaruan
  stabil. Paket unattended-upgrades dipasang kalau belum ada. Yang ditulis
  hanya berkas milik issboard: `21issboard-auto-upgrades` dan
  `52issboard-unattended` (`#clear` lalu `Origins-Pattern` per distro).
  `50unattended-upgrades` milik paket tidak disentuh.
- **Komponen repo Debian** (S): contrib · non-free · non-free-firmware.
  Hanya bisa dinyalakan, dan berkas lama dicadangkan `.issboard-bak`.

Cara kerjanya:

- **Simulasi dulu, selalu.** Tombol operasi paket hanya mengambil rencana
  (`apt-get -s`, argumen persis sama dengan yang nanti dijalankan) dan
  menampilkan apa yang dipasang, di-upgrade, dan **dihapus**. *Jalankan*
  baru muncul sesudahnya. Job menyimulasikan **lagi** tepat sebelum apt
  sungguhan, karena di antaranya bisa terjadi `apt update` lain.
- **Pagar penghapusan**, diperiksa pada setiap paket yang ikut terhapus
  (termasuk yang tertarik dependensi): Essential, `Priority: required`,
  openssh-server, zfsutils-linux, zfs-dkms, `docker*`, issboard, kernel
  yang sedang berjalan, backend jaringan (ifupdown, network-manager,
  netplan.io), dan jalan masuk (cloudflared, tailscale). Hasilnya
  **ditolak**, bukan diberi peringatan. apt sendiri dijalankan tanpa
  `--allow-remove-essential`.
- **Nama paket**: harus lolos `ValidPkgName`. Akhiran `-` untuk pasang dan
  `+` untuk hapus ditolak, karena apt membacanya sebagai kebalikannya. Untuk
  pasang, nama harus punya kandidat di `apt-cache policy`. Untuk hapus, harus
  berstatus `ii` di dpkg. Maksimal 20 paket sekali jalan.
- **Satu job**: semua operasi lewat `issboard-job-apt`. Sebelum mulai,
  helper memeriksa Pembersih APT, pemasangan ZFS, penyiapan backup,
  apt-daily, dan apt-daily-upgrade. Sebaliknya, Pembersih dan pemasang ZFS
  juga menolak selama job apt berjalan. Kunci dpkg yang dipegang proses lain
  (`DPkg::Lock::Timeout=0`) dilaporkan dengan jelas.
- `DEBIAN_FRONTEND=noninteractive`, `--force-confdef --force-confold`,
  `NEEDRESTART_MODE=l`: needrestart di Ubuntu tidak boleh me-restart Docker
  (dan semua container-nya) sendiri di tengah upgrade.
- `apt update` menutup lognya dengan ringkasan **repo yang gagal**.

Sengaja **belum**: repo backports dan repo resmi Docker (masuk bersama
10C), memasang dari backports (`-t`), komponen Ubuntu (universe/multiverse),
`purge` (sisa config tetap dibuang lewat Pembersih).

Belum diuji di host atau VM sungguhan. Yang perlu dibuktikan di sana:
`apt-get -s` di dalam sandbox helper (/var hanya-baca, `Debug::NoLocking`),
upgrade yang ikut meng-upgrade issboard sendiri, dan `#clear` di
apt.conf.d terhadap `50unattended-upgrades` Debian dan Ubuntu.

## 10C dikerjakan (12 Desember 2026)

Dua bagian baru di kelompok **Docker**:

- **Siapkan Docker**, dengan dua langkah:
  1. **Pasang** (S, job `docker-install`). Pilih sumber: paket distro
     (bawaan; Debian `docker.io` + `docker-compose`, Ubuntu `docker.io` +
     `docker-compose-v2`) atau repo resmi Docker (`docker-ce` + plugin).
     Pilih juga tempat data: `/var/lib/docker` atau dataset `<pool>/docker`.
     `daemon.json` ditulis **sebelum** paket dipasang (`log-driver: local`,
     20m × 5, `data-root` bila memilih pool), hanya untuk kunci yang belum
     ada, dengan cadangan `.issboard-bak`. Untuk repo resmi, kunci yang
     diunduh dicocokkan dengan sidik jari Docker
     (`9DC8 5822 9FC7 DD38 854A E2D8 8D81 803C 0EBF CD88`, dihitung sendiri
     dari paket OpenPGP, tanpa gpg) sebelum ditulis. Di akhir, issboard
     dimasukkan ke grup docker dan dinyalakan ulang.
  2. **Periksa**: layanan, compose (plugin/v1), tempat data, log yang
     dibatasi atau tidak, dan apakah issboard anggota grup docker.
- **Stack**: daftar dari `/srv/stacks/*` dan dataset `<pool>/stacks/*`.
  Akarnya **ditemukan helper sendiri** dari sistem, tidak disimpan di
  config, jadi jalur dari luar tidak pernah dipercaya. Per stack tersedia:
  Jalankan / Perbarui image / Hapus (S), Restart / Hentikan (B), sunting
  `compose.yaml` + `.env`, dan log 200 baris. **Stack baru** dibuat sebagai
  dataset sendiri bila ada pool. Proyek compose dari folder lain tampil
  sebagai daftar, tapi tidak dikelola.

Cara kerjanya:

- Simpan selalu lewat `docker compose config -q` lebih dulu. Compose yang
  tidak sah = tidak ada yang berubah. Berkas ditaruh di
  `/etc/issboard/stacks-staging` (satu-satunya tempat helper boleh
  menulis), lalu `issboard-helper stack-install` lewat systemd-run
  memindahkannya ke folder/dataset di namespace host. Compose lama
  dicadangkan `.issboard-bak`.
- `.env` (0600) hanya dibaca lewat mode sudo dan tidak pernah masuk toast,
  riwayat, atau log audit. Menyimpan tanpa membukanya memakai `.env` yang
  lama (`keep_env`), bukan menghapusnya.
- **Hapus stack** = `down` tanpa `-v`, lalu berkas compose diganti nama.
  Folder, volume, dan dataset tetap ada.
- Satu job stack pada satu waktu (`issboard-job-stack`); pemasangan Docker
  ikut diperiksa oleh pagar dpkg 10A.
- Batas badan permintaan `stack.save` 256 KiB (aksi lain tetap 4 KiB);
  batas baca helper ikut dinaikkan.

**Ikut diperbaiki**: postinst dan `install.sh` membuat grup `docker` bila
belum ada. `issboard.service` memakai `SupplementaryGroups=docker`, dan
systemd menolak menyalakan unit yang grupnya tidak dikenal. Di server yang
belum punya Docker, issboard tidak akan pernah jalan. Ini belum ketahuan
karena pc-dev sudah punya Docker.

Sengaja **belum**: mengelola proyek compose di luar folder stack, build
image dari halaman, menerapkan `daemon.json` ke Docker yang sudah terpasang
(cukup diberi tahu caranya), dan rootless Docker.

Belum diuji di host atau VM. Yang perlu dibuktikan: `docker compose config`
di dalam sandbox helper (`DOCKER_CONFIG=/tmp/.docker`), `stack-install`
lewat systemd-run, pemasangan dari repo resmi di Debian 13 dan Ubuntu 24.04,
dan issboard yang tersambung lagi sesudah `try-restart`.

## 10D dikerjakan (12 Desember 2026)

Empat bagian baru di kelompok **Sistem**:

- **Nama & waktu** (B): hostname (`hostnamectl`, baris `127.0.1.1` di
  `/etc/hosts` ikut diganti), zona waktu (dicocokkan dengan
  `timedatectl list-timezones`), dan sinkron NTP.
- **Jaringan** (S + pulihkan otomatis): per antarmuka DHCP atau IP statis
  (IPv4/prefix 8–30, gateway harus di subnet yang sama, maks. 3 DNS).
  Backend dideteksi: ifupdown, NetworkManager, netplan, systemd-networkd.
  **Yang ditulis baru ifupdown**, dan hanya blok `iface X inet` miliknya.
  Blok `inet6`, komentar, dan baris lain tidak disentuh. Antarmuka yang
  diatur backend lain, atau yang ditulis di `interfaces.d`, tampil tanpa
  tombol.
- **SSH**: tambah/hapus kunci `authorized_keys` per pengguna login (S,
  tanpa timer; kunci DSA dan kunci berisi opsi ditolak, folder `.ssh`
  bertaut simbolik ditolak). Cara masuk (S + pulihkan otomatis) ditulis ke
  drop-in `sshd_config.d/00-issboard.conf`: login sandi, root
  (`prohibit-password`/`no`/`yes`). Mematikan login sandi **ditolak di
  helper** kalau belum ada satu pun kunci untuk pengguna sudo atau root.
  `sshd -t` dulu, baru reload.
- **Firewall** (S + pulihkan otomatis): tabel nftables sendiri `inet
  issboard` di `/etc/issboard/firewall.nft`, di-include dari
  `/etc/nftables.conf`. Kebijakan drop untuk masuk, kecuali established,
  lo, ICMP, opsi "semua dari tailscale0", dan port yang dibuka. Port SSH
  (dari `sshd -T`) dan port `issboard.socket` **selalu disertakan helper**,
  apa pun isi permintaannya. `nft -c` dulu. Kalau ada ufw/firewalld,
  halaman memperingatkan.

**Pulihkan otomatis** sesuai rencana: berkas yang akan diubah disalin ke
`/etc/issboard/checkpoint` (manifest 0640 root:issboard), lalu timer
transien `issboard-revert` (`--on-active=120`) dipasang **sebelum**
perubahan. Kalau timer gagal, perubahan dibatalkan. Hanya satu checkpoint
pada satu waktu. Spanduk hitung mundur tampil di semua bagian Kelola,
dengan tombol **Pertahankan** dan **Pulihkan sekarang**, serta tautan ke
alamat baru bila IP berganti. Pertahankan menghentikan timer dulu, baru
menghapus salinan. Perubahan jaringan, SSH, dan firewall jalan sebagai job
`issboard-job-net`. Kalau job gagal di tengah, salinan langsung
dikembalikan.

Subperintah helper baru: `revert` (dipanggil timer) dan `host` (kunci SSH
dan hostname, lewat systemd-run, karena `/home`, `/root`, dan `/etc/hosts`
tidak terlihat dari sandbox).

Sengaja **belum**: menulis lewat NetworkManager/netplan, IPv6, membuat user
admin + grup sudo, dan layar Penyiapan (daftar centang dari nol). TOTP
(10.0) juga belum. Swap dan locale menyusul di hari yang sama (bawah).

**Swap & locale** (B, job `issboard-job-base`):

- **Swap**: zram lewat `systemd-zram-generator` (paket dipasang bila
  belum ada; setengah RAM, maks. 4 GiB, zstd, prioritas 100). issboard
  hanya menulis dan menghapus `zram-generator.conf` buatannya sendiri
  (penanda `# dikelola issboard`). Swapfile `/swapfile` 1–64 GiB, hanya
  di root ext4/xfs, menyisakan 2 GiB ruang kosong, lalu dicatat di
  `/etc/fstab`. Root di ZFS atau btrfs ditolak dengan anjuran zram. Hapus =
  `swapoff`, baris fstab dibuang, lalu berkasnya dihapus. Ditolak kalau
  isinya kira-kira tidak muat di RAM. `swapoff` yang gagal tidak menghapus
  apa pun.
- **Locale**: daftar dari `/usr/share/i18n/SUPPORTED` (UTF-8 saja, plus
  `C.UTF-8`). Paket `locales` dipasang bila belum ada. Debian membuka
  baris di `/etc/locale.gen` lalu menjalankan `locale-gen`, Ubuntu
  menjalankan `locale-gen <nama>`. "Jadikan bawaan" = `update-locale
  LANG=…`, berlaku untuk login berikutnya. Halaman memperingatkan kalau
  LANG bawaan belum dibuat (sumber `perl: warning: Setting locale
  failed`).

Belum diuji di host: zram di Debian 13 dan Ubuntu 24.04, dan `fallocate`
di xfs.

Belum diuji di host atau VM. Yang perlu dibuktikan: `ifdown`/`ifup` lewat
job tanpa memutus sesi lebih dari sesaat, timer revert yang benar-benar
mengembalikan IP lama saat alamat baru tak terjangkau, `sshd -T` di dalam
sandbox, dan nftables yang tetap aktif setelah reboot.

## Layar Penyiapan dikerjakan (12 Desember 2026)

**ZFS dan Docker yang tidak ada bukan lagi error.** Tiap komponen punya
tiga keadaan, dihitung collector (jadi dashboard dan notifikasi agent
sepakat):

| Keadaan | Artinya | Akibat |
|---|---|---|
| `on` | terpasang (ZFS: `/dev/zfs` atau `zpool`; Docker: socket atau `dockerd`) | dibaca seperti biasa; rusak = error |
| `missing` | belum terpasang | tidak dibaca, tidak ada error; menu tinggal "Siapkan …"; dashboard menampilkan ubin Penyiapan |
| `off` | `use_zfs: off` / `use_docker: off` | tidak dibaca; seluruh menunya hilang |

Docker yang `dockerd`-nya ada tapi socket-nya hilang tetap `on`, jadi
tetap error: itu Docker yang mati, bukan yang tidak dipakai. Cache DB
(container Postgres) hanya dibaca bila Docker `on`. Podman lewat
`docker_socket` terhitung `on` karena socket-nya ada.

**Kelola → Penyiapan**: daftar centang ZFS, pool, Docker, jam (NTP), IP
statis, SSH hanya kunci, firewall, swap, locale. Tiap butir punya tombol ke
bagiannya dan **Lewati** (ZFS/Docker: **Tidak dipakai**). Yang beres dan
yang dilewati dilipat di bawah, yang dilewati bisa dikembalikan. Pilihan
disimpan di `settings.conf` (`use_zfs`, `use_docker`, `setup_skip`) lewat
endpoint pengaturan yang sudah ada. Melewati butir tidak mengubah apa pun
di server.

Belum: pengguna admin + sudo dan TOTP sebagai butir Penyiapan (keduanya
belum ada fiturnya), dan Podman (keputusan 12 Desember: menyusul).

## Disk & folder dikerjakan (12 Desember 2026)

Dua hal untuk data yang bukan dataset ZFS:

- **Filesystem** (ext4, xfs, btrfs, f2fs, vfat, exfat, ntfs): ukuran,
  terpakai (seperti `df` Use%), sisa, dan inode, dibaca langsung lewat
  `statfs`, tanpa root. Bind mount (Docker memasang banyak) dihitung sekali
  per device. Temuan `fs.full.*` muncul di 85% (warn) dan 95% (crit), dan
  `fs.inode.*` di 90% inode terpakai. Di dashboard, ubin Filesystem
  menggantikan Pool kalau ZFS tidak ada, atau tampil paling akhir kalau ada.
- **Folder yang dipantau** (`watch_dirs`, maks. 20, diatur di Kelola →
  Disk & folder). Ukurannya dihitung `issboard-helper dirs` lewat
  `issboard-dirs.service` (root, Nice 19, I/O idle, ProtectSystem=strict,
  tanpa jaringan): tiap malam ±04:40 (`issboard-dirs.timer`) dan saat
  **Hitung sekarang** ditekan. **Tidak pernah saat halaman dibuka**, karena
  menghitung membangunkan HDD. Hasilnya `/var/cache/issboard/dirs.json`:
  ukuran di disk (blok, hardlink sekali), jumlah berkas, dan 10 isi
  terbesar. Tiap subfolder bisa dipantau dengan satu klik. Penghitungan
  menyeberang ke ext4/xfs/btrfs/zfs dan sejenisnya, tapi melewati overlay
  Docker, tmpfs, proc, dan sejenisnya (dicatat sebagai "mount yang
  dilewati"). Batas waktu satu putaran 20 menit.
- Isi berkas tidak pernah dibaca. Daftar folder hanya lewat
  `/api/v1/dirs`, yang perlu login, karena nama isi folder (misalnya
  `/home`) bukan untuk dashboard baca yang terbuka. `watch_dirs` adalah
  satu-satunya kunci jalur yang boleh diatur dari halaman. Jalurnya divalidasi
  di halaman dan sekali lagi oleh helper: absolut dan rapi, bukan `/`, dan
  bukan `/proc`, `/sys`, `/dev`, atau `/run`.

Belum diuji di host: lama satu putaran di pool HDD besar, dan unit
`ProtectHome=read-only` membaca `/home`.

## Sisa fase 10 dikerjakan (12 Desember 2026)

- **TOTP opsional + `system_actions_from`** (10.0, K1): Kelola → Keamanan.
  Rinciannya di [07-autentikasi](07-autentikasi.md).
- **Pengguna admin** (10D): Kelola → Pengguna — buat pengguna Linux (sandi,
  sudo, kunci SSH opsional), beri/cabut sudo; tombol pasang paket `sudo`
  kalau belum ada. Butir Penyiapan "Ada pengguna admin selain root".
- **Jaringan lewat NetworkManager dan netplan** (10D, K4) + **IPv6** di
  ketiga backend: Otomatis (RA/SLAAC) atau statis (gateway boleh `fe80::1`),
  atau dibiarkan. NetworkManager: hanya profil di
  `/etc/NetworkManager/system-connections`, lewat `nmcli connection modify`
  lalu `device reapply`. netplan: `netplan set` (menyunting berkas tempat
  antarmuka didefinisikan) lalu `netplan apply`; antarmuka dengan rute
  tambahan atau kunci rute lanjutan ditolak. Checkpoint 2 menit yang sama
  untuk ketiganya. Firewall menerima balasan DHCPv6 (udp 546 dari fe80::/10).
  ⚠️ NetworkManager dan netplan belum dicoba di mesin sungguhan — hanya
  perakit argumennya yang diuji.
- **Docker** (10C): proyek compose di folder lain bisa **dikelola dari
  sini** (`compose_dirs`; hanya folder yang disebut Docker sebagai
  working_dir proyek compose) — jalankan, perbarui, log, sunting, lepas.
  Dijalankan tanpa `-p`, jadi nama proyeknya tetap seperti saat dijalankan
  manual. **Batasi log** untuk Docker yang sudah terpasang: daemon.json
  (json-file diberi max-size, driver lain dibiarkan), restart Docker,
  container yang tadi jalan dinyalakan lagi; gagal start = daemon.json lama
  dikembalikan.
- **Secure Boot** dibaca dari efivars sebelum memasang ZFS. Debian + Secure
  Boot menyala = peringatan di tombol pasang (modul DKMS harus didaftarkan
  lewat MOK di layar fisik); Ubuntu (modul bertanda tangan) tidak.
- **Repo apt** (10E-3): `packaging/apt-repo.sh` + langkah di workflow rilis,
  ke GitHub Pages. Butuh secret `APT_GPG_KEY` dari pemilik repo — lihat
  [04-distribusi](04-distribusi.md). `get.sh` mendaftarkan repo itu kalau ada.
- **Matriks uji VM** (10E-4): `packaging/vm-test.sh <image> <deb>` — cloud
  image resmi + QEMU/KVM tanpa root, cloud-init lewat HTTP. Menguji pasang,
  socket, status tanpa error, login, helper, sudo, membuat pengguna admin,
  dan (DOCKER=1) pasang Docker lewat job. Temuan pertamanya: cache SMART
  baru terisi 10 menit setelah boot, jadi mesin yang baru dipasang langsung
  menampilkan error — sekarang postinst mengisinya sekali. Temuan kedua
  (Ubuntu 24.04): kernel Ubuntu membawa modul ZFS, jadi `/dev/zfs` ada walau
  zfsutils-linux belum terpasang → dulu terbaca "ZFS terpasang" + error.
  Sekarang ZFS dianggap terpasang hanya kalau `zpool` ada.
  Hasil 12 Desember 2026 (amd64, KVM): Debian 12 ✓, Debian 13 ✓,
  Ubuntu 24.04 ✓ — Debian 12/13 dan Ubuntu juga pasang Docker lewat job ✓.
  Belum: Ubuntu 22.04, arm64, pasang ZFS (DKMS), jaringan NM/netplan.
- **README** Inggris yang ringkas + `README.id.md`; isi README lama pindah ke
  [rincian](../rincian.md) (K2). UI dua bahasa menyusul di `v0.17.0` (bawah).

## Sesudah fase 10 (13 Desember 2026)

- `v0.16.0` — **backup bawaan** pindah ke mesin Go (`internal/backup`):
  Postgres + folder → R2/B2 lewat restic biner atau Docker, retensi, uji pulih
  yang mencocokkan baris tiap tabel, kabar lewat bot issboard, ping
  healthchecks. Skrip backup lama di repo app dihapus.
- `v0.17.0` — **Docker → Image** (daftar semua image + ukuran, hanya baca;
  hapus tetap lewat Pembersih), butir **backup** di Penyiapan (menu Backup
  tetap ada tanpa Docker), dan **UI dua bahasa** EN/ID (`tr(id, en)`, temuan
  membawa `title_en`/`detail_en`). Galat server, log job, dan notifikasi
  sengaja tetap Indonesia — keputusan pemilik: cukup sampai di sini.

## Sisa fase 10

| | Butir |
|---|---|
| ✅ | 10.0 kelas S, mode sudo, model job, Penyiapan, TOTP |
| ✅ | 10A APT · 10B disk/ZFS/zvol · 10C Docker & stack · 10D jaringan, SSH, firewall, pengguna, swap, locale |
| ✅ | 10E rilis GitHub, `get.sh`, repo apt, matriks VM (Debian 12/13, Ubuntu 24.04) |
| ✅ | README EN + ID, UI dua bahasa |
| ⬜ | Uji VM: Ubuntu 22.04, arm64, pasang ZFS (DKMS), jaringan NetworkManager/netplan di mesin sungguhan |
| ⬜ | Host sungguhan memakai repo apt issboard (sekarang masih `apt install ./*.deb` manual) |
| ⬜ | Belum terbukti di host: lama satu putaran `dirs` di pool HDD besar, `/home` dengan `ProtectHome=read-only` |
| ⬜ | Podman (ditunda), `zfs rollback`, menambah vdev, enkripsi native |

## Urutan

| Langkah | Isi | Bergantung pada |
|---|---|---|
| 1 | 10.0 — kelas S, mode sudo, model job, layar Penyiapan | — |
| 2 | 10E 1–2 — Actions + rilis + `install.sh` | — (bisa paralel dengan 1) |
| 3 | 10A — APT | 1 |
| 4 | 10B — disk, pasang ZFS, pool, zvol | 1, 3 (pasang ZFS lewat APT) |
| 5 | 10C — Docker & stack | 1, 3, sebaiknya 4 |
| 6 | 10D — jaringan & dasar host | 1 |
| 7 | 10E 3–5 — repo apt, matriks uji, bahasa | 2 |

Tiap langkah dipasang di host sungguhan **dan** di satu VM Debian bersih
sebelum langkah berikutnya — fitur "dari nol" yang hanya diuji di mesin yang
sudah jadi belum teruji sama sekali.

## Keputusan (disetujui 12 Desember 2026)

- **K1 — pengaman aksi sistem.** Mode sudo (ketik ulang kata sandi issboard)
  wajib untuk kelas S; TOTP opsional tapi disarankan di layar; kelas S
  bawaannya boleh dari mana saja, dengan peringatan selama TOTP mati.
- **K2 — bahasa rilis publik.** README Inggris + tautan ke versi Indonesia;
  UI dua bahasa menyusul.
- **K3 — sumber Docker.** Dua-duanya ditawarkan, bawaan paket Debian.
- **K4 — backend jaringan.** ifupdown, lalu NetworkManager, lalu netplan.
