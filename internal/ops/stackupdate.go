package ops

// Perbarui app yang dipasang di luar katalog (fase 12, 13 Desember 2026).
//
// Compose milik operator TIDAK ditimpa templat: yang diubah hanya versi image
// milik app itu sendiri — di tempat versinya memang ditulis (tag di compose,
// atau variabel di .env seperti IMMICH_VERSION). Image pendamping (Postgres,
// Redis, …) tidak pernah disentuh. Sebelum container dinyalakan dengan versi
// baru: image ditarik dulu (gagal = tidak ada yang berubah), stack dihentikan,
// dataset yang dipakai stack di-snapshot (konsisten, karena container mati),
// dan berkas lama disalin. Catatan pembaruan disimpan supaya "Kembalikan" bisa
// memutar balik dataset dan berkasnya.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	StackImagePlan     = "stack.imageplan"
	StackImageUpdate   = "stack.imageupdate"
	StackImageRollback = "stack.imagerollback"
)

// StackUpdateDir: rencana dan catatan pembaruan per stack (ditulis helper).
var StackUpdateDir = "/etc/issboard/stack-updates"

var (
	imageLineRe = regexp.MustCompile(`^(\s*-?\s*image:\s*)(["']?)([^\s"'#]+)(["']?)(\s*(#.*)?)$`)
	tagVarRe    = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)(?::?-([^}]*))?\}$`)
	imgRepoRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,199}$`)
	imgTagRe    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	envKeyRe    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	// Nama variabel yang nilainya tidak pernah dikirim ke halaman.
	secretKeyRe = regexp.MustCompile(`(?i)pass|secret|key|token|salt|cred|auth`)
)

// NormRepo: "docker.io/library/nextcloud" dan "nextcloud" sama.
func NormRepo(r string) string {
	r = strings.TrimPrefix(r, "docker.io/")
	r = strings.TrimPrefix(r, "index.docker.io/")
	return strings.TrimPrefix(r, "library/")
}

// SplitImage: "ghcr.io/x/y:v1@sha256:…" → repo ternormalisasi, tag.
func SplitImage(img string) (repo, tag string) {
	img, _, _ = strings.Cut(img, "@")
	if i := strings.LastIndex(img, ":"); i > strings.LastIndex(img, "/") {
		img, tag = img[:i], img[i+1:]
	}
	return NormRepo(img), tag
}

// splitRaw: "repo:tag" (tanpa @digest) → repo apa adanya, tag. Tag dari
// variabel (${VAR:-x}) boleh memuat titik dua di dalam kurung.
func splitRaw(raw string) (repo, tag string, ok bool) {
	if k := strings.Index(raw, ":${"); k >= 0 {
		return raw[:k], raw[k+1:], true
	}
	if j := strings.LastIndex(raw, ":"); j > strings.LastIndex(raw, "/") && j >= 0 {
		return raw[:j], raw[j+1:], true
	}
	return raw, "", false
}

// ImageLine: satu baris `image:` di compose.
type ImageLine struct {
	Line  int    `json:"line"` // nomor baris, mulai 1
	Image string `json:"image"`
	Repo  string `json:"repo"`
	// Var: tag diambil dari variabel (${IMMICH_VERSION}); Cur: nilainya.
	Var string `json:"var,omitempty"`
	Cur string `json:"cur"`
	// Own: image milik app (diganti); New: tag baru. Selain itu pendamping.
	Own bool   `json:"own,omitempty"`
	New string `json:"new,omitempty"`
}

