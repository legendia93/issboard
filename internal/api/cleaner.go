package api

// Pembersih: penggunaan ruang + aksi bersih-bersih. APT dan journal lewat
// issboard-helper (root); Docker lewat socket Docker.
//
// Setiap aksi Docker mengambil daftar SEGAR lalu memeriksa ulang aturan yang
// sama dengan yang dipakai halaman (dipakai container → tolak, terkunci
// clean_keep → tolak, volume masih dirujuk → tolak). Halaman yang basi satu
// menit tidak boleh jadi alasan sesuatu terhapus.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/ops"
)

type cleanerResponse struct {
	Host        *ops.HostClean         `json:"host,omitempty"`
	HostError   string                 `json:"host_error,omitempty"`
	Docker      *collector.DockerClean `json:"docker,omitempty"`
	DockerError string                 `json:"docker_error,omitempty"`
	Keep        []string               `json:"keep"`
	JournalMin  int64                  `json:"journal_min"`
	JournalMax  int64                  `json:"journal_max"`
	Demo        bool                   `json:"demo,omitempty"`
}

func (s *Server) handleCleaner(w http.ResponseWriter, r *http.Request) {
	c := s.conf()
	resp := cleanerResponse{Keep: c.CleanKeep, JournalMin: ops.JournalMinSize, JournalMax: ops.JournalMaxSize, Demo: c.Demo}
	if c.Demo {
		h, d := demoCleaner(c.CleanKeep)
		resp.Host, resp.Docker = &h, &d
		writeJSON(w, http.StatusOK, resp)
		return
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		res, err := ops.Call(r.Context(), c.HelperSocket, ops.Request{Action: ops.CleanStatus})
		switch {
		case err != nil:
			resp.HostError = err.Error()
		case !res.OK:
			resp.HostError = res.Error
		default:
			var h ops.HostClean
			if err := json.Unmarshal([]byte(res.Output), &h); err != nil {
				resp.HostError = "jawaban helper tidak terbaca: " + err.Error()
			} else {
				resp.Host = &h
			}
		}
	}()
	go func() {
		defer wg.Done()
		d, err := collector.DockerCleanInfo(r.Context(), c.DockerSocket, c.CleanKeep)
		if err != nil {
			resp.DockerError = err.Error()
		} else {
			resp.Docker = &d
		}
	}()
	wg.Wait()
	writeJSON(w, http.StatusOK, resp)
}

var hostCleanOps = map[string]string{
	"apt-clean": ops.AptClean, "autoremove": ops.AptAutoremove, "purge": ops.AptPurge, "journal": ops.JournalVacuum,
}

func (s *Server) actCleanHost(r *http.Request, actor string) (string, error) {
	action, ok := hostCleanOps[r.PathValue("op")]
	if !ok {
		return "", bad("pembersihan tidak dikenal: %q", r.PathValue("op"))
	}
	var b struct {
		Bytes int64 `json:"bytes"`
	}
	if action == ops.JournalVacuum {
		if err := decode(r, &b); err != nil {
			return "", err
		}
		if b.Bytes < ops.JournalMinSize || b.Bytes > ops.JournalMaxSize {
			return "", bad("target journal harus antara %d MiB dan %d GiB", ops.JournalMinSize>>20, ops.JournalMaxSize>>30)
		}
	}
	if s.conf().Demo {
		return demoOut(action, ""), nil
	}
	return s.helper(r, ops.Request{Action: action, Value: b.Bytes, Actor: actor})
}

// freshDocker: daftar segar untuk memeriksa ulang sebelum menghapus.
func (s *Server) freshDocker(r *http.Request) (collector.DockerClean, error) {
	if s.conf().Demo {
		_, d := demoCleaner(s.conf().CleanKeep)
		return d, nil
	}
	return collector.DockerCleanInfo(r.Context(), s.conf().DockerSocket, s.conf().CleanKeep)
}

