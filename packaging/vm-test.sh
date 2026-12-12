#!/bin/sh
# Uji pasang di VM bersih (QEMU/KVM + cloud image resmi), tanpa root di host.
#
#   ./packaging/vm-test.sh debian13 dist/issboard_<versi>_amd64.deb
#   DOCKER=1 ./packaging/vm-test.sh ubuntu2404 dist/…deb   # + pasang Docker lewat halaman
#
# Image: debian12 · debian13 · ubuntu2204 · ubuntu2404. Image diunduh sekali
# ke ~/.cache/issboard-vm dan dicocokkan checksum-nya; VM-nya memakai lapisan
# sementara, jadi image tidak pernah berubah. cloud-init diberi config lewat
# HTTP dari host (NoCloud-net), jadi tidak butuh pembuat ISO.
#
# Yang diuji lewat API, persis seperti halaman kelola: socket menyala, status
# tanpa error (ZFS/Docker "missing" bukan error), login, helper menjawab, sudo,
# membuat pengguna admin, dan (DOCKER=1) job pasang Docker sampai selesai.
set -eu

NAME=${1:?image: debian12 debian13 ubuntu2204 ubuntu2404}
DEB=${2:?jalur .deb amd64}
[ -f "$DEB" ] || { echo "tidak ada $DEB" >&2; exit 1; }
command -v qemu-system-x86_64 >/dev/null || { echo "butuh qemu-system-x86_64" >&2; exit 1; }

case "$NAME" in
  debian12) URL=https://cloud.debian.org/images/cloud/bookworm/latest/debian-12-genericcloud-amd64.qcow2 SUMS=SHA512SUMS SUM=sha512sum ;;
  debian13) URL=https://cloud.debian.org/images/cloud/trixie/latest/debian-13-genericcloud-amd64.qcow2 SUMS=SHA512SUMS SUM=sha512sum ;;
  ubuntu2204) URL=https://cloud-images.ubuntu.com/jammy/current/jammy-server-cloudimg-amd64.img SUMS=SHA256SUMS SUM=sha256sum ;;
  ubuntu2404) URL=https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img SUMS=SHA256SUMS SUM=sha256sum ;;
  *) echo "image tidak dikenal: $NAME" >&2; exit 1 ;;
esac

CACHE=${XDG_CACHE_HOME:-$HOME/.cache}/issboard-vm
mkdir -p "$CACHE"
IMG="$CACHE/$(basename "$URL")"
if [ ! -f "$IMG" ]; then
  echo "==> mengunduh $(basename "$URL")"
  curl -fL --retry 3 -o "$IMG.part" "$URL"
  curl -fsSL -o "$CACHE/$NAME.$SUMS" "$(dirname "$URL")/$SUMS"
  want=$(grep "[ *]$(basename "$URL")\$" "$CACHE/$NAME.$SUMS" | awk '{print $1}')
  got=$($SUM "$IMG.part" | awk '{print $1}')
  [ -n "$want" ] && [ "$want" = "$got" ] || { echo "checksum image tidak cocok" >&2; rm -f "$IMG.part"; exit 1; }
  mv "$IMG.part" "$IMG"
fi

W=$(mktemp -d)
QPID="" HPID=""
cleanup() {
  [ -n "$QPID" ] && kill "$QPID" 2>/dev/null || true
  [ -n "$HPID" ] && kill "$HPID" 2>/dev/null || true
  rm -rf "$W"
}
trap cleanup EXIT INT TERM

qemu-img create -q -f qcow2 -F qcow2 -b "$IMG" "$W/disk.qcow2" 12G 2>/dev/null \
  || qemu-img create -q -f qcow2 -F raw -b "$IMG" "$W/disk.qcow2" 12G
ssh-keygen -q -t ed25519 -N '' -f "$W/key"
mkdir "$W/seed"
cat >"$W/seed/user-data" <<EOF
#cloud-config
hostname: uji-vm
users:
  - name: uji
    sudo: ALL=(ALL) NOPASSWD:ALL
    shell: /bin/bash
    ssh_authorized_keys: [$(cat "$W/key.pub")]
EOF
printf 'instance-id: issboard-uji-%s\nlocal-hostname: uji-vm\n' "$(date +%s)" >"$W/seed/meta-data"
: >"$W/seed/vendor-data"

free_port() { python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])'; }
HP=$(free_port)
SP=$(free_port)
python3 -m http.server --bind 127.0.0.1 --directory "$W/seed" "$HP" >/dev/null 2>&1 &
HPID=$!

echo "==> menyalakan $NAME (ssh di 127.0.0.1:$SP)"
qemu-system-x86_64 -enable-kvm -cpu host -m 2048 -smp 2 -nographic \
  -drive file="$W/disk.qcow2",if=virtio \
  -netdev user,id=n0,hostfwd=tcp:127.0.0.1:"$SP"-:22 -device virtio-net-pci,netdev=n0 \
  -smbios type=1,serial="ds=nocloud-net;s=http://10.0.2.2:$HP/" \
  >"$W/console.log" 2>&1 &
QPID=$!

