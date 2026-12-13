package catalog

// Rak App (fase 12B): templat compose pilihan. Dipasang sebagai stack biasa
// — sesudahnya bisa diperbarui, dilihat log, disunting, atau dilepas seperti
// stack lain. Katalog hanya cara membuatnya.

import (
	"crypto/rand"
	"embed"
	"fmt"
	"strconv"
	"strings"
)

//go:embed apps
var appFS embed.FS

// App: satu kartu rak App. Version = tag image yang dipin di templat.
type App struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Cat     string `json:"cat"`
	Desc    Text   `json:"desc"`
	More    Text   `json:"more"`
	Version string `json:"version"`
	// Port: port host bawaan (bisa diganti di formulir).
	Port int `json:"port"`
	// Subs: folder data di dalam stack — dataset anak bila di pool
	// ("postgres:16K" = recordsize 16K untuk database).
	Subs []string `json:"subs"`
	// Notes: hal yang harus diketahui sebelum memasang.
	Notes []Text `json:"notes,omitempty"`
	// Release: catatan rilis versi ini — dibaca sebelum Perbarui.
	Release string `json:"release"`
	// Size: perkiraan unduhan image, untuk formulir.
	Size string `json:"size,omitempty"`
}

var AppCategories = []Category{
	{"media", Text{"Foto & media", "Photos & media"}},
	{"security", Text{"Keamanan", "Security"}},
}

// Apps: daftar awal rak App (dipilih pemilik 13 Desember 2026).
var Apps = []App{
	{ID: "immich", Name: "Immich", Cat: "media", Version: "v3.4.2", Port: 2283,
		Subs:    []string{"library:1M", "postgres:16K"},
		Release: "https://github.com/immich-app/immich/releases/tag/v3.4.2",
		Size:    "± 3 GB",
		Desc:    Text{"Galeri foto dan video pribadi, pengganti Google Photos.", "Self-hosted photo and video library, a Google Photos alternative."},
		More: Text{"Backup otomatis dari HP (aplikasi Immich), pencarian wajah dan isi foto, album bersama. Foto disimpan di dataset library, database di dataset postgres (recordsize 16K).",
			"Automatic backup from phones (Immich app), face and content search, shared albums. Photos live in the library dataset, the database in the postgres dataset (recordsize 16K)."},
		Notes: []Text{
			{"Butuh RAM minimal 4 GB (6 GB lebih nyaman) — pencarian wajah dan isi foto berjalan di server.", "Needs at least 4 GB of RAM (6 GB is more comfortable) — face and content search run on the server."},
			{"Sesudah menyala, buka alamatnya dan buat akun admin pertama.", "Once it is running, open its address and create the first admin account."},
		}},
	{ID: "vaultwarden", Name: "Vaultwarden", Cat: "security", Version: "1.37.5", Port: 8222,
		Subs:    []string{"data"},
		Release: "https://github.com/dani-garcia/vaultwarden/releases/tag/1.37.5",
		Size:    "± 100 MB",
		Desc:    Text{"Pengelola kata sandi, cocok dengan aplikasi Bitwarden.", "Password manager, compatible with the Bitwarden apps."},
		More: Text{"Server Bitwarden yang ringan: satu container, data SQLite di dataset data. Aplikasi Bitwarden di HP, peramban, dan desktop tinggal diarahkan ke alamat server ini.",
			"A lightweight Bitwarden server: one container, SQLite data in the data dataset. Point the Bitwarden phone, browser and desktop apps at this server's address."},
		Notes: []Text{
			{"Hanya bisa dipakai lewat HTTPS — peramban menolaknya di http biasa. Siapkan reverse proxy (Caddy, Nginx) atau Tailscale, lalu isi DOMAIN di .env stack.", "Only works over HTTPS — browsers refuse it over plain http. Set up a reverse proxy (Caddy, Nginx) or Tailscale, then fill in DOMAIN in the stack's .env."},
			{"Pendaftaran terbuka sampai Anda mengubah SIGNUPS_ALLOWED=false di .env — lakukan sesudah akun Anda dibuat.", "Sign-ups stay open until you set SIGNUPS_ALLOWED=false in .env — do it once your account exists."},
		}},
}

// FindApp: app menurut id.
func FindApp(id string) (App, bool) {
	for _, a := range Apps {
		if a.ID == id {
			return a, true
		}
	}
	return App{}, false
}

// Compose: compose.yaml app dengan versi templat sekarang.
func (a App) Compose() (string, error) {
	b, err := appFS.ReadFile("apps/" + a.ID + "/compose.yaml")
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(string(b), "{{VERSION}}", a.Version), nil
}

// Env: .env untuk pemasangan baru — port dan rahasia acak. Rahasia tidak
// pernah dikirim ke peramban: dibangkitkan di sini, langsung ke helper.
func (a App) Env(port int) (string, error) {
	b, err := appFS.ReadFile("apps/" + a.ID + "/env")
	if err != nil {
		return "", err
	}
	s := strings.ReplaceAll(string(b), "{{PORT}}", strconv.Itoa(port))
	for strings.Contains(s, "{{SECRET}}") {
		sec, err := Secret(32)
		if err != nil {
			return "", err
		}
		s = strings.Replace(s, "{{SECRET}}", sec, 1)
	}
	return s, nil
}

const alnum = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// Secret: n karakter A-Za-z0-9 dari crypto/rand, tanpa bias modulo.
func Secret(n int) (string, error) {
	out := make([]byte, 0, n)
	buf := make([]byte, n*2)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("pembangkit acak: %w", err)
		}
		for _, c := range buf {
			// 62*4 = 248: byte ≥ 248 dibuang supaya tiap huruf sama peluangnya.
			if c < 248 && len(out) < n {
				out = append(out, alnum[c%62])
			}
		}
	}
	return string(out), nil
}

// ParseMark: "immich@v3.4.2" → (immich, v3.4.2).
func ParseMark(m string) (id, version string, ok bool) {
	return strings.Cut(m, "@")
}
