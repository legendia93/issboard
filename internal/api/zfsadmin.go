package api

// Fase 10B — ZFS dari nol lewat halaman kelola. Aksi yang tidak bisa
// dibatalkan atau setara root (pasang ZFS, buat/hancurkan/ekspor pool,
// kosongkan disk, hapus zvol) lewat mutateS: kata sandi diketik ulang.
// Validasi di sini hanya penyaring awal; helper mencocokkan ulang semuanya
// dengan daftar dari sistem sendiri.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/ops"
)

// ---------- job ----------

func (s *Server) handleJob(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if !ops.ValidJob(name) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "job tidak dikenal"})
		return
	}
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, ops.JobInfo{State: "none"})
		return
	}
	resp, err := ops.Call(r.Context(), s.conf().HelperSocket, ops.Request{Action: ops.JobStatus, Target: name})
	if err != nil || !resp.OK {
		msg := resp.Error
		if err != nil {
			msg = err.Error()
		}
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": msg})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(resp.Output))
}

func (s *Server) actZFSInstall(r *http.Request, actor string) (string, error) {
	if s.conf().Demo {
		return demoOut(ops.ZFSInstall, ""), nil
	}
	return s.helper(r, ops.Request{Action: ops.ZFSInstall, Actor: actor})
}

// ---------- disk & pool ----------

func (s *Server) actDiskWipe(r *http.Request, actor string) (string, error) {
	var b struct {
		Device string `json:"device"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if !collector.KernelDiskName.MatchString(b.Device) {
		return "", bad("nama disk tidak sah: %q", b.Device)
	}
	if s.conf().Demo {
		return demoOut(ops.DiskWipe, b.Device), nil
	}
	return s.helper(r, ops.Request{Action: ops.DiskWipe, Target: b.Device, Actor: actor})
}

func (s *Server) actPoolCreate(r *http.Request, actor string) (string, error) {
	var b struct {
		Name    string   `json:"name"`
		Layout  string   `json:"layout"`
		Devices []string `json:"devices"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if err := ops.ValidPoolName(b.Name); err != nil {
		return "", bad("%v", err)
	}
	min, ok := ops.MinDisks[b.Layout]
	if !ok {
		return "", bad("bentuk pool tidak dikenal: %q", b.Layout)
	}
	if len(b.Devices) < min {
		return "", bad("%s butuh minimal %d disk", b.Layout, min)
	}
	if s.conf().Demo {
		return demoOut(ops.PoolCreate, fmt.Sprintf("%s %s %v", b.Name, b.Layout, b.Devices)), nil
	}
	return s.helper(r, ops.Request{Action: ops.PoolCreate, Target: b.Name, Layout: b.Layout, Devices: b.Devices, Actor: actor})
}

func (s *Server) handleImportable(w http.ResponseWriter, r *http.Request) {
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, map[string]any{"pools": []ops.ImportablePool{{Name: "pool-lama", ID: "1234567890", State: "ONLINE"}}})
		return
	}
	resp, err := ops.Call(r.Context(), s.conf().HelperSocket, ops.Request{Action: ops.PoolImportList})
	if err == nil && !resp.OK {
		err = fmt.Errorf("%s", resp.Error)
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"pools": []ops.ImportablePool{}, "error": err.Error()})
		return
	}
	var ps []ops.ImportablePool
	_ = json.Unmarshal([]byte(resp.Output), &ps)
	writeJSON(w, http.StatusOK, map[string]any{"pools": ps})
}

// poolUsedBy: container yang me-mount sesuatu di bawah dataset pool ini.
// Docker tidak terjangkau = tolak: tidak bisa memastikan berarti tidak aman.
func (s *Server) poolUsedBy(ctx context.Context, pool string) error {
	names, err := ops.DatasetNames(ctx)
	if err != nil {
		return err
	}
	var mps []string
	for _, n := range names {
		if n == pool || strings.HasPrefix(n, pool+"/") {
			if mp, err := ops.Mountpoint(ctx, n); err == nil && strings.HasPrefix(mp, "/") {
				mps = append(mps, strings.TrimSuffix(mp, "/"))
			}
		}
	}
	cs, err := collector.CollectContainers(ctx, s.conf().DockerSocket)
	if err != nil {
		return fmt.Errorf("tidak bisa memeriksa container yang memakai pool ini: %w", err)
	}
	for _, c := range cs {
		for _, m := range c.Mounts {
			for _, mp := range mps {
				if m == mp || strings.HasPrefix(m, mp+"/") {
					return bad("masih dipakai container %s (%s) — hentikan & hapus container itu dulu", c.Name, m)
				}
			}
		}
	}
	return nil
}

