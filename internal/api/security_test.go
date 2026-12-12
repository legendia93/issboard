package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/legendia93/issboard/internal/auth"
	"github.com/legendia93/issboard/internal/config"
)

// TOTP opsional: kata sandi benar tanpa kode = langkah kedua ("totp": true),
// kode salah ditolak, kode benar masuk. Mode sudo juga meminta kode.
func TestLoginDanSudoDenganTOTP(t *testing.T) {
	cfg := config.Default()
	cfg.AuthFile = filepath.Join(t.TempDir(), "auth")
	cfg.HelperSocket = filepath.Join(t.TempDir(), "tidak-ada.sock")
	h, _ := auth.HashPasswordIter("kata-sandi-uji-1", 1000)
	sec := auth.NewTOTPSecret()
	if err := auth.Save(cfg.AuthFile, auth.Credentials{User: "admin", Hash: h, Secret: auth.NewSecret(), TOTP: sec}, -1); err != nil {
		t.Fatal(err)
	}
	hd := srv(cfg)

	w := post(hd, "/api/v1/login", `{"user":"admin","password":"kata-sandi-uji-1"}`, nil)
	var body map[string]any
	json.Unmarshal(w.Body.Bytes(), &body)
	if w.Code != http.StatusUnauthorized || body["totp"] != true || len(w.Result().Cookies()) != 0 {
		t.Fatalf("tanpa kode: HTTP %d %v", w.Code, body)
	}
	if w := post(hd, "/api/v1/login", `{"user":"admin","password":"kata-sandi-uji-1","code":"000000"}`, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("kode salah: HTTP %d", w.Code)
	}
	code := auth.TOTPCode(sec, time.Now())
	w = post(hd, "/api/v1/login", `{"user":"admin","password":"kata-sandi-uji-1","code":"`+code+`"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("kode benar: HTTP %d %s", w.Code, w.Body)
	}
	var ck string
	var lb struct{ Csrf string }
	json.Unmarshal(w.Body.Bytes(), &lb)
	for _, c := range w.Result().Cookies() {
		if c.Name == cookieName {
			ck = c.Name + "=" + c.Value
		}
	}
	hdr := map[string]string{"Cookie": ck, "X-CSRF-Token": lb.Csrf}
	if w := post(hd, "/api/v1/sudo", `{"password":"kata-sandi-uji-1"}`, hdr); w.Code != http.StatusUnauthorized {
		t.Fatalf("sudo tanpa kode: HTTP %d", w.Code)
	}
	if w := post(hd, "/api/v1/sudo", `{"password":"kata-sandi-uji-1","code":"`+code+`"}`, hdr); w.Code != http.StatusOK {
		t.Fatalf("sudo dengan kode: HTTP %d %s", w.Code, w.Body)
	}
}

// system_actions_from: loopback+tailnet menolak aksi kelas S dari alamat lain,
// termasuk yang datang lewat cloudflared (loopback + CF-Connecting-IP).
func TestSystemActionsFrom(t *testing.T) {
	cfg := config.Default()
	cfg.AuthFile = filepath.Join(t.TempDir(), "auth")
	cfg.HelperSocket = filepath.Join(t.TempDir(), "tidak-ada.sock")
	cfg.SystemActionsFrom = "loopback+tailnet"
	h, _ := auth.HashPasswordIter("kata-sandi-uji-1", 1000)
	auth.Save(cfg.AuthFile, auth.Credentials{User: "admin", Hash: h, Secret: auth.NewSecret()}, -1)
	hd := srv(cfg)
	ck, csrf, _ := login(t, hd, "admin", "kata-sandi-uji-1")

	send := func(remote string, extra map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/disks/wipe", strings.NewReader(`{"device":"sdb"}`))
		r.RemoteAddr = remote
		r.Header.Set("Cookie", ck)
		r.Header.Set("X-CSRF-Token", csrf)
		for k, v := range extra {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		hd.ServeHTTP(w, r)
		return w
	}
	if w := send("192.0.2.7:5000", nil); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "system_actions_from") {
		t.Fatalf("dari luar: HTTP %d %s", w.Code, w.Body)
	}
	if w := send("127.0.0.1:5000", map[string]string{"CF-Connecting-IP": "198.51.100.9"}); !strings.Contains(w.Body.String(), "system_actions_from") {
		t.Fatalf("lewat tunnel harus ditolak: %s", w.Body)
	}
	for _, ok := range []string{"127.0.0.1:5000", "100.101.102.103:5000", "[fd7a:115c:a1e0::5]:5000"} {
		if w := send(ok, nil); strings.Contains(w.Body.String(), "system_actions_from") {
			t.Fatalf("%s ditolak: %s", ok, w.Body)
		}
	}
}
