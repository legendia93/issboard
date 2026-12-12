package api

import (
	"net/http"

	"github.com/legendia93/issboard/internal/collector"
)

type disksResponse struct {
	Disks []collector.Disk `json:"disks"`
	// ZFS: zpool bisa dipanggil. false = ZFS belum terpasang (atau zpool
	// gagal) — panduan ZFS mulai dari langkah memasang.
	ZFS   bool   `json:"zfs"`
	Error string `json:"error,omitempty"`
	Demo  bool   `json:"demo,omitempty"`
	// SecureBoot "on"/"off"/""; SignedZFS: modul ZFS distro sudah
	// ditandatangani (Ubuntu). on + !signed = peringatan sebelum memasang.
	SecureBoot string `json:"secure_boot,omitempty"`
	SignedZFS  bool   `json:"signed_zfs,omitempty"`
}

// handleDisks: disk fisik + nama by-id + anggota pool mana. Butuh sesi —
// nomor seri disk bukan untuk halaman baca yang terbuka.
func (s *Server) handleDisks(w http.ResponseWriter, r *http.Request) {
	c := s.conf()
	if c.Demo {
		writeJSON(w, http.StatusOK, disksResponse{Disks: collector.DemoDisks(), ZFS: true, Demo: true})
		return
	}
	pools, perr := collector.CollectPools(r.Context(), c.Pools)
	resp := disksResponse{ZFS: perr == nil}
	if !resp.ZFS {
		resp.SecureBoot, resp.SignedZFS = collector.SecureBoot("/"), collector.SignedZFS("/")
	}
	ds, err := collector.CollectDisks("/", pools)
	if err != nil {
		resp.Error = err.Error()
	}
	if ds == nil {
		ds = []collector.Disk{}
	}
	resp.Disks = ds
	writeJSON(w, http.StatusOK, resp)
}

// handleContainerStats: CPU, memori, jaringan, disk per container yang jalan.
// Butuh sesi: satu panggilan menyibukkan Docker ~1 detik per container, dan
// itu bukan untuk halaman yang bisa dibuka siapa saja berulang-ulang.
func (s *Server) handleContainerStats(w http.ResponseWriter, r *http.Request) {
	c := s.conf()
	type resp struct {
		Stats []collector.ContainerStats `json:"stats"`
		Error string                     `json:"error,omitempty"`
	}
	if c.Demo {
		writeJSON(w, http.StatusOK, resp{Stats: collector.DemoStats(collector.DemoSnapshot().Containers)})
		return
	}
	cs, err := collector.CollectContainers(r.Context(), c.DockerSocket)
	if err != nil {
		writeJSON(w, http.StatusOK, resp{Stats: []collector.ContainerStats{}, Error: err.Error()})
		return
	}
	st := collector.CollectStats(r.Context(), c.DockerSocket, cs)
	if st == nil {
		st = []collector.ContainerStats{}
	}
	writeJSON(w, http.StatusOK, resp{Stats: st})
}
