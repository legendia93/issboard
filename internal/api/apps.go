package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/legendia93/issboard/internal/apps"
)

// appsTTL: dashboard menarik tiap 15 detik dan bisa dibuka di beberapa layar
// sekaligus; tiap ringkasan menjalankan kueri di DB app. Satu panggilan per
// jendela ini cukup.
const appsTTL = 10 * time.Second

type appsCache struct {
	mu    sync.Mutex
	at    time.Time
	file  string
	cards []apps.Card
}

type appsResponse struct {
	// Configured=false: berkas daftar app tidak ada — dashboard menyembunyikan
	// barisnya. Berkas yang ada tapi rusak bukan "tidak diatur": itu Error.
	Configured    bool        `json:"configured"`
	Authenticated bool        `json:"authenticated"`
	Error         string      `json:"error,omitempty"`
	Apps          []apps.Card `json:"apps"`
}

// handleApps: kartu app (9B). Terbuka seperti bagian baca lain, TAPI tanpa
// sesi rinciannya dibuang (keputusan 7): nama usaha, nominal, dan tautan ke
// master hanya untuk operator yang sudah masuk.
func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	_, _, authed := s.session(r)
	resp := appsResponse{Authenticated: authed, Apps: []apps.Card{}}

	var cards []apps.Card
	if s.conf().Demo {
		resp.Configured = true
		cards = apps.Demo()
	} else {
		file := s.conf().AppsFile
		list, err := apps.LoadFile(file)
		switch {
		case err != nil:
			resp.Configured = true
			resp.Error = "daftar app tidak terbaca: " + err.Error()
		case list == nil:
			// tidak diatur
		default:
			resp.Configured = true
			cards = s.apps.get(r.Context(), file, list)
		}
	}
	if !authed {
		cards = apps.Redact(cards)
	}
	if cards != nil {
		resp.Apps = cards
	}
	writeJSON(w, http.StatusOK, resp)
}

func (c *appsCache) get(ctx context.Context, file string, list []apps.App) []apps.Card {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.file == file && len(c.cards) == len(list) && time.Since(c.at) < appsTTL {
		return c.cards
	}
	// Tanpa pembatalan dari permintaan: hasilnya disimpan untuk layar lain,
	// jadi tab yang ditutup di tengah jalan tidak boleh meninggalkan kartu
	// "tidak menjawab" palsu. Paling lama apps.Timeout.
	c.cards = apps.FetchAll(context.WithoutCancel(ctx), list)
	c.at, c.file = time.Now(), file
	return c.cards
}
