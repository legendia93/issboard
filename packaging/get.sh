#!/bin/sh
# Pemasang dari GitHub Release — untuk server yang belum punya apa-apa.
#
# Tidak butuh Go, Node, git, atau sudo. Cukup root, curl (atau wget), dan apt.
#
#   curl -fsSLO https://github.com/legendia93/issboard/releases/latest/download/get.sh
#   less get.sh             # baca dulu: skrip ini jalan sebagai root
#   sudo sh get.sh          # atau, di Debian tanpa sudo:  su -   lalu  sh get.sh
#
# Pilihan lewat variabel lingkungan:
#   ISSBOARD_VERSION=1.2.3  versi tertentu (bawaan: rilis terbaru)
#   ISSBOARD_NO_PASSWORD=1  jangan tanya kata sandi di akhir
#   ISSBOARD_NO_APT=1       jangan daftarkan repo apt issboard
set -eu

REPO="legendia93/issboard"

say() { printf '%s\n' "$*"; }
die() { printf 'GAGAL: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" = 0 ] || die "jalankan sebagai root: sudo sh get.sh  (atau su -  lalu sh get.sh)"

# `su` tanpa tanda minus mempertahankan PATH user biasa, yang di Debian tidak
# memuat /usr/sbin. dpkg lalu menolak jalan ("PATH should include
# /usr/local/sbin, /usr/sbin and /sbin") — pesan yang tidak menyebut su sama
# sekali. Lebih baik dibereskan di sini daripada membingungkan di tengah apt.
case ":$PATH:" in *:/usr/sbin:*) ;; *) PATH="/usr/local/sbin:/usr/sbin:/sbin:$PATH"; export PATH ;; esac

command -v apt-get >/dev/null 2>&1 || die "apt-get tidak ada. Distro non-Debian: pakai tarball dari halaman rilis dan install.sh di dalamnya."
[ -d /run/systemd/system ] || die "systemd tidak berjalan. issboard bergantung pada socket activation systemd."

ARCH=$(dpkg --print-architecture)
case "$ARCH" in
  amd64|arm64|armhf) ;;
  *) die "arsitektur $ARCH belum ada paket rilisnya (ada: amd64, arm64, armhf)" ;;
esac

if command -v curl >/dev/null 2>&1; then
  fetch() { curl -fsSL --retry 3 -o "$2" "$1"; }
  fetch_url() { curl -fsSLI -o /dev/null -w '%{url_effective}' "$1"; }
elif command -v wget >/dev/null 2>&1; then
  fetch() { wget -q -O "$2" "$1"; }
  fetch_url() { wget -q --max-redirect=5 -S --spider "$1" 2>&1 | sed -n 's/^ *[Ll]ocation: *//p' | tail -1 | tr -d '\r'; }
else
  die "butuh curl atau wget:  apt-get install curl"
fi

VERSION="${ISSBOARD_VERSION:-}"
if [ -z "$VERSION" ]; then
  # Mengikuti alihan /releases/latest, bukan memanggil API GitHub: API
  # dibatasi 60 permintaan/jam per IP tanpa token, dan server di belakang
  # CGNAT berbagi IP itu dengan banyak orang lain.
  url=$(fetch_url "https://github.com/$REPO/releases/latest") || die "tidak bisa menjangkau github.com"
  VERSION=${url##*/tag/}
  [ "$VERSION" != "$url" ] || die "belum ada rilis di github.com/$REPO"
fi
VERSION=${VERSION#v}
BASE="https://github.com/$REPO/releases/download/v$VERSION"
DEB="issboard_${VERSION}_${ARCH}.deb"

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT INT TERM
# apt membuka berkas lokal sebagai user _apt; folder mktemp 0700 milik root
# membuatnya mengeluh "unsandboxed download" walau tetap jalan.
chmod 0755 "$TMP"

say "==> mengunduh issboard $VERSION ($ARCH)"
fetch "$BASE/$DEB" "$TMP/$DEB" || die "gagal mengunduh $BASE/$DEB"
fetch "$BASE/SHA256SUMS" "$TMP/SHA256SUMS" || die "gagal mengunduh SHA256SUMS"

say "==> mencocokkan checksum"
( cd "$TMP" && grep " $DEB\$" SHA256SUMS | sha256sum -c --status ) \
  || die "checksum $DEB tidak cocok — berkasnya rusak atau bukan dari rilis ini"

say "==> memasang paket"
chmod 0644 "$TMP/$DEB"
DEBIAN_FRONTEND=noninteractive apt-get install -y "$TMP/$DEB"

# Repo apt (GitHub Pages): kalau sudah ada, didaftarkan supaya `apt upgrade`
# — dan halaman Paket di issboard — ikut memperbarui issboard. Tanda tangan
# repo diperiksa apt sendiri saat update. ISSBOARD_NO_APT=1 untuk melewati.
APT_URL="https://legendia93.github.io/issboard"
if [ -z "${ISSBOARD_NO_APT:-}" ] && [ ! -f /etc/apt/sources.list.d/issboard.list ] \
  && fetch "$APT_URL/dists/stable/InRelease" "$TMP/InRelease" 2>/dev/null \
  && fetch "$APT_URL/issboard.gpg" "$TMP/issboard.gpg" 2>/dev/null; then
  install -m 0644 "$TMP/issboard.gpg" /usr/share/keyrings/issboard.gpg
  echo "deb [signed-by=/usr/share/keyrings/issboard.gpg] $APT_URL stable main" >/etc/apt/sources.list.d/issboard.list
  say "==> repo apt issboard ditambahkan — versi berikutnya datang lewat apt upgrade"
fi

# Kata sandi ditanyakan di sini, bukan disuruh dijalankan belakangan: ini satu-
# satunya saat pemasangan yang memang sedang memegang root dan terminal. Tanpa
# kata sandi, halaman kelola terkunci — dan menyuruh orang menjalankan perintah
# root kedua adalah langkah yang paling sering terlewat.
if [ ! -f /etc/issboard/auth ] && [ -z "${ISSBOARD_NO_PASSWORD:-}" ]; then
  if [ -r /dev/tty ] && [ -w /dev/tty ]; then
    say ""
    say "==> kata sandi operator untuk halaman kelola (user: admin, minimal 10 karakter)"
    # stdin skrip ini bisa saja pipa (curl | sh); kata sandi selalu dari terminal.
    until issboard -set-password </dev/tty; do
      say "    coba lagi, atau Ctrl-C lalu jalankan nanti:  issboard -set-password"
    done
  else
    say ""
    say "Tidak ada terminal untuk menanyakan kata sandi. Jalankan nanti sebagai root:"
    say "  issboard -set-password"
  fi
fi

HOST=$(hostname -f 2>/dev/null || hostname)
say ""
say "Selesai: issboard $VERSION."
say ""
say "issboard hanya mendengarkan 127.0.0.1:9955 — sengaja, supaya halaman kelola"
say "tidak terbuka ke jaringan sebelum Anda memutuskannya. Dari laptop/HP:"
say ""
say "  ssh -L 9955:127.0.0.1:9955 <user>@$HOST"
say "  lalu buka http://127.0.0.1:9955"
say ""
say "Mulai sekarang semua pengaturan lewat halaman kelola; tidak perlu root lagi."