// ImagePlan: apa yang akan diubah, dan di mana.
type ImagePlan struct {
	Stack string      `json:"stack"`
	Dir   string      `json:"dir"`
	File  string      `json:"file"`
	Lines []ImageLine `json:"lines"`
	// EnvEdits: variabel .env → nilai baru. LineEdits: nomor baris → image baru.
	EnvEdits  map[string]string `json:"env_edits,omitempty"`
	LineEdits map[int]string    `json:"line_edits,omitempty"`
	From      []string          `json:"from"`
	To        string            `json:"to"`
	Changed   bool              `json:"changed"`
	// Env: nilai variabel yang diminta dan tidak rahasia; EnvKeys: semua nama
	// variabel di .env (nama saja) — untuk pemeriksaan sebelum lompat versi.
	Env     map[string]string `json:"env,omitempty"`
	EnvKeys []string          `json:"env_keys"`
	// Snapshots: dataset yang di-snapshot; Skipped: yang tidak, dan kenapa.
	Snapshots []string    `json:"snapshots"`
	Skipped   []SkippedDS `json:"skipped,omitempty"`
	Last      *UpdateRec  `json:"last,omitempty"`
}

type SkippedDS struct {
	Dataset string `json:"dataset"`
	Why     string `json:"why"`
	// Paths: folder milik stack ini di dalam dataset itu — data yang TIDAK
	// ikut snapshot. Jadikan dataset sendiri supaya ikut.
	Paths []string `json:"paths,omitempty"`
}

// UpdateRec: catatan satu pembaruan — bahan untuk Kembalikan.
type UpdateRec struct {
	Stack     string            `json:"stack"`
	At        string            `json:"at"`
	From      []string          `json:"from"`
	To        string            `json:"to"`
	Snapshots []string          `json:"snapshots"` // dataset@snap
	Files     map[string]string `json:"files"`     // berkas → salinan lama
	Done      bool              `json:"done,omitempty"`
	// Gone: snapshot di Snapshots yang sudah tidak ada (mis. dihapus aturan
	// umur snapshot issboard). Dihitung saat dibaca, tidak disimpan.
	Gone []string `json:"gone,omitempty"`
}

// goneSnaps: snapshot yang sudah tidak ada. snapExists dipisah supaya bisa
// dipakai helper (e.Run) maupun job (exec langsung).
func goneSnaps(snaps []string, snapExists func(string) bool) []string {
	var out []string
	for _, sn := range snaps {
		if !snapExists(sn) {
			out = append(out, sn)
		}
	}
	return out
}

func goneErr(gone []string) error {
	return fmt.Errorf("snapshot sebelum pembaruan sudah dihapus (%s) — biasanya oleh aturan umur snapshot di Pengaturan. Data tidak bisa diputar balik, jadi Kembalikan dibatalkan dan stack tidak disentuh", strings.Join(gone, ", "))
}

// ParseImageLines: semua baris image di compose, dengan tag dari variabel
// diselesaikan memakai env (atau nilai bawaan ${VAR:-x}).
func ParseImageLines(compose string, env map[string]string) []ImageLine {
	var out []ImageLine
	for i, l := range strings.Split(compose, "\n") {
		m := imageLineRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		img := m[3]
		raw, _, _ := strings.Cut(img, "@")
		il := ImageLine{Line: i + 1, Image: img}
		if repo, tag, ok := splitRaw(raw); ok {
			il.Repo = NormRepo(repo)
			if v := tagVarRe.FindStringSubmatch(tag); v != nil {
				il.Var = v[1]
				il.Cur = v[2]
				if x, ok := env[v[1]]; ok {
					il.Cur = x
				}
			} else {
				il.Cur = tag
			}
		} else {
			il.Repo = NormRepo(raw)
			il.Cur = "latest"
		}
		out = append(out, il)
	}
	return out
}

// ParseEnvFile: KEY=nilai (tanda kutip dibuang, `export` boleh).
func ParseEnvFile(s string) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		l = strings.TrimPrefix(l, "export ")
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		} else if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		m[k] = v
	}
	return m
}

