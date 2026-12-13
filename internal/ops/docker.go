package ops

// Fase 10C — Docker & stack: pasang Docker Engine, lalu stack compose.
//
// Stack = satu proyek compose di satu folder: /srv/stacks/<nama>, atau
// <pool>/stacks/<nama> (dataset sendiri, supaya snapshot per stack langsung
// bisa). Akar stack TIDAK disimpan di config mana pun: helper menemukannya
// sendiri dari sistem (folder /srv/stacks + mountpoint dataset <pool>/stacks),
// jadi jalur dari luar tidak pernah dipercaya.
//
// Helper melihat /srv dan pool hanya-baca (ProtectSystem=strict). Menulis
// berkas stack dilakukan `issboard-helper stack-install` lewat systemd-run di
// namespace host; up/pull/down jalan sebagai job "stack".

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	DockerStatus  = "docker.status"
	DockerInstall = "docker.install"
	StackList     = "stack.list"
	StackGet      = "stack.get"
	StackEnv      = "stack.env"
	StackSave     = "stack.save"
	StackOp       = "stack.op"
	StackLogs     = "stack.logs"
	StackAdopt    = "stack.adopt"
	StackRootSet  = "stack.root"
	// DockerLogs: batasi log container di Docker yang sudah terpasang.
	DockerLogs = "docker.logs"

	// StackJob: nama job (unit issboard-job-stack) untuk up/pull/down/…
	StackJob = "stack"
	// DockerJob: pemasangan Docker Engine.
	DockerJob = "docker-install"

	// Batas isi yang dikirim dari halaman.
	MaxCompose = 64 << 10
	MaxEnv     = 16 << 10
)

// StackRootPlain: akar stack tanpa ZFS.
var StackRootPlain = "/srv/stacks"

// StackStaging: tempat helper (yang hanya bisa menulis /etc/issboard)
// menaruh berkas sebelum stack-install memindahkannya. Bisa diganti di test.
var StackStaging = "/etc/issboard/stacks-staging"

var stackNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

// ValidStackName: aturan nama proyek compose (huruf kecil, angka, - _),
// sekaligus aman sebagai nama folder dan nama dataset.
func ValidStackName(n string) error {
	if !stackNameRe.MatchString(n) || n == "stacks" {
		return fmt.Errorf("nama stack %q tidak sah: huruf kecil, angka, - _ saja, maks 48, diawali huruf/angka", n)
	}
	return nil
}

var stackOps = map[string]bool{"up": true, "pull": true, "down": true, "restart": true, "remove": true}

func ValidStackOp(op string) bool { return stackOps[op] }

var dockerSources = map[string]bool{"debian": true, "docker": true}

func ValidDockerSource(s string) bool { return dockerSources[s] }

// composeFiles: nama berkas yang dikenali compose, urut prioritas.
var composeFiles = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// ---------- akar & daftar stack ----------

// StackRoot: satu akar stack. Pool kosong = /srv/stacks.
type StackRoot struct {
	Pool string `json:"pool,omitempty"`
	Dir  string `json:"dir"`
	// Dataset: dataset akar — <pool>/stacks, atau akar pilihan (Custom) dari
	// stack_datasets, mis. tank-main/prod.
	Dataset string `json:"dataset,omitempty"`
	Custom  bool   `json:"custom,omitempty"`
	// DBDir: mountpoint <akar>/db bila dataset itu ada (hanya akar pilihan).
	// Database app baru (folder data 16K) lalu dibuat di <akar>/db/<nama>,
	// bukan di dalam folder stack — pola host yang memisahkan DB.
	DBDir string `json:"db_dir,omitempty"`
}

// mounts: dataset filesystem yang ter-mount → mountpoint, urut zfs list.
func (e *Executor) mounts(ctx context.Context) ([]string, map[string]string) {
	out, err := e.Run(ctx, "zfs", "list", "-H", "-o", "name,mountpoint", "-t", "filesystem")
	if err != nil {
		return nil, nil
	}
	var order []string
	mp := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\t")
		if len(f) == 2 && strings.HasPrefix(f[1], "/") {
			order = append(order, f[0])
			mp[f[0]] = f[1]
		}
	}
	return order, mp
}

// stackRoots: /srv/stacks (selalu, walau belum ada) + dataset <pool>/stacks
// yang ter-mount + akar pilihan dari stack_datasets. Semua dari sistem.
func (e *Executor) stackRoots(ctx context.Context) []StackRoot {
	roots := []StackRoot{{Dir: StackRootPlain}}
	order, mp := e.mounts(ctx)
	seen := map[string]bool{}
	for _, ds := range order {
		pool, rest, ok := strings.Cut(ds, "/")
		if ok && rest == "stacks" {
			seen[ds] = true
			roots = append(roots, StackRoot{Pool: pool, Dir: mp[ds], Dataset: ds})
		}
	}
	for _, ds := range e.stackDatasets() {
		dir, ok := mp[ds]
		if !ok || seen[ds] {
			continue
		}
		seen[ds] = true
		pool, _, _ := strings.Cut(ds, "/")
		r := StackRoot{Pool: pool, Dir: dir, Dataset: ds, Custom: true}
		if db, ok := mp[ds+"/db"]; ok {
			r.DBDir = db
		}
		roots = append(roots, r)
	}
	return roots
}

// stackDatasets: akar stack pilihan, dari settings.conf yang ditulis helper
// sendiri lewat stack.root.
func (e *Executor) stackDatasets() []string {
	b, err := e.ReadFile(e.SettingsFile)
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range strings.Split(readSettings(b)["stack_datasets"], ",") {
		if p = strings.TrimSpace(p); p != "" && ValidStackDataset(p) == nil {
			out = append(out, p)
		}
	}
	return out
}

const MaxStackDatasets = 8

var stackDatasetRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}(/[A-Za-z0-9][A-Za-z0-9_.:-]{0,63}){1,4}$`)

// ValidStackDataset: dataset di bawah pool (bukan pool itu sendiri), bukan
// <pool>/stacks (yang sudah akar dengan sendirinya).
func ValidStackDataset(ds string) error {
	if !stackDatasetRe.MatchString(ds) || strings.Contains(ds, "..") {
		return fmt.Errorf("%q bukan nama dataset di bawah pool (mis. tank/prod)", ds)
	}
	if _, rest, _ := strings.Cut(ds, "/"); rest == "stacks" {
		return fmt.Errorf("%s sudah jadi akar stack dengan sendirinya", ds)
	}
	return nil
}

// stackTarget: tempat stack BARU — "" = /srv/stacks, "<pool>" =
// <pool>/stacks (dibuat bila belum ada), "<pool>/<...>" = akar pilihan yang
// terdaftar dan ter-mount.
func (e *Executor) stackTarget(ctx context.Context, where string) (StackRoot, error) {
	if where == "" || where == "-" {
		return StackRoot{Dir: StackRootPlain}, nil
	}
	roots := e.stackRoots(ctx)
	if strings.Contains(where, "/") {
		for _, r := range roots {
			if r.Custom && r.Dataset == where {
				return r, nil
			}
		}
		return StackRoot{}, fmt.Errorf("%s bukan akar stack (daftarkan dulu di Stack → Akar stack)", where)
	}
	if _, err := e.pool(ctx, where); err != nil {
		return StackRoot{}, err
	}
	for _, r := range roots {
		if !r.Custom && r.Pool == where {
			return r, nil
		}
	}
	return StackRoot{Pool: where, Dataset: where + "/stacks", Dir: "/" + where + "/stacks"}, nil
}

// StackDBSub: folder data database stack — satu-satunya yang recordsize-nya
// 16K. Lebih dari satu (atau tidak ada) = tidak ada yang dipisah ke <akar>/db.
func StackDBSub(list []string) string {
	subs, err := parseStackSubs(list)
	if err != nil {
		return ""
	}
	db := ""
	for _, s := range subs {
		if s.RecordSize == "16K" {
			if db != "" {
				return ""
			}
			db = s.Name
		}
	}
	return db
}

// stackRootSet: daftarkan (on) atau lepas akar stack pilihan. Hanya dataset
// yang ada dan ter-mount; melepas tidak menyentuh isinya.
func (e *Executor) stackRootSet(ctx context.Context, ds string, on bool) (string, error) {
	if err := ValidStackDataset(ds); err != nil {
		return "", err
	}
	cur := e.stackDatasets()
	if !on {
		var keep []string
		for _, d := range cur {
			if d != ds {
				keep = append(keep, d)
			}
		}
		if len(keep) == len(cur) {
			return "", fmt.Errorf("%s bukan akar stack", ds)
		}
		if _, err := e.settingsSet(map[string]string{"stack_datasets": strings.Join(keep, ",")}); err != nil {
			return "", err
		}
		return "akar dilepas: " + ds + " (stack di dalamnya tetap jalan, tapi tidak tampil lagi)", nil
	}
	if contains(cur, ds) {
		return "", fmt.Errorf("%s sudah jadi akar stack", ds)
	}
	if len(cur) >= MaxStackDatasets {
		return "", fmt.Errorf("paling banyak %d akar stack", MaxStackDatasets)
	}
	_, mp := e.mounts(ctx)
	if _, ok := mp[ds]; !ok {
		return "", fmt.Errorf("dataset %s tidak ada atau tidak ter-mount", ds)
	}
	for _, s := range e.allStacks(ctx) {
		if !s.Extra && (s.Root == ds+"/"+s.Name || strings.HasPrefix(ds+"/", s.Root+"/"+s.Name+"/")) {
			return "", fmt.Errorf("%s ada di dalam stack %s", ds, s.Name)
		}
	}
	if _, err := e.settingsSet(map[string]string{"stack_datasets": strings.Join(append(cur, ds), ",")}); err != nil {
		return "", err
	}
	return "akar stack ditambah: " + ds, nil
}

type Stack struct {
	Name    string `json:"name"`
	Dir     string `json:"dir"`
	File    string `json:"file"`
	Pool    string `json:"pool,omitempty"`
	Running int    `json:"running"`
	Total   int    `json:"total"`
	// Extra: proyek compose di folder lain yang diambil alih (compose_dirs).
	// Nama proyeknya ditentukan compose sendiri (name: di berkas atau nama
	// folder), persis seperti saat dijalankan manual — tanpa -p.
	Extra bool `json:"extra,omitempty"`
	// Catalog: "immich@v3.4.2" — stack dibuat dari katalog issboard (fase
	// 12B), dibaca dari x-issboard-catalog di berkas compose.
	Catalog string `json:"catalog,omitempty"`
	// Root: dataset akar tempat stack ini (kosong = /srv/stacks / diambil alih).
	Root string `json:"root,omitempty"`
}

// ExternalStack: proyek compose yang jalan dari folder di luar akar stack —
// tampil, tapi tidak dikelola dari sini.
type ExternalStack struct {
	Name    string `json:"name"`
	Dir     string `json:"dir,omitempty"`
	Running int    `json:"running"`
	Total   int    `json:"total"`
}

type StackListResult struct {
	Stacks   []Stack         `json:"stacks"`
	External []ExternalStack `json:"external"`
	Roots    []StackRoot     `json:"roots"`
	// Pools: pool tempat stack baru boleh dibuat (dataset <pool>/stacks/<nama>).
	Pools []string `json:"pools"`
	// Candidates: dataset <pool>/<x> ter-mount yang bisa dijadikan akar stack.
	Candidates []string `json:"candidates"`
	Docker     bool     `json:"docker"`
	Error      string   `json:"error,omitempty"`
}

func findCompose(dir string) string {
	for _, f := range composeFiles {
		if fi, err := os.Stat(filepath.Join(dir, f)); err == nil && fi.Mode().IsRegular() {
			return f
		}
	}
	return ""
}

// scanStacks: subfolder akar yang memuat berkas compose.
func scanStacks(roots []StackRoot) []Stack {
	var st []Stack
	seen := map[string]bool{}
	for _, r := range roots {
		ents, err := os.ReadDir(r.Dir)
		if err != nil {
			continue
		}
		for _, en := range ents {
			if !en.IsDir() || ValidStackName(en.Name()) != nil || seen[en.Name()] || (r.DBDir != "" && en.Name() == "db") {
				continue
			}
			dir := filepath.Join(r.Dir, en.Name())
			if f := findCompose(dir); f != "" {
				seen[en.Name()] = true
				st = append(st, Stack{Name: en.Name(), Dir: dir, File: f, Pool: r.Pool, Root: r.Dataset, Catalog: catalogMark(filepath.Join(dir, f))})
			}
		}
	}
	sort.Slice(st, func(i, j int) bool { return st[i].Name < st[j].Name })
	return st
}

var catalogMarkRe = regexp.MustCompile(`(?m)^x-issboard-catalog:[ \t]*["']?([a-z0-9][a-z0-9-]{0,31}@[A-Za-z0-9][A-Za-z0-9._+-]{0,63})["']?[ \t]*$`)

// catalogMark: id@versi app katalog dari berkas compose; kosong bila bukan.
// Hanya 64 KiB pertama dibaca — batas yang sama dengan MaxCompose.
func catalogMark(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, MaxCompose))
	if m := catalogMarkRe.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

var stackSubRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// StackSub: satu folder data di dalam stack.
type StackSub struct {
	Name       string
	RecordSize string // kosong = warisan
	// Owner: uid (= gid) pemilik folder yang baru dibuat, untuk image yang
	// berjalan bukan sebagai root (OpenCloud: 1000). 0 = root, dibiarkan.
	Owner int
}

// ParseStackSub: "postgres:16K" → {postgres 16K}, "data@1000" → {data,
// pemilik 1000}. Nama huruf kecil; recordsize dari daftar yang sama dengan
// properti dataset; pemilik 1–65534.
func ParseStackSub(v string) (StackSub, error) {
	v, own, hasOwn := strings.Cut(v, "@")
	owner := 0
	if hasOwn {
		n, err := strconv.Atoi(own)
		if err != nil || n < 1 || n > 65534 || strconv.Itoa(n) != own {
			return StackSub{}, fmt.Errorf("pemilik folder data %q tidak sah", own)
		}
		owner = n
	}
	n, rs, _ := strings.Cut(v, ":")
	if !stackSubRe.MatchString(n) {
		return StackSub{}, fmt.Errorf("nama folder data %q tidak sah", n)
	}
	if rs != "" && !contains([]string{"4K", "8K", "16K", "32K", "64K", "128K", "256K", "512K", "1M"}, rs) {
		return StackSub{}, fmt.Errorf("recordsize %q tidak dikenal", rs)
	}
	return StackSub{Name: n, RecordSize: rs, Owner: owner}, nil
}

