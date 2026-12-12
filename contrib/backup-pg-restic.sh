#!/bin/bash
# backup-pg-restic.sh — backup semua container Postgres ke Cloudflare R2 dan
# Backblaze B2 (restic), lalu menulis status.json yang dibaca issboard.
#
# CONTOH yang bisa langsung dipakai, bukan bagian inti issboard: issboard
# sendiri tidak pernah membuat backup. Paket .deb memasangnya di
# /usr/share/issboard/. Panduan (bucket, kunci API, jadwal): halaman kelola →
# Database & backup.
#
#   backup-pg-restic.sh            backup malam ini
#   backup-pg-restic.sh uji [R2|B2] uji pulih: dump terakhir dipulihkan ke
#                                   container sementara, jumlah database dicocokkan
#   backup-pg-restic.sh init       buat repo restic di tiap tujuan (sekali)
#
# Konfigurasi: /etc/backup-pg.env (root, mode 600), atau BACKUP_ENV=…
# Butuh: docker, restic (apt install restic), jq.
set -uo pipefail
umask 077 # dump berisi hash password pengguna database

ENV_FILE=${BACKUP_ENV:-/etc/backup-pg.env}
[ -r "$ENV_FILE" ] || { echo "GAGAL: $ENV_FILE tidak ada atau tidak terbaca" >&2; exit 2; }
# Berkas root 600 milik admin sendiri — di-source, sama seperti EnvironmentFile.
# shellcheck source=/dev/null
. "$ENV_FILE"

WORK=${WORK_DIR:-/var/lib/backup-pg}
STATUS=${STATUS_JSON:-$WORK/status.json}
KEEP=${KEEP:---keep-daily 7 --keep-weekly 4 --keep-monthly 12}
TARGETS=(R2 B2)
STAGING=$WORK/staging
mkdir -p "$WORK" "$WORK/cache"
exec 9>"$WORK/.lock"
flock -n 9 || { echo "backup lain masih berjalan — dilewati"; exit 1; }

log() { echo "[$(date +%T)] $*"; }
ready() { local r="${1}_REPOSITORY" p="${1}_PASSWORD"; [ -n "${!r:-}" ] && [ -n "${!p:-}" ]; }

# restic dengan kredensial satu tujuan. Rahasia lewat env proses ini, bukan
# argumen (argumen terlihat di ps oleh semua user).
rr() {
  local t=$1; shift
  local r="${t}_REPOSITORY" p="${t}_PASSWORD" k="${t}_ACCESS_KEY_ID" s="${t}_SECRET_ACCESS_KEY" g="${t}_REGION"
  RESTIC_REPOSITORY=${!r} RESTIC_PASSWORD=${!p} \
    AWS_ACCESS_KEY_ID=${!k:-} AWS_SECRET_ACCESS_KEY=${!s:-} AWS_DEFAULT_REGION=${!g:-auto} \
    RESTIC_CACHE_DIR=$WORK/cache restic "$@"
}

# ---------- init ----------
if [ "${1:-}" = init ]; then
  for t in "${TARGETS[@]}"; do
    if ready "$t"; then log "$t: restic init"; rr "$t" init || log "$t: init gagal (sudah ada?)"; else log "$t: belum diatur, dilewati"; fi
  done
  exit 0
fi

# ---------- uji pulih ----------
if [ "${1:-}" = uji ]; then
  t=${2:-}
  if [ -z "$t" ]; then for x in "${TARGETS[@]}"; do ready "$x" && { t=$x; break; }; done; fi
  ready "${t:-X}" || { log "tidak ada tujuan yang siap"; exit 2; }
  W=$(mktemp -d -p "$WORK" uji.XXXXXX)
  CTRS=()
  trap 'for c in "${CTRS[@]}"; do docker rm -fv "$c" >/dev/null 2>&1; done; rm -rf "$W"' EXIT
  log "uji pulih dari $t"
  ok=true items='[]'
  snap=$(rr "$t" snapshots --latest 1 --tag pg --json | jq -r '.[-1].short_id // empty')
  if [ -z "$snap" ] || ! rr "$t" restore "$snap" --target "$W" >/dev/null; then
    ok=false items='[{"name":"restore","ok":false,"detail":"restic restore gagal"}]'
  else
    # restic memulihkan dengan jalur aslinya (…/staging/), di bawah $W.
    while IFS= read -r meta; do
      name=$(basename "$meta" .meta)
      dir=$(dirname "$meta")
      image=$(sed -n 's/^image=//p' "$meta")
      want=$(sed -n 's/^databases=//p' "$meta")
      c="uji-pulih-$name-$$"
      CTRS+=("$c")
      # Image yang sama dengan produksi, tanpa jaringan, data di tmpfs.
      docker run -d --name "$c" --network none --tmpfs /var/lib/postgresql \
        -e POSTGRES_PASSWORD=uji -e POSTGRES_HOST_AUTH_METHOD=trust "$image" >/dev/null
      for _ in $(seq 60); do docker exec "$c" pg_isready -U postgres -q 2>/dev/null && break; sleep 1; done
      got=""
      if gunzip -c "$dir/$name.sql.gz" | docker exec -i "$c" psql -q -U postgres -d postgres >/dev/null 2>"$W/$name.err"; then
        got=$(docker exec "$c" psql -U postgres -Atc "select count(*) from pg_database where not datistemplate and datname <> 'postgres'")
      fi
      if [ "$got" = "$want" ]; then
        items=$(jq -c --arg n "$name" --arg d "$got database" '. + [{name:$n, ok:true, detail:$d}]' <<<"$items")
        log "OK $name: $got database"
      else
        ok=false
        items=$(jq -c --arg n "$name" --arg d "dapat ${got:-0}, seharusnya $want" '. + [{name:$n, ok:false, detail:$d}]' <<<"$items")
        log "GAGAL $name: dapat ${got:-0} database, seharusnya $want"
      fi
      docker rm -fv "$c" >/dev/null 2>&1
    done < <(find "$W" -name '*.meta' -path '*/staging/*')
    [ "$items" = '[]' ] && ok=false items='[{"name":"restore","ok":false,"detail":"snapshot tidak memuat dump"}]'
  fi
  [ -f "$STATUS" ] || echo '{}' >"$STATUS"
  jq --arg at "$(date -Is)" --arg src "$t" --arg snap "$snap" --argjson ok "$ok" --argjson items "$items" \
    '.restoreTest = {at:$at, source:$src, snapshot:$snap, ok:$ok, items:$items}' "$STATUS" >"$STATUS.tmp" && mv "$STATUS.tmp" "$STATUS"
  chmod 644 "$STATUS"
  $ok
  exit $?