// PlanImages: rencana perubahan untuk want (repo → tag baru). Pure — dipakai
// saat merencanakan dan diulang di job tepat sebelum menulis.
func PlanImages(compose string, env map[string]string, want map[string]string) (ImagePlan, error) {
	p := ImagePlan{Lines: ParseImageLines(compose, env), EnvEdits: map[string]string{}, LineEdits: map[int]string{}}
	from := map[string]bool{}
	for i := range p.Lines {
		l := &p.Lines[i]
		nt, ok := want[l.Repo]
		if !ok {
			continue
		}
		l.Own, l.New = true, nt
		from[l.Cur] = true
		if p.To == "" {
			p.To = nt
		}
		if l.Cur == nt {
			continue
		}
		p.Changed = true
		if l.Var != "" {
			if old, ok := p.EnvEdits[l.Var]; ok && old != nt {
				return p, fmt.Errorf("variabel %s dipakai dua image dengan versi tujuan berbeda (%s, %s)", l.Var, old, nt)
			}
			p.EnvEdits[l.Var] = nt
			continue
		}
		raw, _, _ := strings.Cut(l.Image, "@")
		repo, _, _ := splitRaw(raw)
		p.LineEdits[l.Line] = repo + ":" + nt
	}
	if len(from) == 0 {
		return p, fmt.Errorf("image app tidak ditemukan di compose — stack ini bukan app itu, atau image-nya dari repo lain")
	}
	for v := range from {
		p.From = append(p.From, v)
	}
	sort.Strings(p.From)
	return p, nil
}