func parseStackSubs(list []string) ([]StackSub, error) {
	if len(list) > 8 {
		return nil, fmt.Errorf("paling banyak 8 folder data")
	}
	var out []StackSub
	seen := map[string]bool{}
	for _, v := range list {
		s, err := ParseStackSub(v)
		if err != nil {
			return nil, err
		}
		if seen[s.Name] {
			return nil, fmt.Errorf("folder data %s disebut dua kali", s.Name)
		}
		seen[s.Name] = true
		out = append(out, s)
	}
	return out, nil
}

// composeProjectName: nama proyek bawaan compose dari nama folder — huruf
// kecil, hanya a-z 0-9 _ -, diawali huruf/angka.
func composeProjectName(dir string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(filepath.Base(dir)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	return strings.TrimLeft(b.String(), "_-")
}

// composeDirs: folder proyek yang diambil alih, dari settings.conf yang
// ditulis helper sendiri (bukan dari permintaan).
func (e *Executor) composeDirs() []string {
	b, err := e.ReadFile(e.SettingsFile)
	if err != nil {
		return nil
	}
	var out []string
	for _, p := range strings.Split(readSettings(b)["compose_dirs"], ",") {
		if p = strings.TrimSpace(p); p != "" && ValidWatchDir(p) == nil {
			out = append(out, p)
		}
	}
	return out
}

// allStacks: stack di akar + proyek yang diambil alih. Nama yang bentrok
// dengan stack di akar dilewati (akar menang).
func (e *Executor) allStacks(ctx context.Context) []Stack {
	st := scanStacks(e.stackRoots(ctx))
	seen := map[string]bool{}
	for _, s := range st {
		seen[s.Name] = true
	}
	for _, d := range e.composeDirs() {
		n := composeProjectName(d)
		f := findCompose(d)
		if f == "" || ValidStackName(n) != nil || seen[n] {
			continue
		}
		seen[n] = true
		st = append(st, Stack{Name: n, Dir: d, File: f, Extra: true})
	}
	sort.Slice(st, func(i, j int) bool { return st[i].Name < st[j].Name })
	return st
}

// stackAdopt: ambil alih (on) atau lepas proyek compose di folder lain.
// Mengambil alih hanya untuk folder yang memang disebut Docker sebagai
// working_dir proyek compose dan masih berisi berkas compose.
func (e *Executor) stackAdopt(ctx context.Context, dir string, on bool) (string, error) {
	if err := ValidWatchDir(dir); err != nil {
		return "", err
	}
	cur := e.composeDirs()
	if !on {
		var keep []string
		for _, d := range cur {
			if d != dir {
				keep = append(keep, d)
			}
		}
		if len(keep) == len(cur) {
			return "", fmt.Errorf("%s tidak sedang dikelola", dir)
		}
		if _, err := e.settingsSet(map[string]string{"compose_dirs": strings.Join(keep, ",")}); err != nil {
			return "", err
		}
		return "dilepas: " + dir + " (container tetap jalan)", nil
	}
	if contains(cur, dir) {
		return "", fmt.Errorf("%s sudah dikelola", dir)
	}
	out, err := e.Run(ctx, "docker", "ps", "-a", "--format", composePsFormat)
	if err != nil {
		return "", fmt.Errorf("daftar container: %w", err)
	}
	found := false
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Split(l, "\t"); len(f) == 3 && f[0] != "" && f[1] == dir {
			found = true
		}
	}
	if !found {
		return "", fmt.Errorf("tidak ada proyek compose yang jalan dari %s", dir)
	}
	if findCompose(dir) == "" {
		return "", fmt.Errorf("%s tidak berisi compose.yaml / docker-compose.yml", dir)
	}
	n := composeProjectName(dir)
	if err := ValidStackName(n); err != nil {
		return "", err
	}
	for _, s := range e.allStacks(ctx) {
		if s.Name == n {
			return "", fmt.Errorf("sudah ada stack bernama %q", n)
		}
	}
	if len(cur) >= MaxWatchDirs {
		return "", fmt.Errorf("paling banyak %d folder", MaxWatchDirs)
	}
	if _, err := e.settingsSet(map[string]string{"compose_dirs": strings.Join(append(cur, dir), ",")}); err != nil {
		return "", err
	}
	return "dikelola: " + n + " (" + dir + ")", nil
}

// composePsFormat: proyek, working_dir, state — satu baris per container.
const composePsFormat = `{{.Label "com.docker.compose.project"}}` + "\t" + `{{.Label "com.docker.compose.project.working_dir"}}` + "\t{{.State}}"

// stack: satu stack menurut namanya — dicari ulang dari akar, tidak pernah
// dari jalur yang dikirim.
func (e *Executor) stack(ctx context.Context, name string) (Stack, error) {
	if err := ValidStackName(name); err != nil {
		return Stack{}, err
	}
	for _, s := range e.allStacks(ctx) {
		if s.Name == name {
			return s, nil
		}
	}
	return Stack{}, fmt.Errorf("stack %q tidak ada di folder stack", name)
}

func (e *Executor) stackList(ctx context.Context) (string, error) {
	res := StackListResult{Stacks: []Stack{}, External: []ExternalStack{}, Pools: []string{}, Candidates: []string{}}
	res.Roots = e.stackRoots(ctx)
	isRoot := map[string]bool{}
	for _, r := range res.Roots {
		isRoot[r.Dataset] = true
	}
	order, _ := e.mounts(ctx)
	for _, ds := range order {
		if strings.Count(ds, "/") == 1 && !isRoot[ds] && ValidStackDataset(ds) == nil {
			res.Candidates = append(res.Candidates, ds)
		}
	}
	res.Stacks = e.allStacks(ctx)
	if res.Stacks == nil {
		res.Stacks = []Stack{}
	}
	if out, err := e.Run(ctx, "zpool", "list", "-H", "-o", "name"); err == nil {
		res.Pools = append(res.Pools, strings.Fields(out)...)
	}
	out, err := e.Run(ctx, "docker", "ps", "-a", "--format", composePsFormat)
	if err != nil {
		if _, lerr := exec.LookPath("docker"); lerr == nil {
			res.Error = "daftar container: " + err.Error()
		}
	} else {
		res.Docker = true
	}
	byName, byDir := map[string]int{}, map[string]int{}
	for i, s := range res.Stacks {
		byName[s.Name] = i
		if s.Extra {
			byDir[s.Dir] = i
		}
	}
	ext := map[string]*ExternalStack{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 3 || f[0] == "" {
			continue
		}
		run := f[2] == "running"
		i, ok := byName[f[0]]
		if ok && res.Stacks[i].Extra && f[1] != res.Stacks[i].Dir {
			ok = false
		}
		if !ok && f[1] != "" {
			i, ok = byDir[f[1]]
		}
		if ok && (f[1] == "" || f[1] == res.Stacks[i].Dir) {
			res.Stacks[i].Total++
			if run {
				res.Stacks[i].Running++
			}
			continue
		}
		x := ext[f[0]]
		if x == nil {
			x = &ExternalStack{Name: f[0], Dir: f[1]}
			ext[f[0]] = x
		}
		x.Total++
		if run {
			x.Running++
		}
	}
	for _, x := range ext {
		res.External = append(res.External, *x)
	}
	sort.Slice(res.External, func(i, j int) bool { return res.External[i].Name < res.External[j].Name })
	b, _ := json.Marshal(res)
	return string(b), nil
}

