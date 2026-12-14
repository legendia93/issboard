# 15 — Sisa pekerjaan

**Status: ⬜ kumpulan butir lepas.** Digabung 14 Desember 2026 dari butir
yang masih terbuka di [`done_12-katalog-app.md`](done_12-katalog-app.md) dan
[`done_13-sisa-pekerjaan.md`](done_13-sisa-pekerjaan.md), supaya kedua plan itu
bisa ditutup. Tiap butir yang tumbuh besar dipecah jadi plan sendiri.

## Belum dicoba di host sungguhan

Sudah dirilis, tapi belum pernah dijalankan di iss.

| | Butir | Asal |
|---|---|---|
| ⬜ | Putar balik dataset ke snapshot (`zfs rollback`, v0.22.0) — coba dulu di dataset yang tidak penting | 13 |
| ⬜ | Tambah repo vendor dari Katalog (Tailscale, v0.22.0) di host yang belum punya repo-nya — di iss Tailscale sudah terpasang dari skrip resmi | 12 |
| ⬜ | Lama satu putaran `dirs` di pool HDD besar | 13 (sisa fase 10) |
| ⬜ | `/home` dengan `ProtectHome=read-only` | 13 (sisa fase 10) |

## Uji di mesin lain

| | Butir | Asal |
|---|---|---|
| ⬜ | Uji VM: Ubuntu 22.04, arm64, pasang ZFS lewat DKMS, jaringan NetworkManager/netplan di mesin sungguhan | 13 (sisa fase 10) |

## ZFS

| | Butir | Asal |
|---|---|---|
| ⬜ | Menambah vdev ke pool (tidak bisa dibatalkan untuk raidz; UI harus menyebut bentuk vdev dengan kata, lihat plan 08) | 13 |
| ⬜ | Enkripsi native (penanganan passphrase saat boot belum dirancang) | 13 |
| ⬜ | Replikasi: snapshot yang tidak pernah pergi ke luar mesin tetap satu disk dari hilang (muncul dari fase 6) | 13 |

## Backup & app

| | Butir | Asal |
|---|---|---|
| ⬜ | Fitur arsip & unduhan backup | 13 |
| ⬜ | Panel versi app + deteksi drift antara config dan container yang jalan (versi app katalog/manual sudah ada di Katalog → Terpasang; drift belum) | 13 |
| ⬜ | (opsional) 12D: katalog dari GitHub Pages bertanda tangan — app bisa bertambah tanpa rilis issboard | 12 |
| ⬜ | App yang sengaja belum masuk katalog: Stirling-PDF v3 (image siap pakai belum jelas), wg-easy v15 (jaringan IPv6 khusus; Tailscale sudah ada), *arr/unduhan | 12 |

## Ditunda karena keputusan

| | Butir | Keputusan |
|---|---|---|
| ⬜ | Podman | ditunda, 12 Des 2026 |
| ⬜ | Dua bahasa untuk galat server, log job, notifikasi | ditunda, 13 Des 2026 |
