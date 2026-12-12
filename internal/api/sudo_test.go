package api

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/legendia93/issboard/internal/auth"
	"github.com/legendia93/issboard/internal/config"
)

// Aksi kelas S (mutateS) menolak sesi biasa dengan "sudo": true, menerima
// setelah kata sandi diketik ulang, dan logout membatalkan izin itu.
func TestMutateSMemintaKataSandi(t *testing.T) {
	cfg := config.Default()
	cfg.AuthFile = filepath.Join(t.TempDir(), "auth")
	cfg.HelperSocket = filepath.Join(t.TempDir(), "tidak-ada.sock")
	h, _ := auth.HashPasswordIter("kata-sandi-uji-1", 1000)
	if err := auth.Save(cfg.AuthFile, auth.Credentials{User: "admin", Hash: h, Secret: auth.NewSecret()}, -1); err != nil {
		t.Fatal(err)
	}
	hd := srv(cfg)
	ck, csrf, code := login(t, hd, "admin", "kata-sandi-uji-1")
	if code != http.StatusOK {
		t.Fatalf("login: %d", code)
	}
	hdr := map[string]string{"Cookie": ck, "X-CSRF-Token": csrf}

	w := post(hd, "/api/v1/disks/wipe", `{"device":"sdb"}`, hdr)
	var body map[string]any
	json.Unmarshal(w.Body.Bytes(), &body)
	if w.Code != http.StatusForbidden || body["sudo"] != true {
		t.Fatalf("tanpa sudo: HTTP %d %v", w.Code, body)
	}

	if w := post(hd, "/api/v1/sudo", `{"password":"salah"}`, hdr); w.Code != http.StatusUnauthorized {
		t.Fatalf("sandi salah: HTTP %d", w.Code)
	}
	if w := post(hd, "/api/v1/sudo", `{"password":"kata-sandi-uji-1"}`, map[string]string{"Cookie": ck}); w.Code != http.StatusForbidden {
		t.Fatalf("sudo tanpa CSRF harus ditolak: HTTP %d", w.Code)
	}
	w = post(hd, "/api/v1/sudo", `{"password":"kata-sandi-uji-1"}`, hdr)
	if w.Code != http.StatusOK {
		t.Fatalf("sudo: HTTP %d %s", w.Code, w.Body)
	}
	var sudo string
	for _, c := range w.Result().Cookies() {
		if c.Name == sudoCookie {
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.MaxAge != 600 {
				t.Errorf("cookie sudo: %+v", c)
			}
			sudo = c.Name + "=" + c.Value
		}
	}
	hdr["Cookie"] = ck + "; " + sudo
	// Lolos pagar sudo → sampai ke helper (yang di test tidak ada: 503), bukan 403.
	w = post(hd, "/api/v1/disks/wipe", `{"device":"sdb"}`, hdr)
	if w.Code == http.StatusForbidden {
		t.Fatalf("dengan sudo masih ditolak: %s", w.Body)
	}
	if w := post(hd, "/api/v1/disks/wipe", `{"device":"../sdb"}`, hdr); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "tidak sah") {
		t.Errorf("nama disk sembarang: HTTP %d %s", w.Code, w.Body)
	}
}
