package api

// Mode sudo (plan 10.0, K1): aksi kelas S — memasang paket, membuat atau
// menghancurkan pool, mengosongkan disk — meminta kata sandi diketik ulang,
// berlaku auth.SudoTTL. Sesi biasa saja tidak cukup.

import (
	"encoding/json"
	"fmt"
	"log"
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
		if c, sess, ok := s.session(r); ok && !s.conf().Demo && !s.sudoOK(r, c, sess) {
			writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "sudo": true,
				"error": "aksi ini meminta kata sandi diketik ulang"})
			return
		}
		inner(w, r)
	}
}
