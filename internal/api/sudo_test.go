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

	// Jadikan dataset menghentikan container: kelas S juga.
	if w := post(hd, "/api/v1/folders/convert", `{"dataset":"pool-cepat/app","name":"app-lama"}`, hdr); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"sudo": true`) {
		t.Errorf("folders/convert tanpa sudo: HTTP %d %s", w.Code, w.Body)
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

// APT (10A): pasang/hapus/upgrade/komponen = kelas S; update dan pembaruan
// otomatis cukup sesi. Nama paket yang mirip opsi apt ditolak sebelum helper.
func TestAptKelasS(t *testing.T) {
	cfg := config.Default()
	cfg.AuthFile = filepath.Join(t.TempDir(), "auth")
	cfg.HelperSocket = filepath.Join(t.TempDir(), "tidak-ada.sock")
	h, _ := auth.HashPasswordIter("kata-sandi-uji-1", 1000)
	if err := auth.Save(cfg.AuthFile, auth.Credentials{User: "admin", Hash: h, Secret: auth.NewSecret()}, -1); err != nil {
		t.Fatal(err)
	}
	hd := srv(cfg)
	ck, csrf, _ := login(t, hd, "admin", "kata-sandi-uji-1")
	hdr := map[string]string{"Cookie": ck, "X-CSRF-Token": csrf}

	for _, c := range []struct{ path, body string }{
		{"/api/v1/apt/run", `{"op":"install","packages":["jq"]}`},
		{"/api/v1/apt/run", `{"op":"upgrade"}`},
		{"/api/v1/apt/component", `{"component":"non-free"}`},
		{"/api/v1/apt/repo", `{"repo":"tailscale"}`},
		{"/api/v1/snapshots/rollback", `{"snapshot":"tank/data@x","newer":0}`},
	} {
		w := post(hd, c.path, c.body, hdr)
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"sudo": true`) {
			t.Errorf("%s %s tanpa sudo: HTTP %d %s", c.path, c.body, w.Code, w.Body)
		}
	}
	for _, c := range []struct{ path, body string }{
		{"/api/v1/apt/update", ``},
		{"/api/v1/apt/unattended", `{"mode":"security"}`},
	} {
		// Lolos pagar → sampai ke helper yang tidak ada (503).
		if w := post(hd, c.path, c.body, hdr); w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: HTTP %d %s", c.path, w.Code, w.Body)
		}
	}
	w := post(hd, "/api/v1/sudo", `{"password":"kata-sandi-uji-1"}`, hdr)
	for _, c := range w.Result().Cookies() {
		if c.Name == sudoCookie {
			hdr["Cookie"] = ck + "; " + c.Name + "=" + c.Value
		}
	}
	for _, body := range []string{`{"op":"install","packages":["-o"]}`, `{"op":"install","packages":[]}`,
		`{"op":"rm","packages":["jq"]}`, `{"op":"upgrade","packages":["jq"]}`} {
		if w := post(hd, "/api/v1/apt/run", body, hdr); w.Code != http.StatusBadRequest {
			t.Errorf("%s: HTTP %d %s", body, w.Code, w.Body)
		}
	}
}