// ApplyEnv: ganti (atau tambahkan) KEY=nilai, sisa berkas apa adanya.
func ApplyEnv(s string, edits map[string]string) string {
	lines := strings.Split(s, "\n")
	done := map[string]bool{}
	for i, l := range lines {
		t := strings.TrimSpace(l)
		exp := strings.HasPrefix(t, "export ")
		k, _, ok := strings.Cut(strings.TrimPrefix(t, "export "), "=")
		k = strings.TrimSpace(k)
		if nv, want := edits[k]; ok && want && !strings.HasPrefix(t, "#") {
			pre := ""
			if exp {
				pre = "export "
			}
			lines[i] = pre + k + "=" + nv
			done[k] = true
		}
	}
	out := strings.Join(lines, "\n")
	var keys []string
	for k := range edits {
		if !done[k] {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		if out != "" && !strings.HasSuffix(out, "\n") {
			out += "\n"
		}
		out += k + "=" + edits[k] + "\n"
	}
	return out
}

// ApplyLines: ganti image di baris tertentu, sisa baris (indentasi, kutip,
// komentar) apa adanya.
func ApplyLines(s string, edits map[int]string) string {
	lines := strings.Split(s, "\n")
	for n, img := range edits {
		if n < 1 || n > len(lines) {
			continue
		}
		if m := imageLineRe.FindStringSubmatch(lines[n-1]); m != nil {
			lines[n-1] = m[1] + m[2] + img + m[4] + m[5]
		}
	}
	return strings.Join(lines, "\n")
}

// parseWant: Props "img:<repo>" = tag baru, divalidasi.
func parseWant(props map[string]string) (map[string]string, error) {
	want := map[string]string{}
	for k, v := range props {
		r, ok := strings.CutPrefix(k, "img:")
		if !ok {
			continue
		}
		if !imgRepoRe.MatchString(r) || strings.Contains(r, "..") || !imgTagRe.MatchString(v) {
			return nil, fmt.Errorf("image tujuan tidak sah: %s:%s", r, v)
		}
		want[NormRepo(r)] = v
	}
	if len(want) == 0 || len(want) > 8 {
		return nil, fmt.Errorf("image tujuan kosong atau terlalu banyak")
	}
	return want, nil
}

func readStackFiles(s Stack) (compose, env string, err error) {
	b, err := os.ReadFile(filepath.Join(s.Dir, s.File))
	if err != nil {
		return "", "", err
	}
	e, err := os.ReadFile(filepath.Join(s.Dir, ".env"))
	if err != nil && !os.IsNotExist(err) {
		return "", "", err
	}
	return string(b), string(e), nil
}

// stackImagePlan: rencana lengkap — perubahan, dataset yang di-snapshot,
// variabel untuk pemeriksaan, dan pembaruan terakhir.
func (e *Executor) stackImagePlan(ctx context.Context, name string, props map[string]string) (ImagePlan, Stack, error) {
	s, err := e.stack(ctx, name)
	if err != nil {
		return ImagePlan{}, s, err
	}
	want, err := parseWant(props)
	if err != nil {
		return ImagePlan{}, s, err
	}
	compose, envText, err := readStackFiles(s)
	if err != nil {
		return ImagePlan{}, s, err
	}
	env := ParseEnvFile(envText)
	p, err := PlanImages(compose, env, want)
	if err != nil {
		return p, s, err
	}
	p.Stack, p.Dir, p.File = s.Name, s.Dir, s.File
	p.EnvKeys = []string{}
	for k := range env {
		p.EnvKeys = append(p.EnvKeys, k)
	}
	sort.Strings(p.EnvKeys)
	p.Env = map[string]string{}
	for _, k := range strings.Split(props["keys"], ",") {
		if k = strings.TrimSpace(k); envKeyRe.MatchString(k) && !secretKeyRe.MatchString(k) {
			if v, ok := env[k]; ok {
				p.Env[k] = v
			}
		}
	}
	for _, l := range p.Lines {
		if l.Var != "" && !secretKeyRe.MatchString(l.Var) {
			p.Env[l.Var] = env[l.Var]
		}
	}
	p.Snapshots, p.Skipped = e.stackSnapDatasets(ctx, s)
	if r, err := readUpdateRec(s.Name); err == nil && !r.Done {
		r.Gone = goneSnaps(r.Snapshots, func(sn string) bool {
			_, err := e.Run(ctx, "zfs", "list", "-H", "-o", "name", "-t", "snapshot", sn)
			return err == nil
		})
		p.Last = &r
	}
	return p, s, nil
}

// systemDirs: bind mount dari sini bukan data app.
var systemDirs = []string{"/etc", "/usr", "/var/lib/docker", "/run", "/dev", "/proc", "/sys", "/tmp", "/var/run", "/lib", "/bin", "/sbin", "/boot"}

// stackSnapDatasets: dataset ZFS tempat folder stack dan bind mount
// container-nya. Hanya yang aman diputar balik sendiri: bukan pool, bukan
// akar stack, tidak dipakai container proyek lain, bukan sistem.
func (e *Executor) stackSnapDatasets(ctx context.Context, s Stack) ([]string, []SkippedDS) {
	order, mp := e.mounts(ctx)
	if len(order) == 0 {
		return []string{}, nil
	}
	dsOf := func(path string) string {
		best := ""
		for _, ds := range order {
			m := mp[ds]
			if (path == m || strings.HasPrefix(path, strings.TrimSuffix(m, "/")+"/")) && len(m) > len(mp[best]) {
				best = ds
			}
		}
		return best
	}
	// project → bind sources, dari semua container.
	users := map[string]map[string]bool{} // dataset → proyek pemakai
	mine := map[string]bool{}
	paths := map[string][]string{} // dataset → folder milik stack ini
	add := func(proj, src string) {
		for _, sd := range systemDirs {
			if src == sd || strings.HasPrefix(src, sd+"/") {
				return
			}
		}
		ds := dsOf(src)
		if ds == "" {
			return
		}
		if users[ds] == nil {
			users[ds] = map[string]bool{}
		}
		users[ds][proj] = true
		if proj == s.Name {
			mine[ds] = true
			if src != mp[ds] && !contains(paths[ds], src) {
				paths[ds] = append(paths[ds], src)
			}
		}
	}
	if ds := dsOf(s.Dir); ds != "" {
		add(s.Name, s.Dir)
	}
	if out, err := e.Run(ctx, "docker", "ps", "-aq"); err == nil && strings.TrimSpace(out) != "" {
		args := append([]string{"inspect", "-f", `{{index .Config.Labels "com.docker.compose.project"}}|{{range .Mounts}}{{if eq .Type "bind"}}{{.Source}}={{.RW}};{{end}}{{end}}`}, strings.Fields(out)...)
		if ins, err := e.Run(ctx, "docker", args...); err == nil {
			for _, l := range strings.Split(ins, "\n") {
				proj, srcs, ok := strings.Cut(strings.TrimSpace(l), "|")
				if !ok {
					continue
				}
				if proj == "" {
					proj = "(tanpa compose)"
				}
				for _, m := range strings.Split(srcs, ";") {
					src, rw, _ := strings.Cut(m, "=")
					if src == "" {
						continue
					}
					// Hanya-baca (mis. koleksi media :ro) bukan data yang diubah
					// app — tidak di-snapshot, apalagi diputar balik. Tetap
					// dihitung sebagai "dipakai" proyek lain.
					if rw == "false" {
						if proj != s.Name {
							add(proj, src)
						}
						continue
					}
					add(proj, src)
				}
			}
		}
	}
	roots := map[string]bool{}
	for _, r := range e.stackRoots(ctx) {
		if r.Dataset != "" {
			roots[r.Dataset] = true
			if r.DBDir != "" {
				roots[r.Dataset+"/db"] = true
			}
		}
	}
	snap := []string{}
	var skip []SkippedDS
	var names []string
	for ds := range mine {
		names = append(names, ds)
	}
	sort.Strings(names)
	for _, ds := range names {
		var others []string
		for p := range users[ds] {
			if p != s.Name {
				others = append(others, p)
			}
		}
		sort.Strings(others)
		switch {
		case !strings.Contains(ds, "/"):
			skip = append(skip, SkippedDS{ds, "pool utuh", paths[ds]})
		case roots[ds]:
			skip = append(skip, SkippedDS{ds, "akar stack — berisi app lain", paths[ds]})
		case mp[ds] == "/":
			skip = append(skip, SkippedDS{ds, "sistem", paths[ds]})
		case len(others) > 0:
			skip = append(skip, SkippedDS{ds, "dipakai juga oleh " + strings.Join(others, ", "), paths[ds]})
		default:
			snap = append(snap, ds)
		}
	}
	return snap, skip
}

func updatePaths(name string) (plan, rec string) {
	return filepath.Join(StackUpdateDir, name+".plan.json"), filepath.Join(StackUpdateDir, name+".json")
}

func readUpdateRec(name string) (UpdateRec, error) {
	var r UpdateRec
	_, p := updatePaths(name)
	b, err := os.ReadFile(p)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(b, &r)
}

// stackImageUpdate: rencana ulang, simpan, lalu job stack image-update.
func (e *Executor) stackImageUpdate(ctx context.Context, name string, props map[string]string) (string, error) {
	p, _, err := e.stackImagePlan(ctx, name, props)
	if err != nil {
		return "", err
	}
	if !p.Changed {
		return "", fmt.Errorf("%s sudah memakai %s", name, p.To)
	}
	if _, err := e.composeCmd(ctx); err != nil {
		return "", err
	}
	want, _ := parseWant(props)
	b, _ := json.Marshal(map[string]any{"want": want})
	if err := os.MkdirAll(StackUpdateDir, 0o700); err != nil {
		return "", err
	}
	pp, _ := updatePaths(name)
	if err := writeAtomic(pp, b, 0o600); err != nil {
		return "", err
	}
	if _, err := e.startJob(ctx, StackJob, "image-update", name); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s: %s → %s berjalan — log tampil di halaman ini", name, strings.Join(p.From, ", "), p.To), nil
}

func (e *Executor) stackImageRollback(ctx context.Context, name string) (string, error) {
	if _, err := e.stack(ctx, name); err != nil {
		return "", err
	}
	r, err := readUpdateRec(name)
	if err != nil || r.Done {
		return "", fmt.Errorf("tidak ada pembaruan %s yang bisa dikembalikan", name)
	}
	if gone := goneSnaps(r.Snapshots, func(sn string) bool {
		_, err := e.Run(ctx, "zfs", "list", "-H", "-o", "name", "-t", "snapshot", sn)
		return err == nil
	}); len(gone) > 0 {
		return "", goneErr(gone)
	}
	if _, err := e.startJob(ctx, StackJob, "image-rollback", name); err != nil {
		return "", err
	}
	return "mengembalikan " + name + " ke " + strings.Join(r.From, ", ") + " — log tampil di halaman ini", nil
}

// writeKeepOwner: tulis atomik dengan mode dan pemilik berkas lama (berkas
// operator tetap milik operator, bukan jadi milik root).
func writeKeepOwner(path string, data []byte) error {
	fi, err := os.Stat(path)
	mode, uid, gid := os.FileMode(0o644), -1, -1
	if err == nil {
		mode = fi.Mode().Perm()
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			uid, gid = int(st.Uid), int(st.Gid)
		}
	} else if filepath.Base(path) == ".env" {
		mode = 0o600
	}
	if err := writeAtomic(path, data, mode); err != nil {
		return err
	}
	if uid >= 0 {
		return os.Chown(path, uid, gid)
	}
	return nil
}

