package api

// Fase 12A — Katalog alat sistem. Baca saja: daftar dari internal/catalog,
// versinya dari helper (apt.info). Memasang dan memperbarui memakai
// endpoint APT yang sudah ada (plan → run), jadi pagarnya sama persis.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/legendia93/issboard/internal/catalog"
	"github.com/legendia93/issboard/internal/ops"
)

type catalogTool struct {
	catalog.Tool
	Installed string `json:"installed,omitempty"`
	Candidate string `json:"candidate,omitempty"`
}

// catalogApp: kartu rak App + stack yang sudah dibuat darinya.
type catalogApp struct {
	catalog.App
	Installed []installedApp `json:"installed"`
}

type installedApp struct {
	Stack   string `json:"stack"`
	Version string `json:"version"`
	Pool    string `json:"pool,omitempty"`
	Running int    `json:"running"`
	Total   int    `json:"total"`
}

type catalogResponse struct {
	Categories []catalog.Category `json:"categories"`
	Tools      []catalogTool      `json:"tools"`
	// Rak App (12B). Docker: Docker terpasang (tanpanya App hanya bisa
	// dilihat). Pools: tempat stack baru boleh dibuat.
	AppCategories []catalog.Category `json:"app_categories"`
	Apps          []catalogApp       `json:"apps"`
	Docker        bool               `json:"docker"`
	Pools         []string           `json:"pools"`
	AppError      string             `json:"app_error,omitempty"`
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
	resp := catalogResponse{Categories: catalog.Categories, Error: errText, AppCategories: catalog.AppCategories, Pools: []string{}}
	for _, t := range catalog.Tools {
		v := vers[t.Pkg]
		resp.Tools = append(resp.Tools, catalogTool{Tool: t, Installed: v.Installed, Candidate: v.Candidate})
	}
	st, err := s.stackList(r)
	if err != nil {
		resp.AppError = err.Error()
	}
	resp.Docker = st.Docker
	if st.Pools != nil {
		resp.Pools = st.Pools
	}
	for _, a := range catalog.Apps {
		ca := catalogApp{App: a, Installed: []installedApp{}}
		for _, x := range st.Stacks {
			if id, ver, ok := catalog.ParseMark(x.Catalog); ok && id == a.ID {
				ca.Installed = append(ca.Installed, installedApp{Stack: x.Name, Version: ver, Pool: x.Pool, Running: x.Running, Total: x.Total})
			}
		}
		resp.Apps = append(resp.Apps, ca)
	}
	writeJSON(w, http.StatusOK, resp)
}

// stackList: daftar stack dari helper (atau demo).
func (s *Server) stackList(r *http.Request) (ops.StackListResult, error) {
	if s.conf().Demo {
		return ops.StackListResult{Docker: true, Pools: []string{"kolam"}, Stacks: []ops.Stack{
			{Name: "app-a", Dir: "/kolam/stacks/app-a", Pool: "kolam", Running: 2, Total: 2},
			{Name: "vault", Dir: "/kolam/stacks/vault", Pool: "kolam", Running: 1, Total: 1, Catalog: "vaultwarden@1.36.0"},
		}}, nil
	}
	out, err := s.helper(r, ops.Request{Action: ops.StackList})
	if err != nil {
		return ops.StackListResult{}, err
	}
	var st ops.StackListResult
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		return st, fmt.Errorf("daftar stack tidak terbaca")
	}
	return st, nil
}

// ---------- pasang & perbarui app (kelas S: compose jalan sebagai root) ----------

