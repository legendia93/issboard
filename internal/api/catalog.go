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
	"path/filepath"
	"strconv"
	"strings"

	"github.com/legendia93/issboard/internal/catalog"
	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/ops"
)

type catalogTool struct {
	catalog.Tool
	Installed string `json:"installed,omitempty"`
	Candidate string `json:"candidate,omitempty"`
	// Docker: image setara yang ada di host (restic/restic:0.18.1) — alatnya
	// sudah dipakai lewat Docker walau paketnya tidak terpasang.
	Docker string `json:"docker,omitempty"`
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
	Root    string `json:"root,omitempty"`
	Dir     string `json:"dir,omitempty"`
	Running int    `json:"running"`
	Total   int    `json:"total"`
	// Manual: dipasang di luar katalog (dikenali dari image container);
	// tidak bisa diperbarui dari sini.
	Manual bool `json:"manual,omitempty"`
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
	// Roots: akar stack pilihan (tank/prod) — tempat lain untuk app baru.
	Roots    []ops.StackRoot `json:"roots"`
	AppError string          `json:"app_error,omitempty"`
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
	imgs := s.imageTags(r)
	for _, t := range catalog.Tools {
		v := vers[t.Pkg]
		resp.Tools = append(resp.Tools, catalogTool{Tool: t, Installed: v.Installed, Candidate: v.Candidate, Docker: imgs[t.Image]})
	}
	st, err := s.stackList(r)
	if err != nil {
		resp.AppError = err.Error()
	}
	resp.Docker = st.Docker
	if st.Pools != nil {
		resp.Pools = st.Pools
	}
	resp.Roots = []ops.StackRoot{}
	for _, rt := range st.Roots {
		if rt.Custom {
			resp.Roots = append(resp.Roots, rt)
		}
	}
	manual := s.manualApps(r, st)
	for _, a := range catalog.Apps {
		ca := catalogApp{App: a, Installed: []installedApp{}}
		for _, x := range st.Stacks {
			if id, ver, ok := catalog.ParseMark(x.Catalog); ok && id == a.ID {
				ca.Installed = append(ca.Installed, installedApp{Stack: x.Name, Version: ver, Pool: x.Pool, Root: x.Root, Dir: x.Dir, Running: x.Running, Total: x.Total})
			}
		}
		ca.Installed = append(ca.Installed, manual[a.ID]...)
		resp.Apps = append(resp.Apps, ca)
	}
	writeJSON(w, http.StatusOK, resp)
}

// imageTags: repo → "repo:tag" pertama untuk image yang ada di host.
func (s *Server) imageTags(r *http.Request) map[string]string {
	out := map[string]string{}
	if s.conf().Demo {
		out["restic/restic"] = "restic/restic:0.18.1"
		return out
	}
	if s.conf().UseDocker == "off" {
		return out
	}
	imgs, err := collector.DockerImages(r.Context(), s.conf().DockerSocket, nil)
	if err != nil {
		return out
	}
	for _, im := range imgs {
		for _, t := range im.Tags {
			if repo, tag := catalog.SplitImage(t); tag != "" && out[repo] == "" {
				out[repo] = repo + ":" + tag
			}
		}
	}
	return out
}

// manualApps: app katalog yang jalan dari proyek compose (atau container)
// yang BUKAN buatan katalog — dikenali dari image milik app itu sendiri.
// Versi = tag image-nya.
func (s *Server) manualApps(r *http.Request, st ops.StackListResult) map[string][]installedApp {
	var cs []collector.Container
	if s.conf().Demo {
		cs = []collector.Container{
			{Name: "immich_server", Image: "ghcr.io/immich-app/immich-server:v2.7.5", State: "running", Project: "immich"},
			{Name: "immich_postgres", Image: "ghcr.io/immich-app/postgres:18", State: "running", Project: "immich"},
		}
	} else {
		cs = s.collect(r).Containers
	}
	fromCatalog := map[string]bool{}
	for _, x := range st.Stacks {
		if x.Catalog != "" {
			fromCatalog[x.Name] = true
		}
	}
	type key struct{ app, proj string }
	found := map[key]*installedApp{}
	var order []key
	out := map[string][]installedApp{}
	// Jumlah container per proyek (semua, bukan hanya yang image-nya cocok).
	run, tot := map[string]int{}, map[string]int{}
	for _, c := range cs {
		if c.Project != "" {
			tot[c.Project]++
			if c.State == "running" {
				run[c.Project]++
			}
		}
	}
	for _, c := range cs {
		if c.Project != "" && fromCatalog[c.Project] {
			continue
		}
		repo, tag := catalog.SplitImage(c.Image)
		for _, a := range catalog.Apps {
			if !contains(a.Images, repo) {
				continue
			}
			k := key{a.ID, c.Project}
			if k.proj == "" {
				k.proj = c.Name
			}
			if found[k] == nil {
				ia := &installedApp{Stack: k.proj, Version: tag, Manual: true, Running: run[c.Project], Total: tot[c.Project]}
				if c.Project == "" {
					ia.Total = 1
					if c.State == "running" {
						ia.Running = 1
					}
				}
				found[k] = ia
				order = append(order, k)
			}
		}
	}
	for _, k := range order {
		out[k.app] = append(out[k.app], *found[k])
	}
	return out
}

