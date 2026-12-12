package api

// Disk & folder: ukuran folder yang dipantau. Hanya untuk yang sudah masuk —
// nama isi folder (mis. di /home) bukan untuk dashboard baca yang terbuka.
// Filesystem sendiri ikut /api/v1/status, seperti pool.

import (
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/ops"
)

type dirsResponse struct {
	collector.DirReport
	Watch   []string `json:"watch"`
	Running bool     `json:"running"`
	Error   string   `json:"error,omitempty"`
}

func (s *Server) handleDirs(w http.ResponseWriter, r *http.Request) {
	c := s.conf()
	if c.Demo {
		writeJSON(w, http.StatusOK, demoDirs())
		return
	}
	resp := dirsResponse{Watch: c.WatchDirs}
	if resp.Watch == nil {
		resp.Watch = []string{}
	}
	rep, err := collector.ReadDirCache(c.DirsCache)
	resp.DirReport = rep
	if err != nil {
		resp.Error = err.Error()
	}
	if resp.Dirs == nil {
		resp.Dirs = []collector.DirSize{}
	}
	if out, err := exec.CommandContext(r.Context(), "systemctl", "show", "issboard-dirs.service", "-p", "ActiveState").Output(); err == nil {
		resp.Running = strings.Contains(string(out), "=activating")
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) actDirsRefresh(r *http.Request, actor string) (string, error) {
	if s.conf().Demo {
		return demoOut(ops.DirsRefresh, ""), nil
	}
	if len(s.conf().WatchDirs) == 0 {
		return "", bad("belum ada folder yang dipantau")
	}
	if _, err := s.helper(r, ops.Request{Action: ops.DirsRefresh, Actor: actor}); err != nil {
		return "", err
	}
	return "menghitung ukuran folder — hasilnya muncul di halaman ini setelah selesai", nil
}

func demoDirs() dirsResponse {
	return dirsResponse{
		Watch: []string{"/srv/stacks", "/var/lib/docker", "/home"},
		DirReport: collector.DirReport{Present: true, WrittenAt: time.Now().Add(-7 * time.Hour), Dirs: []collector.DirSize{
			{Path: "/srv/stacks", Size: 48 << 30, Files: 120344, TookMS: 8400, Others: 2, Top: []collector.DirChild{
				{Name: "foto", Size: 31 << 30, Dir: true}, {Name: "app", Size: 9 << 30, Dir: true},
				{Name: "pesan", Size: 6 << 30, Dir: true}, {Name: "langganan", Size: 2 << 30, Dir: true},
				{Name: "compose.yaml", Size: 4 << 10},
			}},
			{Path: "/var/lib/docker", Size: 23 << 30, Files: 402113, TookMS: 21000, Skipped: []string{"/var/lib/docker/overlay2/3f1c…/merged"}, Top: []collector.DirChild{
				{Name: "overlay2", Size: 18 << 30, Dir: true}, {Name: "volumes", Size: 4 << 30, Dir: true}, {Name: "image", Size: 600 << 20, Dir: true},
			}},
			{Path: "/home", Size: 3 << 30, Files: 9012, TookMS: 900, Top: []collector.DirChild{
				{Name: "admin", Size: 3 << 30, Dir: true},
			}},
		}},
	}
}
