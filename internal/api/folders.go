package api

// Folder biasa di semua dataset: mana yang sungguh perlu dijadikan dataset
// (app menumpang di dataset yang bukan miliknya), mana yang wajar (data di
// dalam dataset app sendiri, isi folder data container), dan sisa konversi
// yang bisa dihapus sekaligus.

import (
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/ops"
)

// classifyFolder mengisi UsedBy, Projects, Kind, dan Converted satu folder
// di dataset ds (mountpoint mp). dsSet: semua nama dataset.
func classifyFolder(f *ops.Folder, ds, mp string, cs []collector.Container, dsSet map[string]bool) {
	p := filepath.Join(mp, f.Name)
	f.UsedBy = folderUsers(cs, p)
	proj := map[string]bool{}
	in := func(x string) bool { x = filepath.Clean(x); return x == p || strings.HasPrefix(x, p+"/") }
	owners := map[string]bool{}
	inner := false
	for _, c := range cs {
		id := c.Project
		if id == "" {
			id = c.Name
		}
		if c.WorkDir != "" && filepath.Clean(c.WorkDir) == mp {
			owners[id] = true
		}
		hit := c.WorkDir != "" && in(c.WorkDir)
		for _, m := range c.Mounts {
			hit = hit || in(m)
			// Dataset ini sendiri di-mount ke container: folder di dalamnya
			// isi data app itu (mis. 18/ milik Postgres).
			inner = inner || filepath.Clean(m) == mp
		}
		if hit {
			proj[id] = true
		}
	}
	for x := range proj {
		f.Projects = append(f.Projects, x)
	}
	sort.Strings(f.Projects)

	if base, ok := ops.LeftoverBase(f.Name); ok {
		f.Kind, f.Converted = ops.FolderOld, dsSet[ds+"/"+base]
		return
	}
	if inner && !f.Compose {
		f.Kind = ops.FolderInner
		return
	}
	foreign := false
	for x := range proj {
		foreign = foreign || !owners[x]
	}
	switch {
	case f.Compose || foreign:
		f.Kind = ops.FolderShared
	case len(proj) > 0:
		f.Kind = ops.FolderApp
	default:
		f.Kind = ops.FolderUnused
	}
}

// folderEntry: satu folder biasa beserta dataset-nya.
type folderEntry struct {
	Dataset string `json:"dataset"`
	ops.Folder
}