SSH="ssh -q -i $W/key -p $SP -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=5 uji@127.0.0.1"
i=0
until $SSH true 2>/dev/null; do
  i=$((i + 1))
  [ $i -lt 90 ] || { echo "VM tidak bisa di-ssh setelah 3 menit; konsol:" >&2; tail -30 "$W/console.log" >&2; exit 1; }
  sleep 2
done
$SSH 'cloud-init status --wait >/dev/null 2>&1 || true'
scp -q -i "$W/key" -P "$SP" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$DEB" uji@127.0.0.1:/tmp/issboard.deb

echo "==> memasang & menguji di dalam VM"
# shellcheck disable=SC2016
rc=0
$SSH "sudo DOCKER=${DOCKER:-} sh -s" <<'EOS' || rc=$?
set -u
fail=0
ok() { printf '  ✓ %s\n' "$1"; }
no() { printf '  ✗ %s\n' "$1"; fail=1; }
check() { d=$1; shift; if "$@" >/dev/null 2>&1; then ok "$d"; else no "$d"; fi; }

. /etc/os-release; echo "  $PRETTY_NAME · kernel $(uname -r)"
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq >/dev/null 2>&1
check "paket terpasang" apt-get install -y -qq /tmp/issboard.deb
PW=kata-sandi-uji-vm-1
printf '%s\n%s\n' "$PW" "$PW" | issboard -set-password >/dev/null 2>&1 && ok "kata sandi operator" || no "kata sandi operator"
check "issboard.socket aktif" systemctl is-active issboard.socket
check "issboard-helper.socket aktif" systemctl is-active issboard-helper.socket
check "issboard.service TIDAK di-enable" sh -c '[ "$(systemctl is-enabled issboard.service 2>/dev/null)" != enabled ]'

B=http://127.0.0.1:9955
J=/tmp/jar
H="-H Content-Type:application/json -H Origin:$B"
j() { python3 -c "import json,sys;d=json.load(sys.stdin);print($1)"; }
check "health" curl -fsS $B/api/v1/health
# Cache SMART pertama diisi postinst (--no-block): beri waktu sebentar.
i=0; while [ ! -f /var/cache/issboard/smart.json ] && [ $i -lt 30 ]; do sleep 1; i=$((i + 1)); done
st=$(curl -fsS $B/api/v1/status)
echo "$st" | j "d.get('components')" | sed 's/^/  komponen: /'
[ "$(echo "$st" | j "len(d.get('errors') or [])")" = 0 ] && ok "status tanpa error" || { no "status tanpa error"; echo "$st" | j "d.get('errors')"; }

curl -fsS -c $J $H -d "{\"user\":\"admin\",\"password\":\"$PW\"}" $B/api/v1/login >/dev/null && ok "login" || no "login"
CSRF=$(curl -fsS -b $J $B/api/v1/session | j "d.get('csrf','')")
sys=$(curl -fsS -b $J $B/api/v1/system)
[ "$(echo "$sys" | j "d.get('hostname')")" = "uji-vm" ] && ok "helper menjawab (hostname)" || { no "helper menjawab"; echo "$sys" | head -c 400; }
curl -fsS -b $J -c $J $H -H "X-CSRF-Token: $CSRF" -d "{\"password\":\"$PW\"}" $B/api/v1/sudo >/dev/null && ok "sudo" || no "sudo"
act() { curl -sS -b $J $H -H "X-CSRF-Token: $CSRF" -d "$2" "$B$1"; }
r=$(act /api/v1/system/users '{"name":"admin2","password":"sandi-admin2-uji","sudo":true,"key":""}')
id -nG admin2 2>/dev/null | grep -qw sudo && ok "buat pengguna admin + sudo" || { no "buat pengguna admin"; echo "  $r"; }
r=$(act /api/v1/system/users/sudo '{"user":"admin2","sudo":false}')
echo "$r" | grep -q 'satu-satunya' && ok "sudo terakhir tidak bisa dicabut" || { id -nG admin2 | grep -qw sudo && no "cabut sudo: $r" || ok "cabut sudo (ada admin lain)"; }

if [ -n "${DOCKER:-}" ]; then
  act /api/v1/docker/install '{"source":"debian","pool":""}' >/dev/null
  i=0
  while [ $i -lt 120 ]; do
    s=$(curl -fsS -b $J "$B/api/v1/jobs?name=docker-install" | j "d.get('state')")
    [ "$s" = running ] || break
    i=$((i + 1)); sleep 5
  done
  [ "$s" = ok ] && ok "pasang Docker (job)" || no "pasang Docker (job: $s)"
  sleep 3
  d=$(curl -fsS $B/api/v1/status | j "d.get('components',{}).get('docker')")
  [ "$d" = on ] && ok "Docker terbaca" || no "Docker terbaca ($d)"
fi

journalctl -u issboard -u 'issboard-helper@*' --no-pager -p warning -q | tail -5 | sed 's/^/  log: /'
exit $fail
EOS
[ $rc = 0 ] && echo "==> $NAME: LULUS" || echo "==> $NAME: GAGAL"
exit $rc