// handleCatalogLogo: logo app dari binary. SVG dikunci CSP-nya sendiri
// (tanpa skrip, tanpa muatan luar) walau dibuka langsung, bukan lewat <img>.
func (s *Server) handleCatalogLogo(w http.ResponseWriter, r *http.Request) {
	a, ok := catalog.FindApp(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	b, typ, ok := catalog.LogoOf(a.ID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Logo ikut binary: URL-nya membawa ?v=<versi>, jadi boleh lama di cache.
	w.Header().Set("Cache-Control", "private, max-age=604800")
	_, _ = w.Write(b)
}

// stackList: daftar stack dari helper (atau demo).
func (s *Server) stackList(r *http.Request) (ops.StackListResult, error) {
	if s.conf().Demo {
		return demoStackList(), nil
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
		// Where: "" (/srv/stacks), pool (<pool>/stacks), atau akar pilihan
		// (tank/prod). Pool: nama lama untuk hal yang sama.
		Where string         `json:"where"`
		Pool  string         `json:"pool"`
		Ports map[string]int `json:"ports"`
		// Host: location.hostname peramban — untuk app yang perlu tahu
		// alamatnya (domain tepercaya Nextcloud, Homepage, Mealie).
		Host string `json:"host"`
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
	if b.Where == "" {
		b.Where = b.Pool
	}
	if err := validWhere(b.Where); err != nil {
		return "", err
	}
	// Port: yang bisa diubah dari formulir (Env), sisanya tetap dari templat.
	type want struct {
		port  int
		proto string
		label string
	}
	var ports []want
	seen := map[int]string{}
	for _, p := range a.Ports {
		v := p.Port
		if p.Env != "" {
			if x, ok := b.Ports[p.Env]; ok {
				v = x
			}
			if v < 1024 || v > 65535 {
				return "", bad("port %s harus 1024–65535", p.Label.ID)
			}
		}
		if other, dup := seen[v]; dup {
			return "", bad("port %d dipakai dua kali (%s dan %s)", v, other, p.Label.ID)
		}
		seen[v] = p.Label.ID
		ports = append(ports, want{v, p.Proto, p.Label.ID})
	}
	for k := range b.Ports {
		ok := false
		for _, p := range a.Ports {
			ok = ok || p.Env == k
		}
		if !ok {
			return "", bad("port %q tidak dikenal untuk %s", k, a.Name)
		}
	}
	if a.NeedsHost && !catalog.ValidHost(b.Host) {
		return "", bad("alamat host tidak sah: %q", b.Host)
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
	// DB terpisah: akar pilihan yang punya <akar>/db → database app di
	// <akar>/db/<nama>, path absolutnya ditulis ke .env (DB_DIR). Helper
	// membuat dataset itu dan memastikan mountpoint-nya sama.
	dbDir := ""
	switch {
	case strings.Contains(b.Where, "/"):
		found := false
		for _, rt := range st.Roots {
			if rt.Custom && rt.Dataset == b.Where {
				found = true
				if sub := ops.StackDBSub(a.Subs); rt.DBDir != "" && sub != "" {
					dbDir = filepath.Join(rt.DBDir, b.Name)
				}
				if rt.DBDir != "" && b.Name == "db" {
					return "", bad("nama db dipakai untuk dataset database di %s", rt.Dataset)
				}
			}
		}
		if !found {
			return "", bad("%s bukan akar stack — daftarkan dulu di Stack → Akar stack", b.Where)
		}
	case b.Where != "" && !contains(st.Pools, b.Where):
		return "", bad("pool %s tidak tersedia untuk stack", b.Where)
	}
	if !s.conf().Demo {
		tcp, udp := listening()
		for _, p := range ports {
			if (strings.Contains(p.proto, "tcp") && tcp[p.port]) || (strings.Contains(p.proto, "udp") && udp[p.port]) {
				hint := ""
				if p.port == 53 {
					hint = " (biasanya systemd-resolved, dnsmasq, atau pemblokir DNS lain)"
				}
				return "", bad("port %d (%s) sudah dipakai di host ini%s", p.port, p.label, hint)
			}
		}
	}
	compose, err := a.Compose()
	if err != nil {
		return "", err
	}
	env, err := a.Env(catalog.EnvInput{Ports: b.Ports, Host: b.Host, TZ: catalog.HostTZ(), DBDir: dbDir})
	if err != nil {
		return "", err
	}
	if s.conf().Demo {
		return demoOut("app.install", a.ID+" → "+b.Name), nil
	}
	out, err := s.helper(r, ops.Request{Action: ops.StackSave, Target: b.Name, Name: b.Where, Compose: compose, Env: env, Subs: a.Subs, Actor: actor})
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

// listening: port TCP yang LISTEN dan port UDP yang terikat di host
// (IPv4 + IPv6), dari /proc/net — issboard berbagi namespace jaringan
// dengan host, jadi port yang diterbitkan Docker (docker-proxy) ikut
// terlihat. Berkas yang tak terbaca dilewati: pemeriksaan ini penyaring,
// docker sendiri tetap menolak port yang bentrok.
func listening() (tcp, udp map[int]bool) {
	tcp, udp = map[int]bool{}, map[int]bool{}
	for _, x := range []struct {
		f     string
		state string
		m     map[int]bool
	}{{"/proc/net/tcp", "0A", tcp}, {"/proc/net/tcp6", "0A", tcp}, {"/proc/net/udp", "07", udp}, {"/proc/net/udp6", "07", udp}} {
		fh, err := os.Open(x.f)
		if err != nil {
			continue
		}
		parseListen(bufio.NewScanner(fh), x.state, x.m)
		fh.Close()
	}
	return tcp, udp
}

// parseListen: baris "sl local_address rem_address st ..." — st 0A = LISTEN
// (tcp), 07 = terikat tanpa koneksi (udp).
func parseListen(sc *bufio.Scanner, state string, used map[int]bool) {
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 4 || f[3] != state {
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
