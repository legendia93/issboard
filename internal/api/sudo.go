package api

// Mode sudo (plan 10.0, K1): aksi kelas S — memasang paket, membuat atau
// menghancurkan pool, mengosongkan disk — meminta kata sandi diketik ulang,
// berlaku auth.SudoTTL. Sesi biasa saja tidak cukup.

import (
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/legendia93/issboard/internal/auth"
)

const sudoCookie = "issboard_sudo"

func (s *Server) sudoOK(r *http.Request, c auth.Credentials, sess auth.Session) bool {
	ck, err := r.Cookie(sudoCookie)
	return err == nil && c.CheckSudo(sess, ck.Value, time.Now())
}

// handleSudo: POST {"password": "..."} → cookie sudo. Sesi + CSRF tetap
// wajib, dan tebakan salah dihitung pembatas login yang sama: mode sudo
// bukan jalan kedua untuk menebak kata sandi.
func (s *Server) handleSudo(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "asal permintaan ditolak"})
		return
	}
	c, sess, ok := s.session(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "perlu masuk dulu"})
		return
	}
	if !c.CheckCSRF(sess, r.Header.Get("X-CSRF-Token")) {
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "token CSRF tidak cocok — muat ulang halaman"})
		return
	}
	ip, now := clientIP(r), time.Now()
	if ok, wait := s.limiter.Allowed(ip, now); !ok {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false,
			"error": fmt.Sprintf("terlalu banyak percobaan gagal — coba lagi %d menit lagi", int(wait.Minutes())+1)})
		return
	}
	var b struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&b); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "permintaan tidak terbaca"})
		return
	}
	if !c.Verify(sess.User, b.Password) {
		s.limiter.Fail(ip, now)
		log.Printf("audit: sudo GAGAL user=%q ip=%s", sess.User, ip)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "kata sandi salah"})
		return
	}
	if c.TOTPEnabled() && !auth.VerifyTOTP(c.TOTP, b.Code, now) {
		s.limiter.Fail(ip, now)
		log.Printf("audit: sudo GAGAL (kode TOTP) user=%q ip=%s", sess.User, ip)
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "totp": true, "error": "kode TOTP salah atau kedaluwarsa"})
		return
	}
	s.limiter.Reset(ip)
	http.SetCookie(w, &http.Cookie{
		Name: sudoCookie, Value: c.SudoToken(sess, now), Path: "/",
		MaxAge: int(auth.SudoTTL.Seconds()), HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
	log.Printf("audit: sudo ok user=%q ip=%s", sess.User, ip)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ttl_s": int(auth.SudoTTL.Seconds())})
}

// mutateS = mutate + mode sudo. Tanpa cookie sudo yang sah jawabannya 403
// dengan "sudo": true — halaman lalu menanyakan kata sandi dan mengulang.
func (s *Server) mutateS(action string, h func(r *http.Request, actor string) (string, error)) http.HandlerFunc {
	inner := s.mutate(action, h)
	return func(w http.ResponseWriter, r *http.Request) {
		// system_actions_from (K1): aksi sistem hanya dari mesin itu sendiri
		// atau tailnet. Dari cloudflared, clientIP adalah alamat pengunjung
		// aslinya — jadi lewat tunnel tetap ditolak.
		if s.conf().SystemActionsFrom == "loopback+tailnet" && !localOrTailnet(clientIP(r)) {
			writeJSON(w, http.StatusForbidden, map[string]any{"ok": false,
				"error": "aksi sistem hanya diizinkan dari localhost atau tailnet (system_actions_from)"})
			return
		}
		if c, sess, ok := s.session(r); ok && !s.conf().Demo && !s.sudoOK(r, c, sess) {
			writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "sudo": true,
				"error": "aksi ini meminta kata sandi diketik ulang"})
			return
		}
		inner(w, r)
	}
}

var tailnet4 = mustCIDR("100.64.0.0/10")
var tailnet6 = mustCIDR("fd7a:115c:a1e0::/48")

func mustCIDR(c string) *net.IPNet {
	_, n, err := net.ParseCIDR(c)
	if err != nil {
		panic(err)
	}
	return n
}

func localOrTailnet(addr string) bool {
	ip := net.ParseIP(addr)
	return ip != nil && (ip.IsLoopback() || tailnet4.Contains(ip) || tailnet6.Contains(ip))
}
