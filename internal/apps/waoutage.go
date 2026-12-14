package apps

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/legendia93/issboard/internal/health"
)

// MinWAOutage: berapa app yang harus kehilangan WhatsApp bersamaan sebelum
// issboard menduga gangguannya ada di WhatsApp/Meta, bukan di app.
const MinWAOutage = 2

// WAOutageNote mengembalikan catatan pembuka pesan kalau beberapa app sedang
// punya temuan WhatsApp aktif bersamaan; kosong kalau tidak.
//
// issboard tidak melihat error koneksi WA-nya sendiri (itu milik app), hanya
// cek yang dilaporkan tiap app. Tapi app-app ini memakai nomor dan server WA
// yang terpisah dari satu sama lain: kalau dua atau lebih putus bersamaan,
// penyebab bersamanya hampir selalu di sisi WhatsApp — terlihat 14 Des 2026,
// ketiga app putus dengan stream error 503 dari server WA. Tanpa catatan ini
// orang menebak-nebak app mana yang rusak, me-restart, atau menghapus sesi —
// yang justru bisa memaksa scan QR ulang.
//
// Yang dihitung adalah SEMUA temuan siklus ini, bukan hanya yang baru: app
// tidak putus di detik yang sama, jadi pesan kedua tetap perlu tahu bahwa app
// pertama juga sedang putus.
func WAOutageNote(fs []health.Finding) string {
	names := waApps(fs)
	if len(names) < MinWAOutage {
		return ""
	}
	return fmt.Sprintf("ℹ️ %d app kehilangan WhatsApp bersamaan (%s) — kemungkinan gangguan WhatsApp/Meta, bukan app-nya. Jangan restart atau hapus sesi; biasanya tersambung sendiri begitu WA pulih.",
		len(names), strings.Join(names, ", "))
}

// IsWA: temuan app yang menyangkut WhatsApp, dikenali dari judulnya.
func IsWA(f health.Finding) bool {
	if !strings.HasPrefix(f.Key, HoldPrefix) || strings.HasPrefix(f.Key, "app.down.") {
		return false
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(f.Title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if w == "wa" || w == "whatsapp" {
			return true
		}
	}
	return false
}

func waApps(fs []health.Finding) []string {
	seen := map[string]string{}
	for _, f := range fs {
		if !IsWA(f) {
			continue
		}
		name, _, ok := strings.Cut(f.Title, ": ")
		if !ok {
			name = strings.TrimPrefix(f.Subject, "app:")
		}
		seen[f.Subject] = name
	}
	out := make([]string, 0, len(seen))
	for _, n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
