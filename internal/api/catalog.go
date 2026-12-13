package api

// Fase 12A — Katalog alat sistem. Baca saja: daftar dari internal/catalog,
// versinya dari helper (apt.info). Memasang dan memperbarui memakai
// endpoint APT yang sudah ada (plan → run), jadi pagarnya sama persis.

import (
	"encoding/json"
	"net/http"

	"github.com/legendia93/issboard/internal/catalog"
	"github.com/legendia93/issboard/internal/ops"
)

type catalogTool struct {
	catalog.Tool
	Installed string `json:"installed,omitempty"`
	Candidate string `json:"candidate,omitempty"`
}

type catalogResponse struct {
	Categories []catalog.Category `json:"categories"`
	Tools      []catalogTool      `json:"tools"`
	// Error: versi gagal dibaca (helper mati, dsb.). Kartu tetap tampil,
	// hanya tanpa lencana terpasang.
	Error string `json:"error,omitempty"`
}

func (s *Server) handleCatalog(w http.ResponseWriter, r *http.Request) {
	var vers map[string]ops.AptVer
	var errText string
	if s.conf().Demo {
		vers = demoCatalogVers()
	} else if out, err := s.helper(r, ops.Request{Action: ops.AptInfo, Packages: catalog.Pkgs()}); err != nil {
		errText = err.Error()
	} else {
		var v struct {
			Pkgs map[string]ops.AptVer `json:"pkgs"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			errText = "jawaban helper tidak terbaca"
		}
		vers = v.Pkgs
	}
	resp := catalogResponse{Categories: catalog.Categories, Error: errText}
	for _, t := range catalog.Tools {
		v := vers[t.Pkg]
		resp.Tools = append(resp.Tools, catalogTool{Tool: t, Installed: v.Installed, Candidate: v.Candidate})
	}
	writeJSON(w, http.StatusOK, resp)
}

func demoCatalogVers() map[string]ops.AptVer {
	m := map[string]ops.AptVer{}
	for _, p := range catalog.Pkgs() {
		m[p] = ops.AptVer{Candidate: "1.0-1"}
	}
	m["restic"] = ops.AptVer{Installed: "0.17.3-1", Candidate: "0.17.3-1+deb13u1"}
	m["smartmontools"] = ops.AptVer{Installed: "7.4-3", Candidate: "7.4-3"}
	m["rsync"] = ops.AptVer{Installed: "3.4.1+ds1-5", Candidate: "3.4.1+ds1-5"}
	m["tmux"] = ops.AptVer{Installed: "3.5a-3", Candidate: "3.5a-3"}
	return m
}
