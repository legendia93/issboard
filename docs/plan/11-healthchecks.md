# Fase 11 — Healthchecks dari halaman kelola

**Status: ⬜ plan, ditulis 13 Desember 2026. Belum dikerjakan; menunggu
keputusan di bawah.**

## Yang sudah ada (`v0.16.0`)

Backup bawaan mengirim ping ke satu alamat `HC_URL` di `backup.env`:

| Saat | Ping |
|---|---|
| backup mulai | `…/start` |
| semua lolos | `…` + 40 baris terakhir log |
| ada yang gagal | `…/fail` + ringkasan kegagalan |

Alamatnya disalin tangan dari healthchecks.io. Notifikasinya dikirim
healthchecks.io ke saluran di akunnya (email bawaan; Telegram, ntfy, dll.
lewat *Integrations*), **bukan** lewat issboard.

## Kenapa dead man's switch

Bot issboard melaporkan apa yang ia lihat. Kalau server mati, listrik atau
jaringan putus, atau timer backup tidak jalan, bot ikut diam — dan diam
terlihat sama dengan "semua baik". healthchecks.io membalik arahnya: ia
**menunggu kabar baik**, dan diamnya kabar itulah alarmnya (period 1 hari +
grace 2 jam untuk backup malam). Ia juga mencatat durasi (`/start` → selesai)
dan menangkap "mulai tapi tidak pernah selesai".

## Rencana

Management API healthchecks.io (`/api/v3/`, header `X-Api-Key`) cukup untuk
semuanya kecuali menambah saluran notifikasi.

1. **Hubungkan.** Kelola → Healthchecks: tempel API key *read-write* dari
   Project Settings. Disimpan root-only seperti kunci R2/B2, tidak pernah
   dikirim balik. Alamat API bisa diganti untuk healthchecks yang di-host
   sendiri.
2. **Check dibuat otomatis**, dengan `unique: ["name"]` supaya menekan dua
   kali tidak menggandakan check:
   - `backup` — period 1 hari, grace 2 jam. Ping URL disimpan ke `HC_URL`.
   - `detak` (opsional) — issboard-agent ping tiap 5 menit, grace 10 menit:
     server mati ketahuan dalam belasan menit, bukan besok malam.
   - `sanoid`, `scrub` (opsional) — lewat `ExecStartPost` drop-in; snapshot
     atau scrub yang berhenti ketahuan dari luar.
   Semua saluran akun dipasang ke check (`channels: "*"`).
3. **Status.** Daftar check: up / terlambat / down / pause, ping terakhir,
   durasi terakhir, tautan ke healthchecks.io. Dibaca saat menu dibuka dan
   oleh agent tiap putaran (cache, seperti SMART), bukan tiap 15 detik.
4. **Temuan** (opsional): check `down` → kritis, `grace` → perhatian, kunci
   `hc.<nama>`. Ini dari sisi server, jadi hanya berguna selama server hidup
   — pelengkap, bukan pengganti notifikasi healthchecks.io sendiri.
5. **Saluran notifikasi** hanya ditampilkan (nama + jenis). Menambah saluran
   tetap di web healthchecks.io — API-nya tidak menyediakan itu; halaman
   memberi tautan langsung ke *Integrations*.
6. Tanpa API key semuanya tetap jalan seperti sekarang: `HC_URL` manual.

## Keputusan yang ditunggu

- **H1** — check mana yang dibuat: hanya `backup`, atau juga `detak`,
  `sanoid`, `scrub`? (usul: `backup` + `detak`; dua lainnya bisa dicentang)
- **H2** — status check ikut jadi temuan di dashboard? (usul: ya, hanya
  `down`/`grace`)
- **H3** — dukung healthchecks yang di-host sendiri sejak awal? (usul: ya,
  cukup satu kolom alamat API)

## Yang sengaja tidak

- Membuat integrasi Telegram/email lewat issboard (tidak ada di API).
- Menyimpan API key *read-only* terpisah: satu kunci read-write cukup, dan
  selalu tinggal di server.
