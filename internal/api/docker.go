package api

// Fase 10C — Docker & stack lewat halaman kelola. Kelas aksi:
//   - pasang Docker, simpan stack, up/pull, hapus stack, baca .env: S
//     (mutateS) — compose sembarang bisa me-mount / dan jalan sebagai root;
//     .env biasanya memuat kata sandi.
//   - down / restart: B (mutate).
//
// Validasi di sini penyaring awal; helper mencari ulang stack dari folder
// stack yang ditemukannya sendiri.

import (
	"net/http"
	"strconv"

	"github.com/legendia93/issboard/internal/ops"
)

func (s *Server) handleDocker(w http.ResponseWriter, r *http.Request) {
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, ops.DockerState{Installed: true, Active: true, Version: "26.1.5", Compose: "plugin",
			ComposeVersion: "2.26.1", Source: "debian", DataRoot: "/var/lib/docker", LogDriver: "json-file",
			Group: true, Distro: "Debian GNU/Linux 13 (trixie)", Supported: true, Pools: []string{"kolam"}})
		return
	}
	s.helperJSON(w, r, ops.Request{Action: ops.DockerStatus})
}

func (s *Server) actDockerInstall(r *http.Request, actor string) (string, error) {
	var b struct {
		Source string `json:"source"`
		Pool   string `json:"pool"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if !ops.ValidDockerSource(b.Source) {
		return "", bad("sumber Docker tidak dikenal: %q", b.Source)
	}
	if b.Pool != "" {
		if err := ops.ValidPoolName(b.Pool); err != nil {
			return "", bad("%v", err)
		}
	}
	if s.conf().Demo {
		return demoOut(ops.DockerInstall, b.Source+" "+b.Pool), nil
	}
	return s.helper(r, ops.Request{Action: ops.DockerInstall, Name: b.Source, Target: b.Pool, Actor: actor})
}

func (s *Server) handleStacks(w http.ResponseWriter, r *http.Request) {
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, ops.StackListResult{
			Stacks: []ops.Stack{
				{Name: "app-a", Dir: "/kolam/stacks/app-a", File: "compose.yaml", Pool: "kolam", Running: 2, Total: 2},
				{Name: "uptime", Dir: "/srv/stacks/uptime", File: "compose.yaml", Running: 0, Total: 1},
			},
			External: []ops.ExternalStack{{Name: "app-b", Dir: "/kolam/prod/app-b", Running: 3, Total: 3}},
			Roots:    []ops.StackRoot{{Dir: "/srv/stacks"}, {Pool: "kolam", Dir: "/kolam/stacks"}},
			Pools:    []string{"kolam"}, Docker: true,
		})
		return
	}
	s.helperJSON(w, r, ops.Request{Action: ops.StackList})
}

func (s *Server) handleStack(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := ops.ValidStackName(name); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, map[string]any{"stack": ops.Stack{Name: name, Dir: "/srv/stacks/" + name, File: "compose.yaml"},
			"compose": "services:\n  web:\n    image: nginx:stable\n    restart: unless-stopped\n    ports:\n      - \"127.0.0.1:8080:80\"\n", "has_env": true})
		return
	}
	s.helperJSON(w, r, ops.Request{Action: ops.StackGet, Target: name})
}

func (s *Server) handleStackLogs(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := ops.ValidStackName(name); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	tail, _ := strconv.ParseInt(r.URL.Query().Get("tail"), 10, 64)
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, map[string]any{"log": "web-1  | 2026-12-12T10:00:00Z (demo) nginx siap\n"})
		return
	}
	out, err := s.helper(r, ops.Request{Action: ops.StackLogs, Target: name, Value: tail})
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"log": out})
}

func (s *Server) actStackEnv(r *http.Request, actor string) (string, error) {
	name := r.PathValue("name")
	if err := ops.ValidStackName(name); err != nil {
		return "", bad("%v", err)
	}
	if s.conf().Demo {
		return "TZ=Asia/Jakarta\n", nil
	}
	return s.helper(r, ops.Request{Action: ops.StackEnv, Target: name, Actor: actor})
}

func (s *Server) actStackSave(r *http.Request, actor string) (string, error) {
	var b struct {
		Name    string `json:"name"`
		Pool    string `json:"pool"`
		Compose string `json:"compose"`
		Env     string `json:"env"`
		KeepEnv bool   `json:"keep_env"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if err := ops.ValidStackName(b.Name); err != nil {
		return "", bad("%v", err)
	}
	if b.Pool != "" {
		if err := ops.ValidPoolName(b.Pool); err != nil {
			return "", bad("%v", err)
		}
	}
	if len(b.Compose) == 0 || len(b.Compose) > ops.MaxCompose || len(b.Env) > ops.MaxEnv {
		return "", bad("compose.yaml wajib diisi (maks %d KiB), .env maks %d KiB", ops.MaxCompose>>10, ops.MaxEnv>>10)
	}
	if s.conf().Demo {
		return demoOut(ops.StackSave, b.Name), nil
	}
	return s.helper(r, ops.Request{Action: ops.StackSave, Target: b.Name, Name: b.Pool, Compose: b.Compose, Env: b.Env, KeepEnv: b.KeepEnv, Actor: actor})
}

// stackOpRoute: satu jalur untuk semua aksi stack; kelasnya dipilih di sini
// dari daftar, bukan dari jalur yang dipilih peramban.
func (s *Server) stackOpRoute() http.HandlerFunc {
	sudo, plain := s.mutateS("stack.op", s.actStackOp(true)), s.mutate("stack.op", s.actStackOp(false))
	return func(w http.ResponseWriter, r *http.Request) {
		if stackOpClass[r.PathValue("op")] {
			sudo(w, r)
			return
		}
		plain(w, r)
	}
}

// stackOpClass: up, pull, remove — kelas S (true). down, restart — B.
var stackOpClass = map[string]bool{"up": true, "pull": true, "remove": true, "down": false, "restart": false}

func (s *Server) actStackOp(sudo bool) func(r *http.Request, actor string) (string, error) {
	return func(r *http.Request, actor string) (string, error) {
		name, op := r.PathValue("name"), r.PathValue("op")
		if err := ops.ValidStackName(name); err != nil {
			return "", bad("%v", err)
		}
		if c, ok := stackOpClass[op]; !ok || c != sudo {
			return "", bad("aksi stack tidak dikenal di jalur ini: %q", op)
		}
		if s.conf().Demo {
			return demoOut(ops.StackOp, op+" "+name), nil
		}
		return s.helper(r, ops.Request{Action: ops.StackOp, Target: name, Name: op, Actor: actor})
	}
}

// actStackAdopt: {"dir": "/jalur/proyek", "on": true} — ambil alih proyek
// compose di luar akar stack (atau lepas, on=false). Helper memeriksa bahwa
// Docker memang menyebut folder itu sebagai working_dir proyek compose.
func (s *Server) actStackAdopt(r *http.Request, actor string) (string, error) {
	var b struct {
		Dir string `json:"dir"`
		On  bool   `json:"on"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if err := ops.ValidWatchDir(b.Dir); err != nil {
		return "", bad("%v", err)
	}
	on := "off"
	if b.On {
		on = "on"
	}
	if s.conf().Demo {
		return demoOut(ops.StackAdopt, b.Dir+" "+on), nil
	}
	return s.helper(r, ops.Request{Action: ops.StackAdopt, Target: b.Dir, Name: on, Actor: actor})
}

// actDockerLogs: batasi log container di Docker yang sudah ada (job:
// daemon.json, restart Docker, nyalakan lagi container yang tadi jalan).
func (s *Server) actDockerLogs(r *http.Request, actor string) (string, error) {
	if s.conf().Demo {
		return demoOut(ops.DockerLogs, ""), nil
	}
	return s.helper(r, ops.Request{Action: ops.DockerLogs, Actor: actor})
}
