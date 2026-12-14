package api

// Fase 10A — APT lewat halaman kelola. Kelas aksi (plan 10A):
//   - update daftar paket: A (mutate)
//   - pembaruan otomatis: B (mutate)
//   - upgrade / full-upgrade / pasang / hapus / komponen repo / repo vendor: S (mutateS,
//     kata sandi diketik ulang) — setara root: skrip postinst jalan sebagai root.
//
// Baca (keadaan, cari, rencana) cukup sesi. Validasi di sini penyaring awal;
// helper mencocokkan ulang dengan apt-cache/dpkg dan menyimulasikan lagi.

import (
	"net/http"
	"strings"
	"time"

	"github.com/legendia93/issboard/internal/ops"
)

// helperJSON meneruskan jawaban JSON helper apa adanya ke peramban.
func (s *Server) helperJSON(w http.ResponseWriter, r *http.Request, req ops.Request) {
	out, err := s.helper(r, req)
	if err != nil {
		code := http.StatusBadGateway
		switch err.(type) {
		case unavailable:
			code = http.StatusServiceUnavailable
		case badRequest:
			code = http.StatusBadRequest
		}
		writeJSON(w, code, map[string]any{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(out))
}

func (s *Server) handleApt(w http.ResponseWriter, r *http.Request) {
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, demoApt())
		return
	}
	s.helperJSON(w, r, ops.Request{Action: ops.AptStatus})
}

func (s *Server) handleAptSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(strings.ToLower(r.URL.Query().Get("q")))
	if err := ops.ValidSearch(q); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, map[string]any{"hits": []ops.AptHit{
			{Name: q, Desc: "(demo) paket contoh", Candidate: "1.0-1"},
			{Name: "lib" + q + "1", Desc: "(demo) pustaka contoh", Installed: "1.0-1", Candidate: "1.0-1"},
		}})
		return
	}
	s.helperJSON(w, r, ops.Request{Action: ops.AptSearch, Name: q})
}

// pkgList: "a,b" → [a b], tanpa elemen kosong.
func pkgList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) handleAptPlan(w http.ResponseWriter, r *http.Request) {
	op, pkgs := r.URL.Query().Get("op"), pkgList(r.URL.Query().Get("pkgs"))
	if !ops.PlanOp(op) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "operasi tidak dikenal"})
		return
	}
	if err := ops.ValidatePkgs(op, pkgs); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, demoPlan(op, pkgs))
		return
	}
	s.helperJSON(w, r, ops.Request{Action: ops.AptPlan, Target: op, Packages: pkgs})
}

func (s *Server) actAptUpdate(r *http.Request, actor string) (string, error) {
	if s.conf().Demo {
		return demoOut(ops.AptRun, "update"), nil
	}
	return s.helper(r, ops.Request{Action: ops.AptRun, Target: "update", Actor: actor})
}

