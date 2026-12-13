# issboard

**Dashboard kesehatan + panel kelola untuk server rumahan ZFS + Docker.**

[English](README.md) · [Rincian lengkap](docs/rincian.md)

issboard menjawab satu pertanyaan lebih dulu: *server saya baik-baik saja?* Di atas ada satu
vonis: sehat, atau beberapa hal yang perlu diurus. Vonis yang sama dikirim ke HP lewat
Telegram atau ntfy.

- **Satu binary Go di host**, bukan container. Tetap hidup walau Docker bermasalah.
- **Nol RAM saat tidak dibuka.** systemd baru menyalakannya saat halaman dibuka.
- **Tidak membangunkan disk yang tidur.** Data SMART dibaca dari cache tiap 6 jam.
- **ZFS dan Docker opsional.** Belum terpasang bukan error; issboard menawarkan pemasangannya.

## Isinya

| Lihat | Kelola (setelah login) |
|---|---|
| Pool, umur scrub, redundan atau tidak | Scrub, snapshot, dataset, zvol, batas ARC; jadikan folder biasa dataset |
| Dataset tanpa kebijakan snapshot / snapshot yang berhenti | Jalankan sanoid, buat & impor pool |
| SMART tiap disk | Tes SMART singkat/panjang |
| Container, port yang terbuka, dan image Docker beserta ukurannya | Start/stop container, stack compose, pasang Docker |
| Backup Postgres + folder (restic → R2/B2) | Atur backup, uji pulih |
| Pemakaian disk & folder | Jaringan, kunci SSH, firewall, swap, locale, update APT |
| | Pengguna Linux + sudo, 2FA (TOTP) opsional |
| | Tampilan dalam bahasa Indonesia atau Inggris |

## Pasang

Debian/Ubuntu (amd64, arm64, armhf):

```bash
cd /tmp
curl -fsSLO https://github.com/legendia93/issboard/releases/latest/download/get.sh
less get.sh        # baca dulu, skrip ini jalan sebagai root
sudo sh get.sh
```

Skripnya mencocokkan checksum, memasang `.deb`, lalu menanyakan kata sandi operator.
Buka dari komputer Anda lewat SSH tunnel:

```bash
ssh -L 9955:127.0.0.1:9955 anda@server   # lalu buka http://127.0.0.1:9955
```

Upgrade memakai perintah yang sama; config di `/etc/issboard.yaml` tidak ditimpa.

## Coba tanpa memasang

```bash
go build -o issboard .
./issboard -demo -config /dev/null       # http://127.0.0.1:9955, masuk demo / demo
```

Mode demo memakai data palsu dan tidak menyentuh sistem. Aman untuk screenshot.

## Keamanan singkat

- Bawaannya hanya loopback. Buka lewat SSH tunnel, Tailscale, atau proxy berautentikasi.
- Melihat itu terbuka; setiap aksi butuh login + token CSRF. Aksi sistem meminta kata sandi lagi.
- 2FA (TOTP) opsional. Aksi sistem bisa dibatasi hanya dari mesin ini dan Tailscale.
- issboard jalan sebagai user sendiri, bukan root. Pekerjaan root lewat helper kecil yang
  di-sandbox, dengan daftar aksi tertutup.
- issboard tidak pernah meminta, menyimpan, atau meneruskan kata sandi root.

## Membangun sendiri

```bash
go build -o issboard .                     # Go 1.26+
cd web && npm install && npm run build     # hanya kalau mengubah tampilan
./packaging/build-deb.sh                   # → dist/issboard_<versi>_<arch>.deb
```

## Selengkapnya

- [docs/rincian.md](docs/rincian.md) — alasan desain, daftar API lengkap, notifikasi
- [docs/distro.md](docs/distro.md) — distro lain, Podman, SELinux
- [docs/plan/](docs/plan/00-index.md) — rencana

Lisensi: MIT
