#!/bin/sh
# Repo apt bertanda tangan dari .deb rilis — untuk GitHub Pages.
#
#   APT_KEY_ID=<sidik jari> ./packaging/apt-repo.sh <folder-situs> dist/*.deb
#
# Folder situs berisi isi cabang gh-pages sebelumnya (kalau ada); .deb baru
# ditambahkan ke pool, hanya KEEP versi terakhir per arsitektur yang disimpan,
# lalu indeks dan tanda tangan dibuat ulang. Butuh dpkg-dev, apt-utils, gpg,
# dan kunci rahasia APT_KEY_ID di keyring gpg.
#
# Pemakai menambahkan repo dengan (lihat juga index.html yang dibuat di sini):
#   curl -fsSL https://<pemilik>.github.io/issboard/issboard.gpg -o /usr/share/keyrings/issboard.gpg
#   deb [signed-by=/usr/share/keyrings/issboard.gpg] https://<pemilik>.github.io/issboard stable main
set -eu

SITE=${1:?folder situs}
shift
[ $# -gt 0 ] || { echo "tidak ada .deb" >&2; exit 1; }
: "${APT_KEY_ID:?APT_KEY_ID kosong}"
KEEP=${KEEP:-3}
ARCHES="amd64 arm64 armhf"
URL=${APT_URL:-https://legendia93.github.io/issboard}

POOL="$SITE/pool/main/i/issboard"
mkdir -p "$POOL"
cp "$@" "$POOL/"

# Versi lama dibuang: halaman Pages bukan arsip, dan GitHub membatasi ukurannya.
for a in $ARCHES; do
  ls "$POOL"/issboard_*_"$a".deb 2>/dev/null | sort -V | head -n -"$KEEP" | xargs -r rm -f
done

cd "$SITE"
rm -rf dists
for a in $ARCHES; do
  d="dists/stable/main/binary-$a"
  mkdir -p "$d"
  dpkg-scanpackages --multiversion --arch "$a" pool /dev/null >"$d/Packages" 2>/dev/null
  gzip -9nkf "$d/Packages"
done

apt-ftparchive \
  -o APT::FTPArchive::Release::Origin=issboard \
  -o APT::FTPArchive::Release::Label=issboard \
  -o APT::FTPArchive::Release::Suite=stable \
  -o APT::FTPArchive::Release::Codename=stable \
  -o APT::FTPArchive::Release::Architectures="$ARCHES" \
  -o APT::FTPArchive::Release::Components=main \
  release dists/stable >Release.tmp
mv Release.tmp dists/stable/Release

gpg --batch --yes --local-user "$APT_KEY_ID" --clearsign -o dists/stable/InRelease dists/stable/Release
gpg --batch --yes --local-user "$APT_KEY_ID" --armor --detach-sign -o dists/stable/Release.gpg dists/stable/Release
gpg --batch --yes --export "$APT_KEY_ID" >issboard.gpg
gpg --batch --yes --armor --export "$APT_KEY_ID" >issboard.asc
FPR=$(gpg --batch --with-colons --fingerprint "$APT_KEY_ID" | awk -F: '/^fpr:/ {print $10; exit}')

touch .nojekyll
cat >index.html <<EOF
<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>issboard apt repository</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:46rem;margin:2rem auto;padding:0 1rem}pre{background:#f4f4f4;padding:.75rem;overflow-x:auto}</style>
</head><body>
<h1>issboard apt repository</h1>
<p>Debian/Ubuntu, amd64 · arm64 · armhf. After this, <code>apt upgrade</code> keeps issboard up to date.</p>
<pre>sudo curl -fsSL $URL/issboard.gpg -o /usr/share/keyrings/issboard.gpg
echo "deb [signed-by=/usr/share/keyrings/issboard.gpg] $URL stable main" \\
  | sudo tee /etc/apt/sources.list.d/issboard.list
sudo apt update &amp;&amp; sudo apt install issboard
sudo issboard -set-password</pre>
<p>Signing key fingerprint: <code>$FPR</code></p>
<p><a href="https://github.com/legendia93/issboard">Source on GitHub</a></p>
</body></html>
EOF
echo "repo apt siap di $SITE (kunci $FPR)"
