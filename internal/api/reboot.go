package api

import (
	"net/http"
	"time"

	"github.com/legendia93/issboard/internal/ops"
)

func (s *Server) handleReboot(w http.ResponseWriter, r *http.Request) {
	if s.conf().Demo {
		up := int64(41*86400 + 5*3600)
		writeJSON(w, http.StatusOK, ops.RebootInfo{
			Uptime: up, BootedAt: time.Now().Add(-time.Duration(up) * time.Second).Truncate(time.Minute),
			Kernel: "6.12.113+deb13-amd64", Newest: "6.12.121+deb13-amd64", Needed: true,
		})
		return
	}
	writeJSON(w, http.StatusOK, ops.ReadRebootInfo(r.Context()))
}

// actRebootSchedule: body {at: unix detik}; 0 = "sekarang" (1 menit lagi,
// masih bisa dibatalkan). Menit dihitung dengan jam SERVER, bukan browser.
func (s *Server) actRebootSchedule(r *http.Request, actor string) (string, error) {
	var b struct {
		At int64 `json:"at"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	min := int64(1)
	if b.At != 0 {
		d := time.Until(time.Unix(b.At, 0))
		min = int64((d + time.Minute - 1) / time.Minute)
	}
	if min < 1 || min > ops.RebootMaxMinutes {
		return "", bad("jadwal reboot harus 1 menit sampai 7 hari dari sekarang")
	}
	if s.conf().Demo {
		return demoOut(ops.RebootSchedule, time.Now().Add(time.Duration(min)*time.Minute).Format("2006-01-02 15:04")), nil
	}
	return s.helper(r, ops.Request{Action: ops.RebootSchedule, Value: min, Actor: actor})
}

func (s *Server) actRebootCancel(r *http.Request, actor string) (string, error) {
	if s.conf().Demo {
		return demoOut(ops.RebootCancel, ""), nil
	}
	return s.helper(r, ops.Request{Action: ops.RebootCancel, Actor: actor})
}