func (s *Server) actCleanImages(r *http.Request, _ string) (string, error) {
	var b struct {
		IDs []string `json:"ids"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if len(b.IDs) == 0 || len(b.IDs) > 100 {
		return "", bad("pilih 1–100 image")
	}
	d, err := s.freshDocker(r)
	if err != nil {
		return "", err
	}
	byID := map[string]collector.CleanImage{}
	for _, im := range d.Images {
		byID[im.ID] = im
	}
	// Semua diperiksa dulu, baru ada yang dihapus: satu pilihan yang tidak
	// sah membatalkan seluruh permintaan, bukan berhenti di tengah jalan.
	var todo []collector.CleanImage
	for _, id := range b.IDs {
		im, ok := byID[id]
		switch {
		case !ok:
			return "", bad("image %.19s… sudah tidak ada", id)
		case len(im.UsedBy) > 0:
			return "", bad("image %s dipakai container %v", label(im), im.UsedBy)
		case im.Locked != "":
			return "", bad("image %s terkunci pola %q (clean_keep di Pengaturan)", label(im), im.Locked)
		}
		todo = append(todo, im)
	}
	var freed int64
	for i, im := range todo {
		if s.conf().Demo {
			freed += im.Size
			continue
		}
		if err := collector.RemoveImage(r.Context(), s.conf().DockerSocket, im); err != nil {
			return fmt.Sprintf("%d dari %d terhapus", i, len(todo)), fmt.Errorf("%s: %w", label(im), err)
		}
		freed += im.Size
	}
	out := fmt.Sprintf("%d image dihapus, ±%s", len(todo), human(freed))
	if s.conf().Demo {
		out = "(demo) " + out + " — tidak ada yang benar-benar dihapus"
	}
	return out, nil
}

func label(im collector.CleanImage) string {
	if len(im.Tags) > 0 {
		return im.Tags[0]
	}
	if len(im.ID) > 19 {
		return im.ID[7:19]
	}
	return im.ID
}

func (s *Server) actCleanVolume(r *http.Request, _ string) (string, error) {
	var b struct {
		Name string `json:"name"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	d, err := s.freshDocker(r)
	if err != nil {
		return "", err
	}
	for _, v := range d.Volumes {
		if v.Name != b.Name {
			continue
		}
		if v.Refs != 0 {
			return "", bad("volume %s masih dirujuk %d container", v.Name, v.Refs)
		}
		if s.conf().Demo {
			return demoOut("volume.remove", v.Name), nil
		}
		if err := collector.RemoveVolume(r.Context(), s.conf().DockerSocket, v.Name); err != nil {
			return "", err
		}
		return "volume " + v.Name + " dihapus", nil
	}
	return "", bad("volume %q tidak ada", b.Name)
}

var pruneLabels = map[string]string{
	"images": "image dangling", "containers": "container berhenti", "build": "build cache",
}

func (s *Server) actCleanPrune(r *http.Request, _ string) (string, error) {
	what := r.PathValue("what")
	lbl, ok := pruneLabels[what]
	if !ok {
		return "", bad("prune tidak dikenal: %q", what)
	}
	if s.conf().Demo {
		return demoOut("prune", lbl), nil
	}
	freed, err := collector.Prune(r.Context(), s.conf().DockerSocket, what)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s dibersihkan, %s dibebaskan", lbl, human(freed)), nil
}

func human(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

// demoCleaner: memuat semua kasus yang ingin terlihat — image rollback,
// terkunci, dipakai, dangling; volume yatim anonim & bernama; kernel baru.
func demoCleaner(keep []string) (ops.HostClean, collector.DockerClean) {
	h := ops.HostClean{
		AptCacheBytes: 212 << 20, Autoremove: []string{"linux-image-6.12.104+deb13-amd64", "libllvm18"},
		AutoremoveBytes: 498_000_000, Residual: []string{"nginx-common", "snapd"},
		JournalBytes: 623 << 20,
		Kernel:       ops.Kernels{Running: "6.12.113+deb13-amd64", Installed: []string{"6.12.113+deb13-amd64", "6.12.121+deb13-amd64"}, Reboot: true},
		AptLog:       []string{"Reading package lists...", "Removing linux-image-6.12.99+deb13-amd64 (6.12.99-1) ...", "Generating grub configuration file ..."},
	}
	mk := func(id string, size int64, days int, used []string, tags ...string) collector.CleanImage {
		return collector.CleanImage{ID: "sha256:" + id, Tags: tags, Size: size, UsedBy: used,
			Created: time.Now().Unix() - int64(days)*86400}
	}
	imgs := []collector.CleanImage{
		mk("a1"+pad, 412<<20, 2, []string{"toko-app-1"}, "local/toko:v0.88"),
		mk("a2"+pad, 409<<20, 9, nil, "local/toko:v0.87"),
		mk("a3"+pad, 405<<20, 20, nil, "local/toko:v0.86"),
		mk("b1"+pad, 260<<20, 30, nil, "local/kasir-landing:v1.1.2"),
		mk("c1"+pad, 45<<20, 60, nil, "restic/restic:0.18.1"),
		mk("c2"+pad, 8<<20, 90, nil, "alpine:3.20"),
		mk("c3"+pad, 240<<20, 40, nil, "postgres:15-alpine"),
		mk("d1"+pad, 110<<20, 120, nil, "prom/snmp-exporter:v0.26.0"),
		mk("e1"+pad, 380<<20, 15, nil),
		mk("f1"+pad, 280<<20, 5, []string{"cadangan-db-1"}, "postgres:16"),
	}
	for i := range imgs {
		collector.Classify(&imgs[i], keep)
	}
	d := collector.DockerClean{
		Images: imgs,
		Volumes: []collector.CleanVolume{
			{Name: "36f83f9c" + pad[:56], Size: 18 << 20, Anonymous: true, Created: "2026-09-02T10:11:12Z"},
			{Name: "toko_pgdata", Size: 1 << 30, Refs: 1},
			{Name: "lama_cache", Size: 54 << 20, Created: "2026-03-01T08:00:00Z"},
		},
		Stopped:      []collector.CleanContainer{{Name: "toko-migrate-1", Image: "local/toko:v0.88", Status: "Exited (0) 2 days ago", Size: 12 << 10}},
		BuildCache:   0,
		BuildReclaim: 0,
	}
	return h, d
}

const pad = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789ab"

// handleImages: semua image Docker + ukurannya, baca saja (Docker → Image).
func (s *Server) handleImages(w http.ResponseWriter, r *http.Request) {
	c := s.conf()
	type resp struct {
		Images []collector.DockerImage `json:"images"`
		Error  string                  `json:"error,omitempty"`
	}
	if c.Demo {
		_, d := demoCleaner(c.CleanKeep)
		out := resp{Images: []collector.DockerImage{}}
		for i, im := range d.Images {
			sh := int64(-1)
			if i%3 == 0 {
				sh = im.Size / 3
			}
			out.Images = append(out.Images, collector.DockerImage{CleanImage: im, Shared: sh})
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	imgs, err := collector.DockerImages(r.Context(), c.DockerSocket, c.CleanKeep)
	if err != nil {
		writeJSON(w, http.StatusOK, resp{Images: []collector.DockerImage{}, Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp{Images: imgs})
}
