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
	// RepoInfo: repo vendor tempat paketnya (nama, alamat, sidik jari kunci)
	// untuk ditampilkan sebelum ditambahkan.
	RepoInfo *ops.VendorRepo `json:"repo_info,omitempty"`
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
	// Manual: dipasang di luar katalog (dikenali dari image container).
	// Managed: proyeknya stack yang dikelola issboard — syarat untuk
	// "Perbarui versi" (ganti versi image saja, compose-nya tetap).
	Manual  bool `json:"manual,omitempty"`
	Managed bool `json:"managed,omitempty"`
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
		ct := catalogTool{Tool: t, Installed: v.Installed, Candidate: v.Candidate, Docker: imgs[t.Image]}
		if t.Repo != "" {
			ct.RepoInfo = ops.VendorRepoByID(t.Repo)
		}
		resp.Tools = append(resp.Tools, ct)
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
			{Name: "immich_machine_learning", Image: "ghcr.io/immich-app/immich-machine-learning:v2.7.5", State: "running", Project: "immich"},
			{Name: "immich_postgres", Image: "ghcr.io/immich-app/postgres:18", State: "running", Project: "immich"},
		}
	} else {
		cs = s.collect(r).Containers
	}
	fromCatalog, managed := map[string]bool{}, map[string]bool{}
	for _, x := range st.Stacks {
		managed[x.Name] = true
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
				ia := &installedApp{Stack: k.proj, Version: tag, Manual: true, Managed: c.Project != "" && managed[c.Project], Running: run[c.Project], Total: tot[c.Project]}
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
		// Inputs: isian app (token tunnel dsb.) — langsung ke .env lewat
		// helper; tidak dicatat dan tidak dikembalikan.
		Inputs map[string]string `json:"inputs"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	a, ok := catalog.FindApp(b.App)
	if !ok {
		return "", bad("app tidak dikenal: %q", b.App)
	}
	for k := range b.Inputs {
		known := false
		for _, x := range a.Inputs {
			known = known || x.Env == k
		}
		if !known {
			return "", bad("isian %q tidak dikenal untuk %s", k, a.Name)
		}
	}
	for _, x := range a.Inputs {
		if err := x.Check(b.Inputs[x.Env]); err != nil {
			return "", bad("%v", err)
		}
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
		// Container yang berhenti tidak LISTEN, tapi memesan port-nya: stack
		// itu akan gagal menyala lagi kalau port-nya diambil app baru.
		if sp, err := collector.StoppedPorts(r.Context(), s.conf().DockerSocket); err == nil {
			for _, p := range ports {
				for _, x := range sp {
					if x.Port == p.port && strings.Contains(p.proto, x.Proto) {
						who := x.Container
						if x.Project != "" {
							who = "stack " + x.Project
						}
						return "", bad("port %d (%s) dipesan %s yang sedang mati — pilih port lain", p.port, p.label, who)
					}
				}
			}
		}
		// Stack yang di-down tidak punya container lagi: port-nya hanya
		// tertulis di berkas compose-nya.
		if out, err := s.helper(r, ops.Request{Action: ops.StackPorts}); err == nil {
			var sp []ops.StackPort
			if json.Unmarshal([]byte(out), &sp) == nil {
				for _, p := range ports {
					for _, x := range sp {
						if x.Port == p.port && strings.Contains(p.proto, x.Proto) {
							return "", bad("port %d (%s) dipesan stack %s yang sedang di-down — pilih port lain", p.port, p.label, x.Stack)
						}
					}
				}
			}
		}
	}
	compose, err := a.Compose()
	if err != nil {
		return "", err
	}
	env, err := a.Env(catalog.EnvInput{Ports: b.Ports, Host: b.Host, TZ: catalog.HostTZ(), DBDir: dbDir, Values: b.Inputs})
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
	// Image pendamping (Postgres, Redis, …) tetap yang sekarang: templat baru
	// bisa memakai Postgres mayor lain (Immich PG14 → PG18), dan data lama
	// tidak terbaca oleh versi mayor berbeda.
	if out, err := s.helper(r, ops.Request{Action: ops.StackGet, Target: b.Name}); err == nil {
		var g struct {
			Compose string `json:"compose"`
		}
		if json.Unmarshal([]byte(out), &g) == nil && g.Compose != "" {
			compose = KeepCompanions(compose, g.Compose, a.Own)
		}
	} else {
		return out, err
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

// KeepCompanions: di compose baru, image pendamping (bukan milik app) yang
// repo-nya ada di compose lama dengan versi lain dikembalikan ke versi lama.
func KeepCompanions(next, cur string, own map[string]string) string {
	old := map[string]string{}
	for _, l := range ops.ParseImageLines(cur, nil) {
		if _, mine := own[l.Repo]; !mine {
			old[l.Repo] = l.Image
		}
	}
	edits := map[int]string{}
	for _, l := range ops.ParseImageLines(next, nil) {
		if _, mine := own[l.Repo]; mine {
			continue
		}
		if img, ok := old[l.Repo]; ok && img != l.Image {
			edits[l.Line] = img
		}
	}
	return ops.ApplyLines(next, edits)
}

// ---------- perbarui app yang dipasang manual ----------

type checkResult struct {
	Block bool         `json:"block,omitempty"`
	Msg   catalog.Text `json:"msg"`
}

type companion struct {
	Image   string `json:"image"`
	Catalog string `json:"catalog,omitempty"` // tag di templat katalog, bila beda
}

type manualPlan struct {
	App    string        `json:"app"`
	Plan   ops.ImagePlan `json:"plan"`
	Major  bool          `json:"major"` // melewati versi mayor
	Checks []checkResult `json:"checks"`
	// Passed: jumlah pemeriksaan yang berlaku dan lolos.
	Passed     int         `json:"passed"`
	Blocked    string      `json:"blocked,omitempty"`
	Companions []companion `json:"companions"`
	Upgrade    string      `json:"upgrade,omitempty"`
	Release    string      `json:"release"`
}

// manualPlanFor: rencana dari helper + pemeriksaan katalog untuk lompatan ini.
func (s *Server) manualPlanFor(r *http.Request, stack, appID string) (manualPlan, error) {
	a, ok := catalog.FindApp(appID)
	if !ok {
		return manualPlan{}, bad("app tidak dikenal: %q", appID)
	}
	if err := ops.ValidStackName(stack); err != nil {
		return manualPlan{}, bad("%v", err)
	}
	props := map[string]string{}
	for repo, tag := range a.Own {
		props["img:"+repo] = tag
	}
	var keys []string
	for _, c := range a.Checks {
		if c.Env != "" {
			keys = append(keys, c.Env)
		}
	}
	props["keys"] = strings.Join(keys, ",")
	var p ops.ImagePlan
	if s.conf().Demo {
		var err error
		p, err = ops.PlanImages("services:\n  immich-server:\n    image: ghcr.io/immich-app/immich-server:${IMMICH_VERSION}\n  immich-machine-learning:\n    image: ghcr.io/immich-app/immich-machine-learning:${IMMICH_VERSION}\n  redis:\n    image: valkey/valkey:9.1.0\n  database:\n    image: ghcr.io/immich-app/postgres:18-vectorchord0.5.3\n",
			map[string]string{"IMMICH_VERSION": "v2.7.5"}, a.Own)
		if err != nil {
			return manualPlan{}, bad("%v", err)
		}
		p.Stack, p.Dir, p.File = stack, "/kolam/self/"+stack, "compose.yml"
		p.Env = map[string]string{"IMMICH_VERSION": "v2.7.5", "DB_VECTOR_EXTENSION": "vectorchord"}
		p.EnvKeys = []string{"DB_PASSWORD", "DB_VECTOR_EXTENSION", "IMMICH_VERSION", "UPLOAD_LOCATION"}
		p.Snapshots = []string{"kolam/self/" + stack}
		p.Skipped = []ops.SkippedDS{{Dataset: "kolam/self/db", Why: "akar stack — berisi app lain", Paths: []string{"/kolam/self/db/" + stack}}}
	} else {
		out, err := s.helper(r, ops.Request{Action: ops.StackImagePlan, Target: stack, Props: props})
		if err != nil {
			return manualPlan{}, err
		}
		if err := json.Unmarshal([]byte(out), &p); err != nil {
			return manualPlan{}, fmt.Errorf("rencana tidak terbaca")
		}
	}
	mp := manualPlan{App: a.ID, Plan: p, Checks: []checkResult{}, Companions: []companion{}, Upgrade: a.Upgrade, Release: a.Release}
	to := catalog.MajorOf(p.To)
	for _, f := range p.From {
		fm := catalog.MajorOf(f)
		if fm >= 0 && to > fm {
			mp.Major = true
			if a.MajorStep && to-fm > 1 {
				mp.Blocked = fmt.Sprintf("%s hanya bisa naik satu versi mayor sekali jalan: %s → %d dulu, baru %s.", a.Name, f, fm+1, p.To)
			}
		}
		if fm >= 0 && to >= 0 && to < fm {
			mp.Blocked = fmt.Sprintf("versi katalog %s lebih lama dari yang terpasang (%s) — turun versi tidak didukung.", p.To, f)
		}
	}
	// Tag mengambang (lts, latest): versi yang jalan tidak terbaca dari
	// compose, jadi turun versi tidak bisa dicegah otomatis.
	for _, f := range p.From {
		if catalog.MajorOf(f) < 0 {
			mp.Checks = append(mp.Checks, checkResult{Msg: catalog.Text{
				ID: fmt.Sprintf("Tag %q mengambang — versi yang sedang jalan tidak terbaca dari compose. Pastikan %s tidak lebih lama (lihat versinya di antarmuka app); sesudah ini tag-nya dipin.", f, p.To),
				EN: fmt.Sprintf("Tag %q floats — the running version cannot be read from the compose file. Make sure %s is not older (check the version in the app's interface); afterwards the tag is pinned.", f, p.To)}})
		}
	}
	for _, c := range a.Checks {
		applies := false
		for _, f := range p.From {
			if fm := catalog.MajorOf(f); fm >= 0 && fm < c.Major && to >= c.Major {
				applies = true
			}
		}
		if !applies {
			continue
		}
		hit := c.Env == "" && c.ImageHas == "" // langkah manual: selalu tampil
		if c.Env != "" && contains(p.EnvKeys, c.Env) && (c.Value == "" || p.Env[c.Env] == c.Value) {
			hit = true
		}
		if c.ImageHas != "" {
			for _, l := range p.Lines {
				hit = hit || strings.Contains(l.Image, c.ImageHas)
			}
		}
		if !hit {
			mp.Passed++
			continue
		}
		mp.Checks = append(mp.Checks, checkResult{Block: c.Block, Msg: c.Msg})
		if c.Block && mp.Blocked == "" {
			mp.Blocked = c.Msg.ID
		}
	}
	// Pendamping: dibandingkan dengan templat katalog, tidak pernah diubah.
	tmpl := map[string]string{}
	if c, err := a.Compose(); err == nil {
		for _, l := range ops.ParseImageLines(c, nil) {
			tmpl[l.Repo] = l.Cur
		}
	}
	for _, l := range p.Lines {
		if l.Own {
			continue
		}
		cp := companion{Image: l.Image}
		if t, ok := tmpl[l.Repo]; ok && t != l.Cur {
			cp.Catalog = t
		}
		mp.Companions = append(mp.Companions, cp)
	}
	return mp, nil
}

func (s *Server) handleManualPlan(w http.ResponseWriter, r *http.Request) {
	mp, err := s.manualPlanFor(r, r.URL.Query().Get("stack"), r.URL.Query().Get("app"))
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, mp)
}

// actManualUpdate: {"stack","app","major_ok"} — ganti versi image app saja.
func (s *Server) actManualUpdate(r *http.Request, actor string) (string, error) {
	var b struct {
		Stack   string `json:"stack"`
		App     string `json:"app"`
		MajorOK bool   `json:"major_ok"`
		// UnsnapOK: lanjut walau ada folder stack yang tidak ikut snapshot.
		UnsnapOK bool `json:"unsnap_ok"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	mp, err := s.manualPlanFor(r, b.Stack, b.App)
	if err != nil {
		return "", err
	}
	switch {
	case mp.Blocked != "":
		return "", bad("%s", mp.Blocked)
	case !mp.Plan.Changed:
		return "", bad("%s sudah %s", b.Stack, mp.Plan.To)
	case mp.Major && !b.MajorOK:
		return "", bad("lompat versi mayor: centang dulu bahwa catatan rilis sudah dibaca")
	case len(mp.Plan.Skipped) > 0 && !b.UnsnapOK:
		return "", bad("ada data stack yang tidak ikut snapshot (%s) — jadikan dataset sendiri dulu, atau centang lanjut tanpa snapshot itu", mp.Plan.Skipped[0].Dataset)
	}
	if s.conf().Demo {
		return demoOut("app.manual-update", b.Stack+" "+strings.Join(mp.Plan.From, ",")+" → "+mp.Plan.To), nil
	}
	a, _ := catalog.FindApp(b.App)
	props := map[string]string{}
	for repo, tag := range a.Own {
		props["img:"+repo] = tag
	}
	return s.helper(r, ops.Request{Action: ops.StackImageUpdate, Target: b.Stack, Props: props, Actor: actor})
}

// actManualRollback: {"stack"} — putar balik pembaruan terakhir.
func (s *Server) actManualRollback(r *http.Request, actor string) (string, error) {
	var b struct {
		Stack string `json:"stack"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if err := ops.ValidStackName(b.Stack); err != nil {
		return "", bad("%v", err)
	}
	if s.conf().Demo {
		return demoOut("app.manual-rollback", b.Stack), nil
	}
	return s.helper(r, ops.Request{Action: ops.StackImageRollback, Target: b.Stack, Actor: actor})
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