func copyKeepOwner(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	fi, _ := os.Stat(from)
	if err := os.WriteFile(to, b, fi.Mode().Perm()); err != nil {
		return err
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		_ = os.Chown(to, int(st.Uid), int(st.Gid))
	}
	return nil
}

// runImageUpdate: di dalam job (root, namespace host).
func runImageUpdate(e *Executor, s Stack, compose func(...string) error) error {
	pp, rp := updatePaths(s.Name)
	b, err := os.ReadFile(pp)
	if err != nil {
		return fmt.Errorf("rencana pembaruan tidak ada: %w", err)
	}
	defer os.Remove(pp)
	var plan struct {
		Want map[string]string `json:"want"`
	}
	if err := json.Unmarshal(b, &plan); err != nil {
		return err
	}
	props := map[string]string{}
	for r, t := range plan.Want {
		props["img:"+r] = t
	}
	ctx := context.Background()
	p, _, err := e.stackImagePlan(ctx, s.Name, props)
	if err != nil {
		return err
	}
	if !p.Changed {
		return fmt.Errorf("tidak ada yang perlu diubah — %s sudah %s", s.Name, p.To)
	}
	fmt.Printf("versi: %s → %s\n", strings.Join(p.From, ", "), p.To)
	for k, v := range p.EnvEdits {
		fmt.Printf(".env: %s=%s\n", k, v)
	}
	for n, img := range p.LineEdits {
		fmt.Printf("%s baris %d: %s\n", s.File, n, img)
	}

	step("menarik image baru dulu (gagal di sini = tidak ada yang berubah)")
	pulled := map[string]bool{}
	for _, l := range p.Lines {
		if !l.Own || l.Cur == l.New {
			continue
		}
		raw, _, _ := strings.Cut(l.Image, "@")
		repo, _, _ := splitRaw(raw)
		ref := repo + ":" + l.New
		if pulled[ref] {
			continue
		}
		pulled[ref] = true
		if err := sh("docker", "pull", ref); err != nil {
			return fmt.Errorf("image %s gagal ditarik — stack tidak diubah: %w", ref, err)
		}
	}

	step("menghentikan stack supaya snapshot konsisten")
	if err := compose("stop"); err != nil {
		return err
	}
	snapName := "issboard-update-" + time.Now().Format("20060102-150405")
	rec := UpdateRec{Stack: s.Name, At: time.Now().Format(time.RFC3339), From: p.From, To: p.To, Files: map[string]string{}, Snapshots: []string{}}
	if len(p.Snapshots) > 0 {
		step("snapshot dataset")
		var args []string
		for _, ds := range p.Snapshots {
			args = append(args, ds+"@"+snapName)
			rec.Snapshots = append(rec.Snapshots, ds+"@"+snapName)
		}
		if err := sh("zfs", append([]string{"snapshot"}, args...)...); err != nil {
			fmt.Println("snapshot gagal — stack dinyalakan lagi dengan versi lama")
			_ = compose("start")
			return err
		}
	}
	for _, sk := range p.Skipped {
		fmt.Printf("tidak di-snapshot: %s (%s)\n", sk.Dataset, sk.Why)
	}

	step("menyimpan salinan berkas dan menulis versi baru")
	stamp := time.Now().Format("20060102-150405")
	cf := filepath.Join(s.Dir, s.File)
	ef := filepath.Join(s.Dir, ".env")
	if len(p.LineEdits) > 0 {
		bak := cf + ".issboard-pre-update-" + stamp
		if err := copyKeepOwner(cf, bak); err != nil {
			return err
		}
		rec.Files[cf] = bak
	}
	if len(p.EnvEdits) > 0 {
		if _, err := os.Stat(ef); err == nil {
			bak := ef + ".issboard-pre-update-" + stamp
			if err := copyKeepOwner(ef, bak); err != nil {
				return err
			}
			rec.Files[ef] = bak
		} else {
			rec.Files[ef] = "" // belum ada: dikembalikan = dihapus
		}
	}
	rb, _ := json.MarshalIndent(rec, "", "  ")
	if err := os.MkdirAll(StackUpdateDir, 0o700); err != nil {
		return err
	}
	if err := writeAtomic(rp, rb, 0o600); err != nil {
		return err
	}
	compText, envText, err := readStackFiles(s)
	if err != nil {
		return err
	}
	if len(p.LineEdits) > 0 {
		if err := writeKeepOwner(cf, []byte(ApplyLines(compText, p.LineEdits))); err != nil {
			return err
		}
	}
	if len(p.EnvEdits) > 0 {
		if err := writeKeepOwner(ef, []byte(ApplyEnv(envText, p.EnvEdits))); err != nil {
			return err
		}
	}

	step("menyalakan dengan versi " + p.To)
	if err := compose("up", "-d"); err != nil {
		fmt.Println("\nGAGAL menyala. Data dan berkas lama aman di snapshot dan salinan — pakai Kembalikan di Katalog → Terpasang.")
		return err
	}
	fmt.Printf("\nselesai: %s jalan dengan %s. Migrasi database app (bila ada) berjalan sekarang — pantau log stack beberapa menit.\n", s.Name, p.To)
	fmt.Println("Bila ada yang salah: Katalog → Terpasang → Kembalikan (snapshot " + snapName + ").")
	return nil
}