var poolOps = map[string]string{"export": ops.PoolExport, "import": ops.PoolImport, "byid": ops.PoolByID, "destroy": ops.PoolDestroy}

func (s *Server) actPoolOp(r *http.Request, actor string) (string, error) {
	name, op := r.PathValue("name"), r.PathValue("op")
	action, ok := poolOps[op]
	if !ok {
		return "", bad("aksi pool tidak dikenal: %q", op)
	}
	if err := ops.ValidPoolName(name); err != nil {
		return "", bad("%v", err)
	}
	if s.conf().Demo {
		return demoOut(action, name), nil
	}
	if op == "destroy" || op == "export" {
		if err := s.poolUsedBy(r.Context(), name); err != nil {
			return "", err
		}
	}
	return s.helper(r, ops.Request{Action: action, Target: name, Actor: actor})
}

// ---------- zvol ----------

type zvol struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
	UsedBytes int64  `json:"used_bytes"`
	BlockSize int64  `json:"block_size"`
	// Sparse: tanpa refreservation — ruangnya baru diambil saat ditulis.
	Sparse bool   `json:"sparse"`
	Device string `json:"device"`
}

func parseZvols(out string) []zvol {
	zs := []zvol{}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 5 {
			continue
		}
		n := func(s string) int64 { v, _ := strconv.ParseInt(s, 10, 64); return v }
		zs = append(zs, zvol{Name: f[0], SizeBytes: n(f[1]), UsedBytes: n(f[2]), BlockSize: n(f[3]),
			Sparse: n(f[4]) == 0, Device: "/dev/zvol/" + f[0]})
	}
	return zs
}

// handleZvols: zfs list bisa dijalankan tanpa root.
func (s *Server) handleZvols(w http.ResponseWriter, r *http.Request) {
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, map[string]any{"zvols": []zvol{
			{Name: "pool-cepat/vm/win11", SizeBytes: 80 << 30, UsedBytes: 31 << 30, BlockSize: 16 << 10, Sparse: true, Device: "/dev/zvol/pool-cepat/vm/win11"},
		}, "block_sizes": ops.BlockSizes})
		return
	}
	out, err := ops.RunOut(r.Context(), "zfs", "list", "-Hp", "-t", "volume", "-o", "name,volsize,used,volblocksize,refreservation")
	resp := map[string]any{"zvols": parseZvols(out), "block_sizes": ops.BlockSizes}
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) actZvol(r *http.Request, actor string) (string, error) {
	var b struct {
		Parent    string `json:"parent"`
		Name      string `json:"name"`
		Zvol      string `json:"zvol"`
		Size      int64  `json:"size"`
		Sparse    bool   `json:"sparse"`
		BlockSize string `json:"block_size"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	req := ops.Request{Actor: actor}
	switch r.PathValue("op") {
	case "create":
		if err := s.knownDataset(r, b.Parent); err != nil {
			return "", err
		}
		if err := ops.ValidName(b.Name); err != nil {
			return "", bad("%v", err)
		}
		req.Action, req.Target, req.Name, req.Value, req.Sparse, req.BlockSize = ops.ZvolCreate, b.Parent, b.Name, b.Size, b.Sparse, b.BlockSize
	case "resize":
		req.Action, req.Target, req.Value = ops.ZvolResize, b.Zvol, b.Size
	default:
		return "", bad("aksi zvol tidak dikenal")
	}
	if s.conf().Demo {
		return demoOut(req.Action, req.Target+" "+b.Name), nil
	}
	return s.helper(r, req)
}

func (s *Server) actZvolDestroy(r *http.Request, actor string) (string, error) {
	var b struct {
		Zvol string `json:"zvol"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if s.conf().Demo {
		return demoOut(ops.ZvolDestroy, b.Zvol), nil
	}
	return s.helper(r, ops.Request{Action: ops.ZvolDestroy, Target: b.Zvol, Actor: actor})
}