// handleFolders (GET, baca saja): folder biasa di semua dataset yang
// ditampilkan — ringkasan halaman Dataset.
func (s *Server) handleFolders(w http.ResponseWriter, r *http.Request) {
	out := []folderEntry{}
	if s.conf().Demo {
		for _, d := range collector.DemoSnapshot().Datasets {
			for _, f := range ops.DemoFolders(d.Name) {
				out = append(out, folderEntry{d.Name, f})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"folders": out})
		return
	}
	mounts, err := ops.DatasetMounts(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"folders": out, "error": err.Error()})
		return
	}
	cs, _ := collector.CollectContainers(r.Context(), s.conf().DockerSocket)
	mps, dsSet := []string{}, map[string]bool{}
	for n, mp := range mounts {
		mps = append(mps, mp)
		dsSet[n] = true
	}
	names := make([]string, 0, len(mounts))
	for n := range mounts {
		if s.poolShown(n) {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		fs, err := ops.ListFolders(mounts[n], mps)
		if err != nil {
			continue
		}
		for i := range fs {
			classifyFolder(&fs[i], n, mounts[n], cs, dsSet)
			out = append(out, folderEntry{n, fs[i]})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": out})
}

// poolShown: pool dataset ini ditampilkan (pools: di config, kosong = semua).
func (s *Server) poolShown(ds string) bool {
	if len(s.conf().Pools) == 0 {
		return true
	}
	pool, _, _ := strings.Cut(ds, "/")
	for _, p := range s.conf().Pools {
		if p == pool {
			return true
		}
	}
	return false
}

// actFolderDestroyOld: {"items":[{"dataset","name"}]} — hapus sisa konversi
// sekaligus. Tiap folder harus bernama <nama>.issboard-lama-<waktu>, dataset
// penggantinya ada, dan tidak dipakai container mana pun. Dikerjakan satu per
// satu; yang gagal disebut, sisanya tetap jalan.
func (s *Server) actFolderDestroyOld(r *http.Request, actor string) (string, error) {
	var b struct {
		Items []folderReq `json:"items"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if len(b.Items) == 0 || len(b.Items) > 32 {
		return "", bad("pilih 1–32 folder")
	}
	var dsSet map[string]bool
	var cs []collector.Container
	if !s.conf().Demo {
		names, err := ops.DatasetNames(r.Context())
		if err != nil {
			return "", err
		}
		dsSet = map[string]bool{}
		for _, n := range names {
			dsSet[n] = true
		}
		if cs, err = collector.CollectContainers(r.Context(), s.conf().DockerSocket); err != nil {
			return "", fmt.Errorf("tidak bisa memeriksa container yang memakai folder: %w", err)
		}
	}
	seen := map[string]bool{}
	for _, it := range b.Items {
		base, ok := ops.LeftoverBase(it.Name)
		if !ok {
			return "", bad("%s bukan sisa konversi (*.issboard-lama-…)", it.Name)
		}
		if seen[it.Dataset+"/"+it.Name] {
			return "", bad("%s disebut dua kali", it.Name)
		}
		seen[it.Dataset+"/"+it.Name] = true
		p, err := s.folderTarget(r, it)
		if err != nil {
			return "", err
		}
		if s.conf().Demo {
			continue
		}
		if !dsSet[it.Dataset+"/"+base] {
			return "", bad("%s: dataset pengganti %s/%s tidak ada — periksa dulu, hapus satu per satu bila memang tidak perlu", it.Name, it.Dataset, base)
		}
		if u := folderUsers(cs, p); len(u) > 0 {
			return "", bad("%s masih dipakai container %s", it.Name, strings.Join(u, ", "))
		}
	}
	if s.conf().Demo {
		return demoOut(ops.DirDestroy, fmt.Sprintf("%d folder sisa konversi", len(b.Items))), nil
	}
	var lines []string
	failed := 0
	for _, it := range b.Items {
		out, err := s.helper(r, ops.Request{Action: ops.DirDestroy, Target: it.Dataset, Name: it.Name, Actor: actor})
		if err != nil {
			failed++
			lines = append(lines, fmt.Sprintf("✗ %s/%s: %v", it.Dataset, it.Name, err))
			continue
		}
		lines = append(lines, "✓ "+strings.TrimSpace(out))
	}
	msg := strings.Join(lines, "\n")
	if failed > 0 {
		return msg, fmt.Errorf("%d dari %d folder gagal dihapus", failed, len(b.Items))
	}
	return msg, nil
}

// actFolderConvertMany: {"items":[{"dataset","name"}]} — beberapa folder
// jadi dataset dalam satu job (dikelompokkan per proyek; container tiap
// kelompok berhenti sekali). Sisa konversi dan isi folder data container
// ditolak.
func (s *Server) actFolderConvertMany(r *http.Request, actor string) (string, error) {
	var b struct {
		Items []folderReq `json:"items"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if len(b.Items) == 0 || len(b.Items) > ops.ConvertMax {
		return "", bad("pilih 1–%d folder", ops.ConvertMax)
	}
	var cs []collector.Container
	if !s.conf().Demo {
		var err error
		if cs, err = collector.CollectContainers(r.Context(), s.conf().DockerSocket); err != nil {
			return "", fmt.Errorf("tidak bisa memeriksa container: %w", err)
		}
	}
	seen := map[string]bool{}
	var list []string
	for _, it := range b.Items {
		k := it.Dataset + "/" + it.Name
		if seen[k] {
			return "", bad("%s disebut dua kali", k)
		}
		seen[k] = true
		p, err := s.folderTarget(r, it)
		if err != nil {
			return "", err
		}
		if err := ops.ValidName(it.Name); err != nil {
			return "", bad("%s: nama folder tidak bisa jadi nama dataset — %v", k, err)
		}
		f := ops.Folder{Name: it.Name}
		classifyFolder(&f, it.Dataset, filepath.Dir(p), cs, nil)
		if s.conf().Demo {
			for _, d := range ops.DemoFolders(it.Dataset) {
				if d.Name == it.Name {
					f.Kind = d.Kind
				}
			}
		}
		switch f.Kind {
		case ops.FolderOld:
			return "", bad("%s adalah sisa konversi — hapus, bukan dijadikan dataset", k)
		case ops.FolderInner:
			return "", bad("%s ada di dalam folder data container — biarkan", k)
		}
		list = append(list, k)
	}
	if s.conf().Demo {
		return demoOut(ops.DirConvertMany, strings.Join(list, ", ")), nil
	}
	return s.helper(r, ops.Request{Action: ops.DirConvertMany, Folders: list, Actor: actor})
}
