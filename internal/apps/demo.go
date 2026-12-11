package apps

import "time"

// Demo: kartu app palsu untuk mode demo. Nama sengaja generik — repo publik.
// Satu sehat, satu ada yang perlu ditindak, satu cek gagal, satu tidak menjawab:
// semua bentuk kartu terlihat sekaligus.
func Demo() []Card {
	now := time.Now().UTC().Format(time.RFC3339)
	base := "https://langganan.example/master"
	return []Card{
		{
			ID: "langganan", Name: "Langganan", Version: "0.84", Status: "warn", MasterURL: base, GeneratedAt: now, LatencyMs: 38,
			Checks: []Check{
				{ID: "wa", Label: "WhatsApp", Status: "ok", Detail: "tersambung"},
				{ID: "db", Label: "Pool DB", Status: "ok", Detail: "12% terpakai"},
			},
			Todo: []Todo{
				{ID: "invoices-claimed", Label: "Bukti bayar langganan menunggu konfirmasi", Count: 2, Severity: "warn", URL: base + "/tagihan",
					Items: []Item{
						{Title: "Usaha Contoh A", Subtitle: "Rp 150.000 · 2 jam lalu", URL: base + "/tagihan"},
						{Title: "Usaha Contoh B", Subtitle: "Rp 99.000 · kemarin", URL: base + "/tagihan"},
					}},
				{ID: "mail-unread", Label: "Email belum dibaca", Count: 4, Severity: "ok", URL: base + "/email"},
			},
		},
		{
			ID: "jaringan", Name: "Jaringan", Version: "2.3.1", Status: "ok", MasterURL: "https://jaringan.example/master", GeneratedAt: now, LatencyMs: 21,
			Checks: []Check{{ID: "notif", Label: "Notifikasi", Status: "ok", Detail: "terkirim 3 mnt lalu"}},
			Todo:   []Todo{},
		},
		{
			ID: "pesan", Name: "Pesan", Version: "1.0.4", Status: "crit", MasterURL: "https://pesan.example/admin", GeneratedAt: now, LatencyMs: 55,
			Checks: []Check{{ID: "wa", Label: "WhatsApp", Status: "crit", Detail: "terputus sejak 09.12"}},
			Todo:   []Todo{},
		},
		{ID: "galeri", Name: "galeri", Status: "crit", Error: "tidak menjawab dalam 2 detik", Checks: []Check{}, Todo: []Todo{}, LatencyMs: 2001},
	}
}
