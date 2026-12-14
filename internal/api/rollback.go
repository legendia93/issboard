package api

// Putar balik dataset ke snapshot (kelas C). Rencana dihitung helper dari
// ZFS; daftar app yang dihentikan ditambahkan di sini dari container yang
// terlihat issboard. Menjalankannya lewat mutateS: kata sandi diketik ulang,
// dan nama snapshot diketik di dialog halaman.

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/ops"
)

func (s *Server) snapTarget(r *http.Request, snap string) error {
	ds, _, ok := strings.Cut(snap, "@")
	if !ok {
		return bad("%q bukan nama snapshot", snap)
	}
	return s.knownDataset(r, ds)
}

func (s *Server) handleRollbackPlan(w http.ResponseWriter, r *http.Request) {
	snap := r.URL.Query().Get("snapshot")
	if err := s.snapTarget(r, snap); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if s.conf().Demo {
		ds, _, _ := strings.Cut(snap, "@")
		writeJSON(w, http.StatusOK, ops.RollbackPlan{Snapshot: snap, Dataset: ds, Mount: "/" + ds, Written: 734 << 20,
			Newer:      []string{ds + "@autosnap_" + time.Now().Format("2006-01-02_15") + ":00:00_hourly"},
			NewerBytes: 12 << 20, Users: []string{"contoh-app", "contoh-db"}})
		return
	}
	out, err := s.helper(r, ops.Request{Action: ops.SnapRollbackPlan, Target: snap})
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	var p ops.RollbackPlan
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "rencana rollback tidak terbaca"})
		return
	}
	if p.Mount != "" {
		if cs, err := collector.CollectContainers(r.Context(), s.conf().DockerSocket); err == nil {
			p.Users = ops.ProjectUsers(cs, p.Mount)
		}
	}
	writeJSON(w, http.StatusOK, p)
}

// actSnapRollback: {"snapshot","newer"} — newer = jumlah snapshot lebih baru
// yang ditampilkan halaman; helper menolak bila jumlahnya sudah berubah.
func (s *Server) actSnapRollback(r *http.Request, actor string) (string, error) {
	var b struct {
		Snapshot string `json:"snapshot"`
		Newer    int64  `json:"newer"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if err := s.snapTarget(r, b.Snapshot); err != nil {
		return "", err
	}
	if b.Newer < 0 {
		return "", bad("jumlah snapshot tidak sah")
	}
	if s.conf().Demo {
		return demoOut(ops.SnapRollback, b.Snapshot), nil
	}
	return s.helper(r, ops.Request{Action: ops.SnapRollback, Target: b.Snapshot, Value: b.Newer, Actor: actor})
}
