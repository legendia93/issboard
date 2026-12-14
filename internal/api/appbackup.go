package api

// 12C: app dari katalog (atau yang dipasang manual) langsung ditawarkan ke
// backup bawaan — Postgres-nya lewat pg_dumpall, .env + compose + folder
// datanya sebagai satu sumber berkas. Yang dikirim balik hanya pilihan dari
// daftar yang dihitung di sini; jalur tidak pernah diambil mentah dari form.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/legendia93/issboard/internal/backup"
	"github.com/legendia93/issboard/internal/catalog"
	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/ops"
)

type appBackupPG struct {
	Container string `json:"container"`
	In        bool   `json:"in"`
}

type appBackupPath struct {
	Path string `json:"path"`
	// Big: folder media (recordsize 1M di templat) — tidak dicentang bawaan
	// karena bisa jauh melebihi kuota tujuan.
	Big bool `json:"big,omitempty"`
	In  bool `json:"in"`
}

type appBackupPlan struct {
	Stack      string          `json:"stack"`
	Configured bool            `json:"configured"`
	PGName     string          `json:"pg_name"`
	FileName   string          `json:"file_name"`
	PG         []appBackupPG   `json:"pg"`
	Paths      []appBackupPath `json:"paths"`
	// NoDir: folder stack tidak diketahui (dipasang manual, tidak dikelola).
	NoDir bool `json:"no_dir,omitempty"`
}

func (s *Server) appBackupPlan(r *http.Request, stack, appID string) (appBackupPlan, error) {
	p := appBackupPlan{Stack: stack, PG: []appBackupPG{}, Paths: []appBackupPath{}}
	if err := ops.ValidStackName(stack); err != nil {
		return p, bad("%v", err)
	}
	var app *catalog.App
	for i := range catalog.Apps {
		if catalog.Apps[i].ID == appID {
			app = &catalog.Apps[i]
		}
	}
	if app == nil {
		return p, bad("app %q tidak ada di katalog", appID)
	}
	p.PGName = stack
	p.FileName = p.PGName + "-berkas"

	var view ops.BackupView
	if s.conf().Demo {
		view = ops.BackupView{Configured: true, Stacks: []ops.BackupStack{}, Files: []backup.FileSource{}}
	} else {
		out, err := s.helper(r, ops.Request{Action: ops.BackupGet})
		if err != nil {
			return p, err
		}
		if json.Unmarshal([]byte(out), &view) != nil {
			return p, fmt.Errorf("pengaturan backup tidak terbaca")
		}
	}
	p.Configured = view.Configured && view.Mode == "bawaan"
	inPG := map[string]bool{}
	for _, x := range view.Stacks {
		inPG[x.Container] = true
	}
	inPath := map[string]bool{}
	for _, f := range view.Files {
		for _, x := range f.Paths {
			inPath[x] = true
		}
	}

	var pgs []collector.PGContainer
	if s.conf().Demo {
		pgs = []collector.PGContainer{{Name: stack + "-postgres", Project: stack}}
	} else {
		pgs = s.collect(r).DB.Containers
	}
	for _, c := range pgs {
		if c.Project == stack {
			p.PG = append(p.PG, appBackupPG{Container: c.Name, In: inPG[c.Name]})
		}
	}

	st, err := s.stackList(r)
	if err != nil {
		return p, err
	}
	var dir, file string
	for _, x := range st.Stacks {
		if x.Name == stack {
			dir, file = x.Dir, x.File
		}
	}
	if dir == "" {
		p.NoDir = true
		return p, nil
	}
	add := func(path string, big bool) {
		p.Paths = append(p.Paths, appBackupPath{Path: path, Big: big, In: inPath[path]})
	}
	add(filepath.Join(dir, ".env"), false)
	if file != "" {
		add(filepath.Join(dir, file), false)
	}
	for _, sub := range app.Subs {
		name, _, _ := strings.Cut(sub, "@")
		name, rs, _ := strings.Cut(name, ":")
		// postgres: lewat pg_dumpall (salinan berkas DB yang jalan tidak
		// konsisten); cache: bisa dibangun ulang.
		if name == "postgres" || name == "cache" {
			continue
		}
		add(filepath.Join(dir, name), rs == "1M")
	}
	return p, nil
}

// handleAppBackupPlan: GET ?stack=&app= — apa yang bisa masuk backup.
func (s *Server) handleAppBackupPlan(w http.ResponseWriter, r *http.Request) {
	p, err := s.appBackupPlan(r, r.URL.Query().Get("stack"), r.URL.Query().Get("app"))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// actAppBackup: {"stack","app","containers":[…],"paths":[…]} — hanya yang
// ada di rencana; dicatat ke backup.env lewat helper (backup.add).
func (s *Server) actAppBackup(r *http.Request, actor string) (string, error) {
	var b struct {
		Stack      string   `json:"stack"`
		App        string   `json:"app"`
		Containers []string `json:"containers"`
		Paths      []string `json:"paths"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	p, err := s.appBackupPlan(r, b.Stack, b.App)
	if err != nil {
		return "", err
	}
	if !p.Configured {
		return "", bad("siapkan backup bawaan dulu (Database & backup)")
	}
	if len(b.Containers) == 0 && len(b.Paths) == 0 {
		return "", bad("pilih minimal satu yang dibackup")
	}
	c := &ops.BackupConfig{}
	for _, x := range b.Containers {
		ok := false
		for _, pg := range p.PG {
			ok = ok || pg.Container == x
		}
		if !ok {
			return "", bad("container %q bukan Postgres milik %s", x, b.Stack)
		}
		name := p.PGName
		if len(b.Containers) > 1 {
			name = x
		}
		c.Stacks = append(c.Stacks, ops.BackupStack{Name: name, Container: x, User: "auto"})
	}
	if len(b.Paths) > 0 {
		f := backup.FileSource{Name: p.FileName}
		for _, x := range b.Paths {
			ok := false
			for _, pp := range p.Paths {
				ok = ok || pp.Path == x
			}
			if !ok {
				return "", bad("jalur %q bukan milik %s", x, b.Stack)
			}
			f.Paths = append(f.Paths, x)
		}
		if err := backup.ValidFileSource(f); err != nil {
			return "", bad("%v", err)
		}
		c.Files = []backup.FileSource{f}
	}
	if s.conf().Demo {
		return demoOut(ops.BackupAdd, b.Stack), nil
	}
	return s.helper(r, ops.Request{Action: ops.BackupAdd, Backup: c, Actor: actor})
}