// actAppInstall: {"app","name","pool","port"} → stack baru dari templat,
// rahasia .env dibangkitkan di sini, lalu `compose up -d` sebagai job.
func (s *Server) actAppInstall(r *http.Request, actor string) (string, error) {
	var b struct {
		App  string `json:"app"`
		Name string `json:"name"`
		Pool string `json:"pool"`
		Port int    `json:"port"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	a, ok := catalog.FindApp(b.App)
	if !ok {
		return "", bad("app tidak dikenal: %q", b.App)
	}
	if err := ops.ValidStackName(b.Name); err != nil {
		return "", bad("%v", err)
	}
	if b.Pool != "" {
		if err := ops.ValidPoolName(b.Pool); err != nil {
			return "", bad("%v", err)
		}
	}
	if b.Port < 1024 || b.Port > 65535 {
		return "", bad("port harus 1024–65535")
	}
	st, err := s.stackList(r)
	if err != nil {
		return "", err
	}
	if !st.Docker {
		return "", bad("Docker belum terpasang — siapkan dulu di menu Siapkan Docker")
	}
	for _, x := range st.Stacks {
		if x.Name == b.Name {
			return "", bad("stack %s sudah ada — pilih nama lain", b.Name)
		}
	}
	for _, x := range st.External {
		if x.Name == b.Name {
			return "", bad("proyek compose %s sudah berjalan dari %s — pilih nama lain", b.Name, x.Dir)
		}
	}
	if b.Pool != "" && !contains(st.Pools, b.Pool) {
		return "", bad("pool %s tidak tersedia untuk stack", b.Pool)
	}
	if !s.conf().Demo {
		if used, err := listening(); err == nil && used[b.Port] {
			return "", bad("port %d sudah dipakai di host ini — pilih port lain", b.Port)
		}
	}
	compose, err := a.Compose()
	if err != nil {
		return "", err
	}
	env, err := a.Env(b.Port)
	if err != nil {
		return "", err
	}
	if s.conf().Demo {
		return demoOut("app.install", a.ID+" → "+b.Name), nil
	}
	out, err := s.helper(r, ops.Request{Action: ops.StackSave, Target: b.Name, Name: b.Pool, Compose: compose, Env: env, Subs: a.Subs, Actor: actor})
	if err != nil {
		return out, err
	}
	up, err := s.helper(r, ops.Request{Action: ops.StackOp, Target: b.Name, Name: "up", Actor: actor})
	if err != nil {
		return out + "\n" + up, fmt.Errorf("stack dibuat, tapi gagal dinyalakan: %w", err)
	}
	return out + "\n" + up, nil
}

// actAppUpdate: {"name"} → compose.yaml ditulis ulang dengan versi templat
// sekarang (.env tetap), lalu pull + up sebagai job.
func (s *Server) actAppUpdate(r *http.Request, actor string) (string, error) {
	var b struct {
		Name string `json:"name"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if err := ops.ValidStackName(b.Name); err != nil {
		return "", bad("%v", err)
	}
	st, err := s.stackList(r)
	if err != nil {
		return "", err
	}
	var a catalog.App
	cur := ""
	for _, x := range st.Stacks {
		if x.Name != b.Name {
			continue
		}
		id, ver, ok := catalog.ParseMark(x.Catalog)
		if !ok {
			return "", bad("stack %s tidak dibuat dari katalog", b.Name)
		}
		if a, ok = catalog.FindApp(id); !ok {
			return "", bad("app %s tidak ada lagi di katalog", id)
		}
		cur = ver
	}
	if cur == "" {
		return "", bad("stack %s tidak ditemukan", b.Name)
	}
	if cur == a.Version {
		return "", bad("%s sudah versi %s", b.Name, cur)
	}
	compose, err := a.Compose()
	if err != nil {
		return "", err
	}
	if s.conf().Demo {
		return demoOut("app.update", b.Name+" "+cur+" → "+a.Version), nil
	}
	out, err := s.helper(r, ops.Request{Action: ops.StackSave, Target: b.Name, Compose: compose, KeepEnv: true, Subs: a.Subs, Actor: actor})
	if err != nil {
		return out, err
	}
	pull, err := s.helper(r, ops.Request{Action: ops.StackOp, Target: b.Name, Name: "pull", Actor: actor})
	if err != nil {
		return out + "\n" + pull, fmt.Errorf("compose diperbarui ke %s, tapi pull gagal dimulai: %w", a.Version, err)
	}
	return out + "\n" + pull, nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// listening: port TCP yang sedang LISTEN di host (IPv4 + IPv6), dari
// /proc/net — issboard berbagi namespace jaringan dengan host, jadi port
// yang diterbitkan Docker (docker-proxy) ikut terlihat.
func listening() (map[int]bool, error) {
	used := map[int]bool{}
	var firstErr error
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		fh, err := os.Open(f)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		parseListen(bufio.NewScanner(fh), used)
		fh.Close()
	}
	if len(used) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return used, nil
}

// parseListen: baris "sl local_address rem_address st ..." — st 0A = LISTEN.
func parseListen(sc *bufio.Scanner, used map[int]bool) {
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 || f[3] != "0A" {
			continue
		}
		_, hexPort, ok := strings.Cut(f[1], ":")
		if !ok {
			continue
		}
		if p, err := strconv.ParseInt(hexPort, 16, 32); err == nil {
			used[int(p)] = true
		}
	}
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