func (s *Server) actAptRun(r *http.Request, actor string) (string, error) {
	var b struct {
		Op       string   `json:"op"`
		Packages []string `json:"packages"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if !ops.PlanOp(b.Op) {
		return "", bad("operasi tidak dikenal: %q", b.Op)
	}
	if err := ops.ValidatePkgs(b.Op, b.Packages); err != nil {
		return "", bad("%v", err)
	}
	if s.conf().Demo {
		s.demoAptAt.Store(time.Now().UnixMilli())
		return demoOut(ops.AptRun, b.Op+" "+strings.Join(b.Packages, " ")), nil
	}
	return s.helper(r, ops.Request{Action: ops.AptRun, Target: b.Op, Packages: b.Packages, Actor: actor})
}

func (s *Server) actAptComponent(r *http.Request, actor string) (string, error) {
	var b struct {
		Component string `json:"component"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if !ops.ValidComponent(b.Component) {
		return "", bad("komponen tidak dikenal: %q", b.Component)
	}
	if s.conf().Demo {
		return demoOut(ops.AptRun, "component "+b.Component), nil
	}
	return s.helper(r, ops.Request{Action: ops.AptRun, Target: "component", Name: b.Component, Actor: actor})
}

// actAptRepo: {"repo"} → repo vendor dari daftar tertutup (ops.VendorRepos)
// ditambahkan, kuncinya dicocokkan dengan sidik jari, lalu apt update.
func (s *Server) actAptRepo(r *http.Request, actor string) (string, error) {
	var b struct {
		Repo string `json:"repo"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if ops.VendorRepoByID(b.Repo) == nil {
		return "", bad("repo tidak dikenal: %q", b.Repo)
	}
	if s.conf().Demo {
		s.demoAptAt.Store(time.Now().UnixMilli())
		return demoOut(ops.AptRun, "repo "+b.Repo), nil
	}
	return s.helper(r, ops.Request{Action: ops.AptRun, Target: "repo", Name: b.Repo, Actor: actor})
}

func (s *Server) actAptUnattended(r *http.Request, actor string) (string, error) {
	var b struct {
		Mode string `json:"mode"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if !ops.ValidUnattended(b.Mode) {
		return "", bad("mode tidak dikenal: %q", b.Mode)
	}
	if s.conf().Demo {
		return demoOut(ops.AptRun, "unattended "+b.Mode), nil
	}
	return s.helper(r, ops.Request{Action: ops.AptRun, Target: "unattended", Name: b.Mode, Actor: actor})
}

// ---------- demo ----------

func demoApt() ops.AptState {
	up := time.Now().Add(-26 * time.Hour)
	return ops.AptState{
		Distro: "Debian GNU/Linux 13 (trixie)", Debian: true, Updated: &up,
		Upgradable: []ops.AptPkg{
			{Name: "libssl3t64", From: "3.5.1-1", To: "3.5.1-1+deb13u1", Security: true},
			{Name: "openssl", From: "3.5.1-1", To: "3.5.1-1+deb13u1", Security: true},
			{Name: "tzdata", From: "2025b-4", To: "2025b-4+deb13u1"},
		},
		New: []ops.AptPkg{}, Kept: []string{"linux-image-amd64"}, Security: 2,
		Reboot: true, RebootPkgs: []string{"linux-image-6.12.48+deb13-amd64"},
		Unattended: ops.Unattended{Installed: true, Enabled: true},
		Components: []ops.AptComponent{{Name: "contrib", On: true}, {Name: "non-free", On: false}, {Name: "non-free-firmware", On: true}},
	}
}

func demoPlan(op string, pkgs []string) ops.AptPlanResult {
	p := ops.AptPlanResult{Op: op, Packages: pkgs, Install: []ops.AptPkg{}, Upgrade: []ops.AptPkg{}, Remove: []ops.AptPkg{}}
	switch op {
	case "upgrade", "full-upgrade":
		p.Upgrade = demoApt().Upgradable
		p.Download = "4,321 kB"
		if op == "full-upgrade" {
			p.Install = []ops.AptPkg{{Name: "linux-image-6.12.48+deb13-amd64", To: "6.12.48-1"}}
			p.Download = "112 MB"
		} else {
			p.Kept = []string{"linux-image-amd64"}
		}
	case "upgrade-some":
		for _, u := range demoApt().Upgradable {
			for _, n := range pkgs {
				if n == u.Name {
					p.Upgrade = append(p.Upgrade, u)
				}
			}
		}
		for _, n := range pkgs {
			if n == "restic" {
				p.Upgrade = append(p.Upgrade, ops.AptPkg{Name: n, From: "0.17.3-1", To: "0.17.3-1+deb13u1"})
			}
		}
		p.Download = "1,234 kB"
	case "install":
		for _, n := range pkgs {
			p.Install = append(p.Install, ops.AptPkg{Name: n, To: "1.0-1"})
		}
		p.Download = "312 kB"
	case "remove":
		for _, n := range pkgs {
			p.Remove = append(p.Remove, ops.AptPkg{Name: n, From: "1.0-1"})
			if n == "openssh-server" {
				p.Blocked = append(p.Blocked, "openssh-server: jalan masuk SSH — tidak dihapus dari halaman ini")
			}
		}
	}
	return p
}

// demoJob: job apt pura-pura selama 12 detik sesudah "Jalankan" di mode
// demo — mengunduh lalu memasang — supaya bilah progres bisa dicoba.
func (s *Server) demoJob(name string) ops.JobInfo {
	at := s.demoAptAt.Load()
	if name != ops.AptJob || at == 0 {
		return ops.JobInfo{State: "none"}
	}
	el := time.Since(time.UnixMilli(at)).Seconds()
	const dur = 12.0
	if el >= dur {
		return ops.JobInfo{State: "ok", Log: "(demo) apt selesai — tidak ada yang benar-benar dijalankan\n"}
	}
	p := &ops.AptProgress{Phase: "download", Percent: el / 4 * 100, Msg: "Retrieving file"}
	if el >= 4 {
		pkgs := []string{"libssl3t64", "openssl", "tzdata", "restic"}
		f := (el - 4) / (dur - 4)
		p = &ops.AptProgress{Phase: "install", Percent: f * 100, Pkg: pkgs[int(f*float64(len(pkgs)))%len(pkgs)], Msg: "Unpacking"}
	}
	return ops.JobInfo{State: "running", Log: "(demo) apt berjalan…\n", Progress: p}
}
