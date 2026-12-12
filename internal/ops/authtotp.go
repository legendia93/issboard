package ops

// TOTP (opsional, plan 10.0 K1). Berkas kredensial milik root
// (0640 root:issboard) — issboard sendiri tidak bisa menulisnya, dan itu
// disengaja — jadi menyalakan/mematikan TOTP lewat helper. Rahasianya datang
// di Request.Secret, yang tidak dicatat di log audit.

import (
	"fmt"
	"os"
	"syscall"

	"github.com/legendia93/issboard/internal/auth"
)

var AuthFile = "/etc/issboard/auth"

func authTOTP(req Request) (string, error) {
	c, err := auth.Load(AuthFile)
	if err != nil {
		return "", err
	}
	switch req.Name {
	case "on":
		sec, err := auth.DecodeTOTP(req.Secret)
		if err != nil {
			return "", err
		}
		c.TOTP = sec
	case "off":
		if !c.TOTPEnabled() {
			return "TOTP memang sudah mati", nil
		}
		c.TOTP = nil
	default:
		return "", fmt.Errorf("totp: on atau off")
	}
	// Grup berkas (issboard) dipertahankan: tanpa itu dashboard tidak bisa
	// membaca kredensialnya lagi dan semua orang terkunci.
	gid := -1
	if fi, err := os.Stat(AuthFile); err == nil && os.Geteuid() == 0 {
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			gid = int(st.Gid)
		}
	}
	if err := auth.Save(AuthFile, c, gid); err != nil {
		return "", err
	}
	if req.Name == "on" {
		return "TOTP menyala — kode 6 digit diminta saat masuk dan mode sudo", nil
	}
	return "TOTP dimatikan", nil
}
