package apps

import (
	"strings"
	"testing"

	"github.com/legendia93/issboard/internal/health"
)

func waF(id, title string) health.Finding {
	return health.Finding{Level: health.Crit, Key: "app.check." + id + ".wa", Title: title, Subject: "app:" + id}
}

func TestWAOutageNote(t *testing.T) {
	// Kejadian 14 Des 2026: tiga app, judul berbeda-beda.
	fs := []health.Finding{
		waF("panoto", "Panoto: WhatsApp gateway connecting"),
		waF("aksflow", "AksFlow: WhatsApp master terputus"),
		waF("ngiri", "Ngiri: WA gateway menyambung… — OTP login/daftar tidak terkirim"),
		{Level: health.Warn, Key: "disk.sda", Title: "WA-nya bukan app"},
	}
	n := WAOutageNote(fs)
	if !strings.Contains(n, "3 app") || !strings.Contains(n, "AksFlow, Ngiri, Panoto") || !strings.Contains(n, "WhatsApp/Meta") {
		t.Fatalf("catatan: %q", n)
	}

	// Satu app saja: itu masalah app-nya sendiri, bukan gangguan WA.
	if n := WAOutageNote(fs[:1]); n != "" {
		t.Errorf("satu app tidak boleh diberi catatan: %q", n)
	}
	// Dua temuan WA dari app yang sama tetap satu app.
	if n := WAOutageNote([]health.Finding{fs[0], waF("panoto", "Panoto: WA antrean macet")}); n != "" {
		t.Errorf("app yang sama dihitung dua: %q", n)
	}
	// Kata "wa" harus utuh — "Jawa", "swap" bukan WhatsApp.
	if IsWA(waF("x", "X: Area Jawa Tengah")) || IsWA(waF("x", "X: swap penuh")) {
		t.Error("kata yang mengandung 'wa' salah dikenali")
	}
	// App tidak menjawab bukan soal WA, walau namanya mengandung WA.
	if IsWA(health.Finding{Key: "app.down.wa", Title: "WA tidak menjawab", Subject: "app:wa"}) {
		t.Error("app.down dihitung sebagai WA")
	}
}
