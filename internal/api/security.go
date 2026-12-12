package api

// Keamanan: TOTP opsional dan pembatas asal aksi sistem (plan 10.0, K1).

import (
	"net/http"
	"os"
	"time"

	"github.com/legendia93/issboard/internal/auth"
	"github.com/legendia93/issboard/internal/ops"
)

func (s *Server) handleSecurity(w http.ResponseWriter, r *http.Request) {
	c, _, _ := s.session(r)
	ip := clientIP(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"totp":                c.TOTPEnabled(),
		"system_actions_from": s.conf().SystemActionsFrom,
		"client":              ip,
		"client_local":        localOrTailnet(ip),
		"demo":                s.conf().Demo,
	})
}

// handleTOTPNew: rahasia baru + token setup bertanda tangan. Belum ada yang
// tersimpan — itu baru terjadi di enable, setelah kodenya terbukti cocok.
func (s *Server) handleTOTPNew(w http.ResponseWriter, r *http.Request) {
	c, sess, ok := s.session(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "perlu masuk dulu"})
		return
	}
	sec := auth.EncodeTOTP(auth.NewTOTPSecret())
	host, _ := os.Hostname()
	if s.conf().Demo {
		host = "demo-host"
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"secret": sec,
		"uri":    auth.TOTPURI(mustDecode(sec), sess.User, host),
		"token":  c.SetupToken(sess, sec, time.Now()),
	})
}

func mustDecode(s string) []byte { b, _ := auth.DecodeTOTP(s); return b }

func (s *Server) actTOTPEnable(r *http.Request, actor string) (string, error) {
	var b struct {
		Secret string `json:"secret"`
		Token  string `json:"token"`
		Code   string `json:"code"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	c, sess, ok := s.session(r)
	if !ok {
		return "", bad("perlu masuk dulu")
	}
	if !c.CheckSetupToken(sess, b.Secret, b.Token, time.Now()) {
		return "", bad("penyiapan kedaluwarsa — mulai lagi")
	}
	sec, err := auth.DecodeTOTP(b.Secret)
	if err != nil {
		return "", bad("%v", err)
	}
	if !auth.VerifyTOTP(sec, b.Code, time.Now()) {
		return "", bad("kode belum cocok — periksa jam HP, lalu ketik kode yang sedang tampil")
	}
	if s.conf().Demo {
		return demoOut(ops.AuthTOTP, "on"), nil
	}
	return s.helper(r, ops.Request{Action: ops.AuthTOTP, Name: "on", Secret: b.Secret, Actor: actor})
}

func (s *Server) actTOTPDisable(r *http.Request, actor string) (string, error) {
	if s.conf().Demo {
		return demoOut(ops.AuthTOTP, "off"), nil
	}
	return s.helper(r, ops.Request{Action: ops.AuthTOTP, Name: "off", Actor: actor})
}