// ---------- compose ----------

// composeCmd: `docker compose` (plugin v2) atau `docker-compose` (v1, mis.
// paket Debian 12). DOCKER_CONFIG ke /tmp: helper tidak bisa membaca /root
// (ProtectHome) dan tidak butuh kredensial registry siapa pun.
func (e *Executor) composeCmd(ctx context.Context) ([]string, error) {
	if _, err := e.Run(ctx, "env", "DOCKER_CONFIG=/tmp/.docker", "docker", "compose", "version"); err == nil {
		return []string{"env", "DOCKER_CONFIG=/tmp/.docker", "docker", "compose"}, nil
	}
	if _, err := e.Run(ctx, "env", "DOCKER_CONFIG=/tmp/.docker", "docker-compose", "version"); err == nil {
		return []string{"env", "DOCKER_CONFIG=/tmp/.docker", "docker-compose"}, nil
	}
	return nil, fmt.Errorf("docker compose tidak terpasang")
}

func stackArgs(s Stack) []string {
	if s.Extra {
		return []string{"--project-directory", s.Dir, "-f", filepath.Join(s.Dir, s.File)}
	}
	return []string{"--project-directory", s.Dir, "-f", filepath.Join(s.Dir, s.File), "-p", s.Name}
}

func (e *Executor) stackGet(ctx context.Context, name string) (string, error) {
	s, err := e.stack(ctx, name)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, s.File))
	if err != nil {
		return "", err
	}
	_, envErr := os.Stat(filepath.Join(s.Dir, ".env"))
	out, _ := json.Marshal(map[string]any{"stack": s, "compose": string(b), "has_env": envErr == nil})
	return string(out), nil
}

// stackEnv: isi .env (kelas S di issboard — biasanya memuat kata sandi).
func (e *Executor) stackEnv(ctx context.Context, name string) (string, error) {
	s, err := e.stack(ctx, name)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, ".env"))
	if os.IsNotExist(err) {
		return "", nil
	}
	return string(b), err
}

func (e *Executor) stackLogs(ctx context.Context, name string, tail int64) (string, error) {
	s, err := e.stack(ctx, name)
	if err != nil {
		return "", err
	}
	if tail <= 0 || tail > 1000 {
		tail = 200
	}
	cc, err := e.composeCmd(ctx)
	if err != nil {
		return "", err
	}
	args := append(append(cc[1:], stackArgs(s)...), "logs", "--no-color", "--timestamps", "--tail", strconv.FormatInt(tail, 10))
	return e.Run(ctx, cc[0], args...)
}