// runImageRollback: hentikan, putar balik dataset, kembalikan berkas, nyalakan.
func runImageRollback(s Stack, compose func(...string) error) error {
	_, rp := updatePaths(s.Name)
	r, err := readUpdateRec(s.Name)
	if err != nil || r.Done {
		return fmt.Errorf("tidak ada pembaruan yang bisa dikembalikan")
	}
	fmt.Printf("kembali ke %s (dari %s, pembaruan %s)\n", strings.Join(r.From, ", "), r.To, r.At)
	// Diperiksa SEBELUM stack dihentikan: rollback yang gagal di tengah jalan
	// meninggalkan stack mati.
	if gone := goneSnaps(r.Snapshots, func(sn string) bool {
		return exec.Command("zfs", "list", "-H", "-o", "name", "-t", "snapshot", sn).Run() == nil
	}); len(gone) > 0 {
		return goneErr(gone)
	}
	step("menghentikan stack")
	if err := compose("stop"); err != nil {
		return err
	}
	for _, sn := range r.Snapshots {
		step("rollback " + sn)
		// -r: snapshot yang dibuat SESUDAH pembaruan (mis. jadwal sanoid) ikut
		// terhapus — isinya memang data versi baru yang sedang dibuang.
		if err := sh("zfs", "rollback", "-r", sn); err != nil {
			return err
		}
	}
	step("mengembalikan berkas")
	for f, bak := range r.Files {
		if bak == "" {
			if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		b, err := os.ReadFile(bak)
		if err != nil {
			return err
		}
		if err := writeKeepOwner(f, b); err != nil {
			return err
		}
		fmt.Printf("%s ← %s\n", f, bak)
	}
	r.Done = true
	rb, _ := json.MarshalIndent(r, "", "  ")
	_ = writeAtomic(rp, rb, 0o600)
	step("menyalakan versi lama")
	return compose("up", "-d")
}