fi

# ---------- backup ----------
START=$(date -Is)
rm -rf "$STAGING"
mkdir -p "$STAGING"
stacks='[]' targets='[]' rc=0

for s in "${PG_STACKS[@]}"; do
  IFS=: read -r name ctr user <<<"$s"
  # auto: superuser yang dipakai image itu sendiri (POSTGRES_USER), bawaan postgres.
  if [ "$user" = auto ]; then user=$(docker exec "$ctr" printenv POSTGRES_USER 2>/dev/null); [ -n "$user" ] || user=postgres; fi
  out=$STAGING/$name.sql
  # pg_dumpall, BUKAN pg_dump: pg_dump hanya satu database, dan app
  # multi-tenant diam-diam kehilangan database tenant-nya.
  want=$(docker exec "$ctr" psql -U "$user" -d postgres -Atc \
    "select count(*) from pg_database where not datistemplate and datname <> 'postgres'" 2>/dev/null)
  if [[ "$want" =~ ^[0-9]+$ ]] && docker exec "$ctr" pg_dumpall -U "$user" >"$out" 2>"$STAGING/$name.err"; then
    n=$(grep -c '^CREATE DATABASE' "$out")
    if [ "$n" = "$want" ]; then
      gzip "$out"
      printf 'container=%s\nimage=%s\ndatabases=%s\n' "$ctr" "$(docker inspect -f '{{.Config.Image}}' "$ctr")" "$n" >"$STAGING/$name.meta"
      size=$(stat -c %s "$out.gz")
      stacks=$(jq -c --arg n "$name" --argjson d "$n" --argjson b "$size" '. + [{name:$n, ok:true, databases:$d, bytes:$b}]' <<<"$stacks")
      log "OK $name: $n database, $size byte"
      continue
    fi
    msg="dump memuat $n database, cluster punya $want"
  else
    msg="dump gagal: $(tail -1 "$STAGING/$name.err" 2>/dev/null || echo "container $ctr tidak terjangkau")"
  fi
  rc=1
  rm -f "$out"
  stacks=$(jq -c --arg n "$name" --arg m "$msg" '. + [{name:$n, ok:false, message:$m}]' <<<"$stacks")
  log "GAGAL $name: $msg"
done

for t in "${TARGETS[@]}"; do
  if ! ready "$t"; then
    targets=$(jq -c --arg n "$t" '. + [{name:$n, state:"skip", message:"belum diatur"}]' <<<"$targets")
    continue
  fi
  if j=$(rr "$t" backup "$STAGING" --tag pg --host "$(hostname)" --json 2>"$WORK/$t.err" | jq -s 'map(select(.message_type=="summary"))[0]') &&
    [ "$j" != null ] && rr "$t" forget --tag pg $KEEP --prune >/dev/null 2>>"$WORK/$t.err"; then
    targets=$(jq -c --arg n "$t" --arg s "$(jq -r '.snapshot_id[0:8]' <<<"$j")" '. + [{name:$n, state:"ok", snapshot:$s}]' <<<"$targets")
    log "OK $t"
  else
    rc=1
    m=$(tail -1 "$WORK/$t.err")
    m=$(jq -r ".message // empty" <<<"$m" 2>/dev/null || true)
    [ -n "$m" ] || m=$(tail -1 "$WORK/$t.err")
    targets=$(jq -c --arg n "$t" --arg m "$m" '. + [{name:$n, state:"fail", message:$m}]' <<<"$targets")
    log "GAGAL $t: $m"
  fi
done

[ -f "$STATUS" ] || echo '{}' >"$STATUS"
jq --arg now "$(date -Is)" --arg start "$START" --arg date "$(date +%F)" --argjson ok "$([ $rc = 0 ] && echo true || echo false)" \
  --argjson stacks "$stacks" --argjson targets "$targets" \
  '.updatedAt = $now | .lastRun = {date:$date, startedAt:$start, finishedAt:$now, ok:$ok, stacks:$stacks, targets:$targets}' \
  "$STATUS" >"$STATUS.tmp" && mv "$STATUS.tmp" "$STATUS"
# status.json tidak berisi rahasia; issboard-db-collect (root) yang membacanya.
chmod 644 "$STATUS"
# Dump tetap di staging sampai malam berikutnya: salinan lokal untuk pulih cepat.
exit $rc