// stackSave: periksa → taruh di staging → `docker compose config` →
// stack-install (systemd-run, namespace host) memindahkannya.
func (e *Executor) stackSave(ctx context.Context, req Request) (string, error) {
	name := req.Target
	if err := ValidStackName(name); err != nil {
		return "", err
	}
	if len(req.Compose) == 0 || len(req.Compose) > MaxCompose {
		return "", fmt.Errorf("compose.yaml kosong atau lebih dari %d KiB", MaxCompose>>10)
	}
	if len(req.Env) > MaxEnv {
		return "", fmt.Errorf(".env lebih dari %d KiB", MaxEnv>>10)
	}
	if strings.ContainsRune(req.Compose+req.Env, 0) {
		return "", fmt.Errorf("isi berkas memuat karakter NUL")
	}
	if _, err := parseStackSubs(req.Subs); err != nil {
		return "", err
	}

	// Stack yang sudah ada: tetap di tempatnya, Pool permintaan diabaikan.
	// Stack baru: pool harus ada di zpool list (atau kosong = /srv/stacks).
	dir, pool, isNew := "", req.Name, false
	if s, err := e.stack(ctx, name); err == nil {
		dir, pool = s.Dir, s.Pool
		if req.KeepEnv {
			b, err := os.ReadFile(filepath.Join(dir, ".env"))
			if err != nil && !os.IsNotExist(err) {
				return "", err
			}
			req.Env = string(b)
		}
	} else {
		isNew = true
		root, err := e.stackTarget(ctx, pool)
		if err != nil {
			return "", err
		}
		if root.DBDir != "" && name == "db" {
			return "", fmt.Errorf("nama db dipakai untuk dataset database di %s", root.Dataset)
		}
		dir = filepath.Join(root.Dir, name)
		if ents, err := os.ReadDir(dir); err == nil && len(ents) > 0 {
			return "", fmt.Errorf("%s sudah ada dan berisi — pilih nama lain", dir)
		}
	}

	stage := filepath.Join(StackStaging, name)
	_ = os.RemoveAll(stage)
	if err := os.MkdirAll(stage, 0o700); err != nil {
		return "", err
	}
	if err := e.WriteFile(filepath.Join(stage, "compose.yaml"), []byte(req.Compose), 0o644); err != nil {
		return "", err
	}
	if err := e.WriteFile(filepath.Join(stage, ".env"), []byte(req.Env), 0o600); err != nil {
		return "", err
	}
	cc, err := e.composeCmd(ctx)
	if err != nil {
		_ = os.RemoveAll(stage)
		return "", err
	}
	args := append(cc[1:], "--project-directory", dir, "-f", filepath.Join(stage, "compose.yaml"),
		"--env-file", filepath.Join(stage, ".env"), "-p", name, "config", "-q")
	if _, err := e.Run(ctx, cc[0], args...); err != nil {
		_ = os.RemoveAll(stage)
		return "", fmt.Errorf("compose.yaml tidak sah — tidak ada yang disimpan: %w", err)
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	p := pool
	if p == "" {
		p = "-"
	}
	hargs := []string{self, "stack-install", name, p}
	if len(req.Subs) > 0 {
		hargs = append(hargs, strings.Join(req.Subs, ","))
	}
	out, err := e.host(ctx, "stack-install", hargs...)
	if err != nil {
		_ = os.RemoveAll(stage)
		return out, err
	}
	msg := "disimpan"
	if isNew {
		msg = "stack dibuat"
	}
	return msg + ": " + strings.TrimSpace(out), nil
}

// ---------- stack-install (systemd-run, namespace host, root) ----------

func mountpointOf(ds string) (string, error) {
	mp, err := exec.Command("zfs", "get", "-H", "-o", "value", "mountpoint", ds).Output()
	if err != nil || !strings.HasPrefix(strings.TrimSpace(string(mp)), "/") {
		return "", fmt.Errorf("dataset %s tidak punya mountpoint", ds)
	}
	return strings.TrimSpace(string(mp)), nil
}

// ensureDBDataset: <akar>/db/<nama> untuk database stack. Mountpoint-nya
// harus tempat yang sudah ditulis ke .env (DB_DIR); yang sudah ada dan
// berisi untuk stack BARU ditolak — itu data app lain.
func ensureDBDataset(ds, want, rs string, exists, isNew bool) error {
	if !exists {
		args := []string{"create"}
		if rs != "" {
			args = append(args, "-o", "recordsize="+rs)
		}
		if out, err := exec.Command("zfs", append(args, ds)...).CombinedOutput(); err != nil {
			return fmt.Errorf("zfs create %s: %v: %s", ds, err, strings.TrimSpace(string(out)))
		}
		fmt.Printf("dataset %s dibuat\n", ds)
	}
	mp, err := mountpointOf(ds)
	if err != nil {
		return err
	}
	if mp != want {
		return fmt.Errorf("dataset %s ter-mount di %s, bukan %s", ds, mp, want)
	}
	if ents, _ := os.ReadDir(mp); exists && isNew && len(ents) > 0 {
		return fmt.Errorf("%s sudah berisi data lain — pilih nama stack lain", mp)
	}
	return nil
}

// chownSub: folder data yang BARU dibuat diserahkan ke uid image-nya —
// yang sudah ada tidak pernah disentuh.
func chownSub(path string, owner int) error {
	if owner == 0 {
		return nil
	}
	if err := os.Chown(path, owner, owner); err != nil {
		return fmt.Errorf("chown %s: %w", path, err)
	}
	fmt.Printf("%s milik uid %d\n", path, owner)
	return nil
}

// StackInstall: `issboard-helper stack-install <nama> <pool|->`. Membuat
// folder/dataset bila perlu, lalu memindahkan berkas dari staging. Nama dan
// pool dicek ulang; jalur dirakit di sini, bukan diterima.
func StackInstall(name, pool, subsArg string) error {
	if err := ValidStackName(name); err != nil {
		return err
	}
	var subList []string
	if subsArg != "" {
		subList = strings.Split(subsArg, ",")
	}
	subs, err := parseStackSubs(subList)
	if err != nil {
		return err
	}
	stage := filepath.Join(StackStaging, name)
	if _, err := os.Stat(filepath.Join(stage, "compose.yaml")); err != nil {
		return fmt.Errorf("staging %s tidak ada", name)
	}
	defer os.RemoveAll(stage)
	e := NewExecutor()
	ctx := context.Background()

	// dbBase/dbDir: <akar>/db dan mountpoint-nya, bila database stack ini
	// dipisah ke sana (akar pilihan yang punya anak db).
	dir, dsBase, dbBase, dbDir, isNew := "", "", "", "", false
	if s, err := e.stack(ctx, name); err == nil {
		dir = s.Dir
		if s.Root != "" {
			dsBase = s.Root + "/" + name
			for _, r := range e.stackRoots(ctx) {
				if r.Dataset == s.Root && r.DBDir != "" {
					dbBase, dbDir = r.Dataset+"/db", r.DBDir
				}
			}
		}
	} else {
		isNew = true
		root, err := e.stackTarget(ctx, pool)
		if err != nil {
			return err
		}
		if root.Dataset == "" {
			dir = filepath.Join(StackRootPlain, name)
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
		} else {
			if root.DBDir != "" && name == "db" {
				return fmt.Errorf("nama db dipakai untuk dataset database di %s", root.Dataset)
			}
			need := []string{root.Dataset + "/" + name}
			if !root.Custom {
				need = append([]string{root.Dataset}, need...)
			}
			for _, ds := range need {
				if _, err := e.dataset(ctx, ds); err == nil {
					continue
				}
				if out, err := exec.Command("zfs", "create", ds).CombinedOutput(); err != nil {
					return fmt.Errorf("zfs create %s: %v: %s", ds, err, strings.TrimSpace(string(out)))
				}
			}
			dsBase = root.Dataset + "/" + name
			if dir, err = mountpointOf(dsBase); err != nil {
				return err
			}
			// Dataset yang dibuat lebih dulu (pola "buat dataset dulu") boleh,
			// asal kosong: isi orang lain tidak ditimpa.
			if ents, _ := os.ReadDir(dir); len(ents) > 0 && findCompose(dir) == "" {
				return fmt.Errorf("%s sudah berisi — pilih nama lain", dir)
			}
			if root.DBDir != "" {
				dbBase, dbDir = root.Dataset+"/db", root.DBDir
			}
		}
	}

	// Folder data: dataset anak bila stack-nya dataset (snapshot, rollback,
	// dan recordsize sendiri — database 16K), folder biasa bila tidak. Yang
	// sudah ada dibiarkan apa adanya. Database (satu-satunya folder 16K) ke
	// <akar>/db/<nama> bila akarnya punya db: untuk stack baru, atau stack
	// lama yang DB-nya memang sudah di sana.
	dbSub := StackDBSub(subList)
	for _, sb := range subs {
		path := filepath.Join(dir, sb.Name)
		if dsBase == "" {
			_, serr := os.Stat(path)
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			if os.IsNotExist(serr) {
				if err := chownSub(path, sb.Owner); err != nil {
					return err
				}
			}
			continue
		}
		ds := dsBase + "/" + sb.Name
		if sb.Name == dbSub && dbBase != "" {
			dbDs := dbBase + "/" + name
			_, derr := e.dataset(ctx, dbDs)
			if isNew || derr == nil {
				if err := ensureDBDataset(dbDs, filepath.Join(dbDir, name), sb.RecordSize, derr == nil, isNew); err != nil {
					return err
				}
				continue
			}
		}
		if _, err := e.dataset(ctx, ds); err == nil {
			continue
		}
		if _, err := os.Stat(path); err == nil {
			// Folder biasa dengan nama itu sudah ada: jangan ditimpa mount.
			fmt.Printf("%s sudah ada sebagai folder biasa — dibiarkan\n", path)
			continue
		}
		args := []string{"create"}
		if sb.RecordSize != "" {
			args = append(args, "-o", "recordsize="+sb.RecordSize)
		}
		if out, err := exec.Command("zfs", append(args, ds)...).CombinedOutput(); err != nil {
			return fmt.Errorf("zfs create %s: %v: %s", ds, err, strings.TrimSpace(string(out)))
		}
		fmt.Printf("dataset %s dibuat\n", ds)
		if err := chownSub(path, sb.Owner); err != nil {
			return err
		}
	}

	file := findCompose(dir)
	if file == "" {
		file = "compose.yaml"
	}
	b, err := os.ReadFile(filepath.Join(stage, "compose.yaml"))
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(filepath.Join(dir, file)); err == nil && !bytes.Equal(old, b) {
		_ = os.WriteFile(filepath.Join(dir, file+".issboard-bak"), old, 0o644)
	}
	if err := writeAtomic(filepath.Join(dir, file), b, 0o644); err != nil {
		return err
	}
	env, _ := os.ReadFile(filepath.Join(stage, ".env"))
	envPath := filepath.Join(dir, ".env")
	if len(env) == 0 {
		if err := os.Remove(envPath); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else if err := writeAtomic(envPath, env, 0o600); err != nil {
		return err
	}
	fmt.Println(filepath.Join(dir, file))
	return nil
}

// ---------- job ----------

func (e *Executor) stackOp(ctx context.Context, name, op string) (string, error) {
	if !ValidStackOp(op) {
		return "", fmt.Errorf("aksi stack tidak dikenal: %q", op)
	}
	if _, err := e.stack(ctx, name); err != nil {
		return "", err
	}
	if _, err := e.composeCmd(ctx); err != nil {
		return "", err
	}
	if _, err := e.startJob(ctx, StackJob, op, name); err != nil {
		return "", err
	}
	return "compose " + op + " " + name + " berjalan — log tampil di halaman ini", nil
}

// runStackJob: `issboard-helper job stack <op> <nama>`.
func runStackJob(args []string) error {
	imageOp := len(args) == 2 && (args[0] == "image-update" || args[0] == "image-rollback")
	if len(args) != 2 || (!ValidStackOp(args[0]) && !imageOp) {
		return fmt.Errorf("argumen job stack tidak sah: %v", args)
	}
	op, name := args[0], args[1]
	e := NewExecutor()
	ctx := context.Background()
	s, err := e.stack(ctx, name)
	if err != nil {
		return err
	}
	cc, err := e.composeCmd(ctx)
	if err != nil {
		return err
	}
	// Di luar sandbox: pakai config docker root yang biasa (kredensial
	// registry privat, bila ada).
	base := append(cc[2:], stackArgs(s)...)
	compose := func(a ...string) error { return sh(base[0], append(base[1:], a...)...) }
	fmt.Printf("stack %s · %s\n", s.Name, filepath.Join(s.Dir, s.File))
	switch op {
	case "image-update":
		return runImageUpdate(e, s, compose)
	case "image-rollback":
		return runImageRollback(s, compose)
	case "up":
		return compose("up", "-d")
	case "pull":
		step("mengambil image terbaru")
		if err := compose("pull"); err != nil {
			return err
		}
		step("menjalankan ulang yang berubah")
		return compose("up", "-d")
	case "down":
		return compose("down")
	case "restart":
		return compose("restart")
	case "remove":
		step("menghentikan dan melepas container (volume & folder TIDAK dihapus)")
		if err := compose("down"); err != nil {
			return err
		}
		to := filepath.Join(s.Dir, s.File+".issboard-dihapus-"+time.Now().Format("20060102-1504"))
		if err := os.Rename(filepath.Join(s.Dir, s.File), to); err != nil {
			return err
		}
		fmt.Printf("berkas compose dipindah ke %s — folder %s dan isinya tetap ada\n", to, s.Dir)
		return nil
	}
	return nil
}

// ---------- status Docker ----------

type DockerState struct {
	Installed bool   `json:"installed"`
	Active    bool   `json:"active"`
	Version   string `json:"version,omitempty"`
	// Compose: "plugin" (docker compose v2) | "v1" (docker-compose) | "".
	Compose        string `json:"compose,omitempty"`
	ComposeVersion string `json:"compose_version,omitempty"`
	// Source: paket yang terpasang — "debian" (docker.io) | "docker" (docker-ce).
	Source    string `json:"source,omitempty"`
	DataRoot  string `json:"data_root,omitempty"`
	LogDriver string `json:"log_driver,omitempty"`
	// LogBounded: log container dibatasi ukurannya (local, atau json-file
	// dengan max-size di daemon.json).
	LogBounded bool `json:"log_bounded"`
	Group      bool `json:"group"` // user issboard anggota grup docker
	// Distro: untuk pilihan sumber. ComposeNote: peringatan per distro.
	Distro      string   `json:"distro"`
	Supported   bool     `json:"supported"`
	ComposeNote string   `json:"compose_note,omitempty"`
	Pools       []string `json:"pools"`
	Busy        string   `json:"busy,omitempty"`
}

// DaemonJSON: lokasi daemon.json; diganti di test.
var DaemonJSON = "/etc/docker/daemon.json"

func (e *Executor) dockerStatus(ctx context.Context) (string, error) {
	osr := osReleaseAt(aptPath("etc/os-release"))
	st := DockerState{Distro: osr["PRETTY_NAME"], Supported: isDebian(osr) || isUbuntu(osr), Pools: []string{}}
	if debianMajor(osr) == 12 {
		st.ComposeNote = "Debian 12: paket docker-compose bawaan masih versi 1 (perintah docker-compose). Repo resmi Docker memberi docker compose v2."
	}
	if _, err := exec.LookPath("docker"); err == nil {
		st.Installed = true
	} else if _, err := e.Run(ctx, "docker", "--version"); err == nil {
		st.Installed = true // test & PATH sempit
	}
	if out, _ := e.Run(ctx, "systemctl", "is-active", "docker.service"); strings.TrimSpace(out) == "active" {
		st.Active = true
	}
	if st.Active {
		if out, err := e.Run(ctx, "docker", "info", "--format", "{{.ServerVersion}}\t{{.DockerRootDir}}\t{{.LoggingDriver}}"); err == nil {
			f := strings.Split(strings.TrimSpace(out), "\t")
			if len(f) == 3 {
				st.Version, st.DataRoot, st.LogDriver = f[0], f[1], f[2]
			}
		}
	}
	if out, err := e.Run(ctx, "env", "DOCKER_CONFIG=/tmp/.docker", "docker", "compose", "version", "--short"); err == nil {
		st.Compose, st.ComposeVersion = "plugin", strings.TrimSpace(out)
	} else if out, err := e.Run(ctx, "docker-compose", "version", "--short"); err == nil {
		st.Compose, st.ComposeVersion = "v1", strings.TrimSpace(out)
	}
	ins := e.installedSet(ctx, []string{"docker-ce", "docker.io"})
	switch {
	case ins["docker-ce"] != "":
		st.Source = "docker"
	case ins["docker.io"] != "":
		st.Source = "debian"
	}
	dj := map[string]any{}
	if b, err := os.ReadFile(DaemonJSON); err == nil {
		_ = json.Unmarshal(b, &dj)
	}
	if st.LogDriver == "" {
		st.LogDriver, _ = dj["log-driver"].(string)
	}
	opts, _ := dj["log-opts"].(map[string]any)
	st.LogBounded = logBounded(st.LogDriver, opts)
	if out, err := e.Run(ctx, "id", "-nG", "issboard"); err == nil {
		st.Group = contains(strings.Fields(out), "docker")
	}
	if out, err := e.Run(ctx, "zpool", "list", "-H", "-o", "name"); err == nil {
		st.Pools = append(st.Pools, strings.Fields(out)...)
	}
	st.Busy = e.aptBusy(ctx, "")
	b, _ := json.Marshal(st)
	return string(b), nil
}

func (e *Executor) dockerInstall(ctx context.Context, req Request) (string, error) {
	if !ValidDockerSource(req.Name) {
		return "", fmt.Errorf("sumber Docker tidak dikenal: %q", req.Name)
	}
	osr := osReleaseAt(aptPath("etc/os-release"))
	if !isDebian(osr) && !isUbuntu(osr) {
		return "", fmt.Errorf("pemasang Docker hanya untuk Debian dan Ubuntu")
	}
	if _, err := e.Run(ctx, "docker", "--version"); err == nil {
		return "", fmt.Errorf("Docker sudah terpasang")
	}
	pool := "-"
	if req.Target != "" {
		p, err := e.pool(ctx, req.Target)
		if err != nil {
			return "", err
		}
		pool = p
	}
	if busy := e.aptBusy(ctx, JobPrefix+DockerJob); busy != "" {
		return "", fmt.Errorf("%s — tunggu sampai selesai", busy)
	}
	if _, err := e.startJob(ctx, DockerJob, req.Name, pool); err != nil {
		return "", err
	}
	return "pemasangan Docker berjalan — log tampil di halaman ini", nil
}

// ---------- job pemasangan Docker ----------

// dockerKeyFingerprint: kunci penanda tangan repo resmi Docker
// (docs.docker.com/engine/install/debian). Kunci yang diunduh dicocokkan
// dengan ini sebelum ditulis — HTTPS saja tidak cukup jadi akar kepercayaan.
const dockerKeyFingerprint = "9DC858229FC7DD38854AE2D88D81803C0EBFCD88"

// logBounded: hanya json-file (bawaan) yang tumbuh tanpa batas kalau tidak
// diberi max-size. local, journald, syslog, dan lainnya diatur di tempat lain.
func logBounded(driver string, opts map[string]any) bool {
	if driver != "" && driver != "json-file" {
		return true
	}
	return opts != nil && opts["max-size"] != nil
}

// dockerLogs: tulis batas log ke daemon.json lalu restart Docker — sebagai
// job, karena restart memakan waktu dan container perlu dinyalakan lagi.
func (e *Executor) dockerLogs(ctx context.Context) (string, error) {
	if _, err := e.Run(ctx, "docker", "--version"); err != nil {
		return "", fmt.Errorf("Docker belum terpasang")
	}
	if busy := e.aptBusy(ctx, JobPrefix+DockerJob); busy != "" {
		return "", fmt.Errorf("%s — tunggu sampai selesai", busy)
	}
	if _, err := e.startJob(ctx, DockerJob, "limit-logs"); err != nil {
		return "", err
	}
	return "membatasi log Docker — log tampil di halaman ini", nil
}

// boundLogs: murni. Untuk Docker yang sudah jalan: driver kosong → local;
// json-file tanpa max-size → diberi max-size (driver-nya tidak diganti).
// Driver lain tidak disentuh. Kunci lain milik orang lain tetap.
func boundLogs(dj map[string]any) ([]byte, bool) {
	changed := false
	driver, _ := dj["log-driver"].(string)
	opts, _ := dj["log-opts"].(map[string]any)
	switch {
	case driver == "":
		dj["log-driver"] = "local"
		if opts == nil {
			opts = map[string]any{}
		}
		fallthrough
	case driver == "json-file" && (opts == nil || opts["max-size"] == nil):
		if opts == nil {
			opts = map[string]any{}
		}
		if opts["max-size"] == nil {
			opts["max-size"] = "20m"
		}
		if opts["max-file"] == nil {
			opts["max-file"] = "5"
		}
		dj["log-opts"] = opts
		changed = true
	}
	b, _ := json.MarshalIndent(dj, "", "  ")
	return append(b, '\n'), changed
}

// limitLogsJob: daemon.json → restart docker → nyalakan lagi container yang
// tadinya jalan (yang tanpa restart policy tidak menyala sendiri).
func limitLogsJob() error {
	dj := map[string]any{}
	old, err := os.ReadFile(DaemonJSON)
	if err == nil {
		if err := json.Unmarshal(old, &dj); err != nil {
			return fmt.Errorf("%s bukan JSON yang sah — betulkan dulu: %w", DaemonJSON, err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	b, changed := boundLogs(dj)
	if !changed {
		fmt.Println("log sudah dibatasi — tidak ada yang diubah")
		return nil
	}
	step("menulis " + DaemonJSON)
	if old != nil {
		_ = os.WriteFile(DaemonJSON+".issboard-bak", old, 0o644)
		fmt.Println("cadangan: " + DaemonJSON + ".issboard-bak")
	}
	if err := os.MkdirAll(filepath.Dir(DaemonJSON), 0o755); err != nil {
		return err
	}
	fmt.Println(string(b))
	if err := writeAtomic(DaemonJSON, b, 0o644); err != nil {
		return err
	}
	ids, _ := exec.Command("docker", "ps", "-q").Output()
	step("restart Docker")
	if err := sh("systemctl", "restart", "docker.service"); err != nil {
		if old != nil {
			_ = writeAtomic(DaemonJSON, old, 0o644)
		} else {
			_ = os.Remove(DaemonJSON)
		}
		_ = sh("systemctl", "restart", "docker.service")
		return fmt.Errorf("Docker gagal start dengan pengaturan baru — daemon.json dikembalikan: %w", err)
	}
	if run := strings.Fields(string(ids)); len(run) > 0 {
		step("menyalakan lagi container yang tadi jalan")
		_ = sh("docker", append([]string{"start"}, run...)...)
	}
	fmt.Println("\nBerlaku untuk container yang DIBUAT sesudah ini. Container lama tetap memakai pengaturan lamanya sampai dibuat ulang (Stack → Perbarui image, atau docker compose up -d --force-recreate).")
	return nil
}

func runDockerJob(args []string) error {
	if len(args) == 1 && args[0] == "limit-logs" {
		return limitLogsJob()
	}
	if len(args) != 2 || !ValidDockerSource(args[0]) {
		return fmt.Errorf("argumen pasang Docker tidak sah: %v", args)
	}
	src, pool := args[0], args[1]
	osr := osReleaseAt(aptPath("etc/os-release"))
	fmt.Printf("sistem: %s · sumber: %s\n", osr["PRETTY_NAME"], map[string]string{"debian": "paket distro", "docker": "repo resmi Docker"}[src])
	if _, err := exec.LookPath("docker"); err == nil {
		return fmt.Errorf("Docker sudah terpasang")
	}
	os.Setenv("NEEDRESTART_MODE", "l")
	e := NewExecutor()
	ctx := context.Background()

	dataRoot := ""
	if pool != "-" {
		if _, err := e.pool(ctx, pool); err != nil {
			return err
		}
		ds := pool + "/docker"
		step("menyiapkan dataset " + ds + " untuk data Docker")
		if _, err := e.dataset(ctx, ds); err != nil {
			if err := sh("zfs", "create", ds); err != nil {
				return err
			}
		}
		mp, err := exec.Command("zfs", "get", "-H", "-o", "value", "mountpoint", ds).Output()
		if err != nil || !strings.HasPrefix(strings.TrimSpace(string(mp)), "/") {
			return fmt.Errorf("dataset %s tidak punya mountpoint", ds)
		}
		dataRoot = strings.TrimSpace(string(mp))
	}

	// daemon.json ditulis SEBELUM paket dipasang: dockerd langsung jalan
	// dengan pengaturan ini sejak start pertama.
	step("menulis " + DaemonJSON)
	if err := writeDaemonJSON(dataRoot); err != nil {
		return err
	}

	var pkgs []string
	switch {
	case src == "docker":
		if err := addDockerRepo(osr); err != nil {
			return err
		}
		pkgs = []string{"docker-ce", "docker-ce-cli", "containerd.io", "docker-buildx-plugin", "docker-compose-plugin"}
	case isUbuntu(osr):
		pkgs = []string{"docker.io", "docker-compose-v2"}
	default:
		pkgs = []string{"docker.io", "docker-compose"}
	}
	if err := aptUpdate(); err != nil {
		return err
	}
	step("memasang " + strings.Join(pkgs, " "))
	if err := aptGet(append(append([]string{}, aptRealOpts...), append([]string{"install"}, pkgs...)...)...); err != nil {
		return err
	}

	step("menambahkan user issboard ke grup docker")
	if err := sh("usermod", "-aG", "docker", "issboard"); err != nil {
		fmt.Println("⚠ gagal — container tidak akan terbaca sampai ini dibetulkan")
	}
	step("memeriksa Docker")
	if err := sh("docker", "info", "--format", "versi {{.ServerVersion}} · data {{.DockerRootDir}} · log {{.LoggingDriver}} · storage {{.Driver}}"); err != nil {
		return err
	}
	// issboard baru mendapat grup docker setelah dinyalakan ulang. Socket
	// tetap menerima koneksi; halaman hanya terputus sesaat.
	fmt.Println("\nissboard dinyalakan ulang supaya bisa membaca container (halaman tersambung lagi sendiri)")
	_ = exec.Command("systemctl", "try-restart", "issboard.service").Run()
	return nil
}

// writeDaemonJSON: menambah kunci yang belum ada; yang sudah diatur orang
// lain tidak ditimpa. Berkas lama dicadangkan.
func writeDaemonJSON(dataRoot string) error {
	dj := map[string]any{}
	old, err := os.ReadFile(DaemonJSON)
	if err == nil {
		if err := json.Unmarshal(old, &dj); err != nil {
			return fmt.Errorf("%s ada tapi bukan JSON yang sah — betulkan dulu: %w", DaemonJSON, err)
		}
		_ = os.WriteFile(DaemonJSON+".issboard-bak", old, 0o644)
	}
	b, changed := mergeDaemonJSON(dj, dataRoot)
	if !changed {
		fmt.Println("tidak ada yang perlu ditambahkan")
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(DaemonJSON), 0o755); err != nil {
		return err
	}
	fmt.Println(string(b))
	return writeAtomic(DaemonJSON, b, 0o644)
}

// mergeDaemonJSON: murni, supaya bisa diuji. Log container yang tumbuh tanpa
// batas adalah cara paling umum disk server penuh.
func mergeDaemonJSON(dj map[string]any, dataRoot string) ([]byte, bool) {
	changed := false
	if _, ok := dj["log-driver"]; !ok {
		dj["log-driver"] = "local"
		if _, ok := dj["log-opts"]; !ok {
			dj["log-opts"] = map[string]any{"max-size": "20m", "max-file": "5"}
		}
		changed = true
	}
	if _, ok := dj["data-root"]; !ok && dataRoot != "" {
		dj["data-root"] = dataRoot
		changed = true
	}
	b, _ := json.MarshalIndent(dj, "", "  ")
	return append(b, '\n'), changed
}

func addDockerRepo(osr map[string]string) error {
	distro := "debian"
	if isUbuntu(osr) {
		distro = "ubuntu"
	}
	code := osr["VERSION_CODENAME"]
	if code == "" {
		code = osr["UBUNTU_CODENAME"]
	}
	if code == "" || !regexp.MustCompile(`^[a-z]+$`).MatchString(code) {
		return fmt.Errorf("codename distro tidak terbaca dari /etc/os-release")
	}
	url := "https://download.docker.com/linux/" + distro + "/gpg"
	step("mengunduh kunci repo Docker: " + url)
	cl := &http.Client{Timeout: 30 * time.Second}
	resp, err := cl.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("unduh kunci: HTTP %d", resp.StatusCode)
	}
	key, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return err
	}
	fp, err := armoredFingerprint(key)
	if err != nil {
		return fmt.Errorf("kunci Docker tidak terbaca: %w", err)
	}
	if fp != dockerKeyFingerprint {
		return fmt.Errorf("sidik jari kunci %s TIDAK cocok dengan kunci resmi Docker %s — dibatalkan", fp, dockerKeyFingerprint)
	}
	fmt.Printf("sidik jari cocok: %s\n", fp)
	arch, err := exec.Command("dpkg", "--print-architecture").Output()
	if err != nil {
		return err
	}
	if err := os.MkdirAll("/etc/apt/keyrings", 0o755); err != nil {
		return err
	}
	if err := writeAtomic("/etc/apt/keyrings/docker.asc", key, 0o644); err != nil {
		return err
	}
	src := fmt.Sprintf("# Ditulis issboard.\nTypes: deb\nURIs: https://download.docker.com/linux/%s\nSuites: %s\nComponents: stable\nArchitectures: %s\nSigned-By: /etc/apt/keyrings/docker.asc\n",
		distro, code, strings.TrimSpace(string(arch)))
	fmt.Print(src)
	return writeAtomic("/etc/apt/sources.list.d/docker.sources", []byte(src), 0o644)
}

// armoredFingerprint: sidik jari v4 kunci utama (paket pertama, tag 6) dari
// kunci OpenPGP ber-armor: SHA-1 dari 0x99 ‖ panjang 2 byte ‖ isi paket.
func armoredFingerprint(armored []byte) (string, error) {
	var body strings.Builder
	in, header := false, false
	for _, l := range strings.Split(strings.ReplaceAll(string(armored), "\r", ""), "\n") {
		switch {
		case strings.HasPrefix(l, "-----BEGIN PGP PUBLIC KEY BLOCK"):
			in, header = true, true
		case strings.HasPrefix(l, "-----END PGP"):
			in = false
		case in && header:
			if strings.TrimSpace(l) == "" {
				header = false
			} else if !strings.Contains(l, ":") {
				header = false
				body.WriteString(l)
			}
		case in && strings.HasPrefix(l, "="):
			// checksum CRC24, bukan bagian data
		case in:
			body.WriteString(strings.TrimSpace(l))
		}
	}
	raw, err := base64.StdEncoding.DecodeString(body.String())
	if err != nil {
		return "", err
	}
	if len(raw) < 3 || raw[0]&0x80 == 0 {
		return "", fmt.Errorf("bukan paket OpenPGP")
	}
	var tag byte
	var n, off int
	if raw[0]&0x40 != 0 { // format baru
		tag = raw[0] & 0x3f
		switch l := int(raw[1]); {
		case l < 192:
			n, off = l, 2
		case l < 224:
			n, off = (l-192)<<8+int(raw[2])+192, 3
		case l == 255 && len(raw) >= 6:
			n, off = int(raw[2])<<24|int(raw[3])<<16|int(raw[4])<<8|int(raw[5]), 6
		default:
			return "", fmt.Errorf("panjang paket tidak didukung")
		}
	} else { // format lama
		tag = (raw[0] >> 2) & 0x0f
		switch raw[0] & 3 {
		case 0:
			n, off = int(raw[1]), 2
		case 1:
			n, off = int(raw[1])<<8|int(raw[2]), 3
		case 2:
			if len(raw) < 5 {
				return "", fmt.Errorf("paket terpotong")
			}
			n, off = int(raw[1])<<24|int(raw[2])<<16|int(raw[3])<<8|int(raw[4]), 5
		default:
			return "", fmt.Errorf("panjang paket tidak didukung")
		}
	}
	if tag != 6 {
		return "", fmt.Errorf("paket pertama bukan kunci publik (tag %d)", tag)
	}
	if off+n > len(raw) || n > 0xffff {
		return "", fmt.Errorf("paket terpotong")
	}
	pk := raw[off : off+n]
	if len(pk) == 0 || pk[0] != 4 {
		return "", fmt.Errorf("bukan kunci versi 4")
	}
	h := sha1.New()
	h.Write([]byte{0x99, byte(n >> 8), byte(n)})
	h.Write(pk)
	return strings.ToUpper(hex.EncodeToString(h.Sum(nil))), nil
}
