package ops

// Reboot host: sekarang (dengan jeda 1 menit) atau terjadwal, dan batal.
//
// Selalu lewat `shutdown -r +N`, tidak pernah `systemctl reboot` langsung:
// jadwal disimpan logind, tampil ke semua yang login (wall), dan bisa
// dibatalkan sampai detik terakhir — termasuk "sekarang", yang sebenarnya
// "satu menit lagi". Jawaban helper juga sempat kembali ke halaman sebelum
// mesinnya mati.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	RebootSchedule = "reboot.schedule"
	RebootCancel   = "reboot.cancel"
	// RebootMaxMinutes: jadwal paling jauh 7 hari. Lebih dari itu lebih
	// mungkin salah ketik daripada rencana.
	RebootMaxMinutes = 7 * 24 * 60
	scheduledFile    = "/run/systemd/shutdown/scheduled"
)

type RebootInfo struct {
	Uptime   int64      `json:"uptime"` // detik
	BootedAt time.Time  `json:"booted_at"`
	Kernel   string     `json:"kernel"`
	Newest   string     `json:"newest"` // kernel terbaru di /lib/modules
	Needed   bool       `json:"needed"`
	At       *time.Time `json:"at,omitempty"` // jadwal logind, kalau ada
	Mode     string     `json:"mode,omitempty"`
	// AptBusy: pekerjaan apt pembersih sedang jalan — reboot di tengah dpkg
	// bisa meninggalkan paket setengah terpasang.
	AptBusy bool `json:"apt_busy"`
}

// ReadRebootInfo dibaca issboard sendiri (bukan root): semua sumbernya
// terbuka untuk dibaca siapa pun.
func ReadRebootInfo(ctx context.Context) RebootInfo {
	var r RebootInfo
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			v, _ := strconv.ParseFloat(f[0], 64)
			r.Uptime = int64(v)
			r.BootedAt = time.Now().Add(-time.Duration(r.Uptime) * time.Second).Truncate(time.Minute)
		}
	}
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		r.Kernel = strings.TrimSpace(string(b))
	}
	if ents, err := os.ReadDir("/lib/modules"); err == nil {
		var ks []string
		for _, e := range ents {
			// Hanya kernel yang benar-benar bisa di-boot: punya vmlinuz.
			if _, err := os.Stat(filepath.Join("/boot", "vmlinuz-"+e.Name())); err == nil {
				ks = append(ks, e.Name())
			}
		}
		sort.Slice(ks, func(i, j int) bool { return compareVersions(ks[i], ks[j]) < 0 })
		if len(ks) > 0 {
			r.Newest = ks[len(ks)-1]
		}
	}
	r.Needed = r.Newest != "" && r.Kernel != "" && compareVersions(r.Newest, r.Kernel) > 0
	if b, err := os.ReadFile(scheduledFile); err == nil {
		r.At, r.Mode = parseScheduled(string(b))
	}
	if out, _ := exec.CommandContext(ctx, "systemctl", "is-active", aptUnit+".service").Output(); strings.TrimSpace(string(out)) == "active" {
		r.AptBusy = true
	}
	return r
}

// parseScheduled membaca berkas jadwal logind: USEC=<mikrodetik epoch>, MODE=.
func parseScheduled(s string) (*time.Time, string) {
	var at *time.Time
	mode := ""
	for _, l := range strings.Split(s, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if !ok {
			continue
		}
		switch k {
		case "USEC":
			if us, err := strconv.ParseInt(v, 10, 64); err == nil && us > 0 {
				t := time.UnixMicro(us)
				at = &t
			}
		case "MODE":
			mode = v
		}
	}
	return at, mode
}

func (e *Executor) rebootSchedule(ctx context.Context, minutes int64) (string, error) {
	if minutes < 1 || minutes > RebootMaxMinutes {
		return "", fmt.Errorf("jadwal reboot harus 1 menit sampai 7 hari dari sekarang")
	}
	if out, _ := e.Run(ctx, "systemctl", "is-active", aptUnit+".service"); strings.TrimSpace(out) == "active" {
		return "", fmt.Errorf("pekerjaan apt sedang berjalan — tunggu selesai dulu, reboot di tengah dpkg bisa merusak paket")
	}
	if _, err := e.Run(ctx, "shutdown", "-r", "+"+strconv.FormatInt(minutes, 10),
		"issboard: reboot dijadwalkan dari halaman kelola"); err != nil {
		return "", err
	}
	at := e.Now().Add(time.Duration(minutes) * time.Minute)
	return "reboot dijadwalkan " + at.Format("2006-01-02 15:04") + " — bisa dibatalkan sampai saat itu", nil
}

func (e *Executor) rebootCancel(ctx context.Context) (string, error) {
	if _, err := e.Run(ctx, "shutdown", "-c", "issboard: jadwal reboot dibatalkan"); err != nil {
		return "", err
	}
	return "jadwal reboot dibatalkan", nil
}