// Docker & stack (10C): pasang, simpan, up/pull/hapus, baca .env = kelas S;
// down/restart cukup sesi. compose.yaml boleh lebih dari 4 KiB.
func TestStackKelasS(t *testing.T) {
	cfg := config.Default()
	cfg.AuthFile = filepath.Join(t.TempDir(), "auth")
	cfg.HelperSocket = filepath.Join(t.TempDir(), "tidak-ada.sock")
	h, _ := auth.HashPasswordIter("kata-sandi-uji-1", 1000)
	if err := auth.Save(cfg.AuthFile, auth.Credentials{User: "admin", Hash: h, Secret: auth.NewSecret()}, -1); err != nil {
		t.Fatal(err)
	}
	hd := srv(cfg)
	ck, csrf, _ := login(t, hd, "admin", "kata-sandi-uji-1")
	hdr := map[string]string{"Cookie": ck, "X-CSRF-Token": csrf}
	for _, c := range []struct{ path, body string }{
		{"/api/v1/docker/install", `{"source":"debian"}`},
		{"/api/v1/stacks", `{"name":"web","compose":"services: {}"}`},
		{"/api/v1/stacks/web/up", ``},
		{"/api/v1/stacks/web/pull", ``},
		{"/api/v1/stacks/web/remove", ``},
		{"/api/v1/stacks/web/env", ``},
		{"/api/v1/catalog/apps/backup", `{"stack":"web","app":"vaultwarden","paths":["/srv/stacks/web/.env"]}`},
	} {
		if w := post(hd, c.path, c.body, hdr); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"sudo": true`) {
			t.Errorf("%s tanpa sudo: HTTP %d %s", c.path, w.Code, w.Body)
		}
	}
	for _, p := range []string{"/api/v1/stacks/web/down", "/api/v1/stacks/web/restart"} {
		if w := post(hd, p, ``, hdr); w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: HTTP %d %s", p, w.Code, w.Body)
		}
	}
	if w := post(hd, "/api/v1/stacks/web/hancurkan", ``, hdr); w.Code != http.StatusBadRequest {
		t.Errorf("aksi asing: HTTP %d %s", w.Code, w.Body)
	}
	w := post(hd, "/api/v1/sudo", `{"password":"kata-sandi-uji-1"}`, hdr)
	for _, c := range w.Result().Cookies() {
		if c.Name == sudoCookie {
			hdr["Cookie"] = ck + "; " + c.Name + "=" + c.Value
		}
	}
	big, _ := json.Marshal(map[string]string{"name": "web", "compose": "services:\n" + strings.Repeat("  # komentar panjang\n", 1500)})
	if w := post(hd, "/api/v1/stacks", string(big), hdr); w.Code != http.StatusServiceUnavailable {
		t.Errorf("compose 30 KiB: HTTP %d %s", w.Code, w.Body)
	}
	if w := post(hd, "/api/v1/stacks", `{"name":"../etc","compose":"x"}`, hdr); w.Code != http.StatusBadRequest {
		t.Errorf("nama stack sembarang: HTTP %d", w.Code)
	}
	if w := post(hd, "/api/v1/stacks/web/up", ``, hdr); w.Code != http.StatusServiceUnavailable {
		t.Errorf("up dengan sudo: HTTP %d %s", w.Code, w.Body)
	}
}

// Jaringan & dasar host (10D): IP, SSH, kunci, firewall = kelas S; nama
// host/zona waktu dan Pertahankan cukup sesi.
func TestSystemKelasS(t *testing.T) {
	cfg := config.Default()
	cfg.AuthFile = filepath.Join(t.TempDir(), "auth")
	cfg.HelperSocket = filepath.Join(t.TempDir(), "tidak-ada.sock")
	h, _ := auth.HashPasswordIter("kata-sandi-uji-1", 1000)
	if err := auth.Save(cfg.AuthFile, auth.Credentials{User: "admin", Hash: h, Secret: auth.NewSecret()}, -1); err != nil {
		t.Fatal(err)
	}
	hd := srv(cfg)
	ck, csrf, _ := login(t, hd, "admin", "kata-sandi-uji-1")
	hdr := map[string]string{"Cookie": ck, "X-CSRF-Token": csrf}
	for _, c := range []struct{ path, body string }{
		{"/api/v1/system/net", `{"iface":"enp1s0","mode":"dhcp"}`},
		{"/api/v1/system/ssh", `{"password":false,"root_login":"no"}`},
		{"/api/v1/system/ssh/keys", `{"user":"admin","key":"ssh-ed25519 AAAA"}`},
		{"/api/v1/system/ssh/keys/remove", `{"user":"admin","fingerprint":"SHA256:x"}`},
		{"/api/v1/system/firewall", `{"enabled":true}`},
	} {
		if w := post(hd, c.path, c.body, hdr); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), `"sudo": true`) {
			t.Errorf("%s tanpa sudo: HTTP %d %s", c.path, w.Code, w.Body)
		}
	}
	for _, c := range []struct{ path, body string }{
		{"/api/v1/system/identity", `{"what":"timezone","value":"Asia/Jakarta"}`},
		{"/api/v1/system/keep", ``},
	} {
		if w := post(hd, c.path, c.body, hdr); w.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: HTTP %d %s", c.path, w.Code, w.Body)
		}
	}
	if w := post(hd, "/api/v1/system/identity", `{"what":"hostname","value":"Bad_Name"}`, hdr); w.Code != http.StatusBadRequest {
		t.Errorf("nama host sembarang: HTTP %d", w.Code)
	}
	w := post(hd, "/api/v1/sudo", `{"password":"kata-sandi-uji-1"}`, hdr)
	for _, c := range w.Result().Cookies() {
		if c.Name == sudoCookie {
			hdr["Cookie"] = ck + "; " + c.Name + "=" + c.Value
		}
	}
	for _, c := range []struct{ path, body string }{
		{"/api/v1/system/net", `{"iface":"enp1s0","mode":"static","address":"192.168.1.10/24","gateway":"10.0.0.1"}`},
		{"/api/v1/system/net", `{"iface":"enp1s0;reboot","mode":"dhcp"}`},
		{"/api/v1/system/ssh/keys", `{"user":"admin","key":"command=\"x\" ssh-ed25519 AAAA"}`},
		{"/api/v1/system/firewall", `{"enabled":true,"ports":["tcp:22;drop"]}`},
	} {
		if w := post(hd, c.path, c.body, hdr); w.Code != http.StatusBadRequest {
			t.Errorf("%s %s: HTTP %d %s", c.path, c.body, w.Code, w.Body)
		}
	}
}
