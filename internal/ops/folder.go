package ops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Folder biasa langsung di dalam mountpoint sebuah dataset — BUKAN dataset
// anak. Muncul di halaman Dataset supaya folder yang tertinggal (mis. app
// lama yang dibuat sebagai folder, bukan dataset) bisa dilihat dan dihapus
// tanpa terminal.
type Folder struct {
	Name     string    `json:"name"`
	Modified time.Time `json:"modified"`
	// Compose: ada compose.yml/compose.yaml di dalamnya (folder stack).
	Compose bool `json:"compose,omitempty"`
	// UsedBy: container yang me-mount folder ini atau proyek compose-nya
	// berada di sini. Diisi server issboard, bukan helper.
	UsedBy []string `json:"used_by,omitempty"`
	// Kind (diisi server): seberapa penting folder ini dijadikan dataset —
	// lihat FolderShared dkk.
	Kind string `json:"kind,omitempty"`
	// Projects: proyek compose (atau container tanpa proyek) yang memakainya.
	Projects []string `json:"projects,omitempty"`
	// Converted: untuk sisa konversi — dataset penggantinya memang ada.
	Converted bool `json:"converted,omitempty"`
}

// Jenis folder biasa, dari yang perlu ditindak sampai yang wajar.
const (
	// FolderShared: app (atau datanya) menumpang di dataset yang bukan
	// miliknya — akar stack, <akar>/db, pool, atau dataset app lain.
	// Rollback dataset itu ikut memutar balik app lain.
	FolderShared = "shared"
	// FolderApp: data app di dalam dataset app-nya sendiri — ikut snapshot
	// app-nya; dataset sendiri hanya bila perlu rollback/recordsize terpisah.
	FolderApp = "app"
	// FolderInner: di dalam folder data container (dataset ini sendiri
	// di-mount ke container, mis. isi Postgres) — bukan urusan pemilik.
	FolderInner = "inner"
	// FolderOld: sisa "Jadikan dataset" (<nama>.issboard-lama-<waktu>).
	FolderOld = "old"
	// FolderUnused: tidak dipakai container mana pun.
	FolderUnused = "unused"
)

var leftoverRe = regexp.MustCompile(`^(.+)\.issboard-lama-\d{8}-\d{6}$`)

// LeftoverBase: "data.issboard-lama-20261213-231939" → ("data", true).
func LeftoverBase(name string) (string, bool) {
	m := leftoverRe.FindStringSubmatch(name)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// ValidFolderName: satu komponen path, tanpa pemisah. Nama folder di host
// bebas (spasi, &, huruf apa pun) — yang dijaga hanya agar tidak bisa
// keluar dari mountpoint.
func ValidFolderName(n string) error {
	if n == "" || n == "." || n == ".." || n == ".zfs" || len(n) > 255 || strings.ContainsAny(n, "/\x00") {
		return fmt.Errorf("nama folder %q tidak sah", n)
	}
	return nil
}

func devOf(fi os.FileInfo) (uint64, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Dev), true
}

// underAny: p sama dengan salah satu mps, atau salah satunya ada di dalam p.
func underAny(p string, mps []string) string {
	for _, m := range mps {
		if m == p || strings.HasPrefix(m, p+"/") {
			return m
		}
	}
	return ""
}

// ListFolders: subfolder langsung di mp yang bukan mountpoint apa pun — beda
// perangkat (dataset anak yang ter-mount) atau tercatat sebagai mountpoint
// dataset di mps (yang tidak ter-mount pun tetap bukan folder biasa).
// Symlink dilewati.
func ListFolders(mp string, mps []string) ([]Folder, error) {
	base, err := os.Stat(mp)
	if err != nil {
		return nil, err
	}
	baseDev, _ := devOf(base)
	ents, err := os.ReadDir(mp)
	if err != nil {
		return nil, err
	}
	out := []Folder{}
	for _, e := range ents {
		if !e.IsDir() || e.Name() == ".zfs" {
			continue // IsDir false untuk symlink, juga yang menunjuk ke folder
		}
		p := filepath.Join(mp, e.Name())
		if contains(mps, p) {
			continue
		}
		fi, err := os.Lstat(p)
		if err != nil || !fi.IsDir() {
			continue
		}
		if d, ok := devOf(fi); ok && d != baseDev {
			continue
		}
		f := Folder{Name: e.Name(), Modified: fi.ModTime()}
		for _, c := range composeFiles {
			if _, err := os.Stat(filepath.Join(p, c)); err == nil {
				f.Compose = true
				break
			}
		}
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// MountpointsAll: mountpoint semua filesystem ZFS yang berupa path.
func MountpointsAll(ctx context.Context) ([]string, error) {
	out, err := runOut(ctx, "zfs", "list", "-H", "-o", "mountpoint", "-t", "filesystem")
	if err != nil {
		return nil, err
	}
	return absOnly(out), nil
}

func absOnly(out string) []string {
	var mps []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "/") {
			mps = append(mps, filepath.Clean(l))
		}
	}
	return mps
}

// folderPath: pagar helper sendiri — dataset persis ada dan ter-mount, nama
// satu komponen, path-nya folder sungguhan (bukan symlink), satu perangkat
// dengan dataset-nya, dan tidak ada mountpoint dataset di/di bawahnya.
func (e *Executor) folderPath(ctx context.Context, dataset, name string) (string, error) {
	ds, err := e.dataset(ctx, dataset)
	if err != nil {
		return "", err
	}
	if err := ValidFolderName(name); err != nil {
		return "", err
	}
	out, err := e.Run(ctx, "zfs", "get", "-H", "-o", "value", "mountpoint,mounted", ds)
	if err != nil {
		return "", err
	}
	v := strings.Fields(out)
	if len(v) != 2 || !strings.HasPrefix(v[0], "/") || v[1] != "yes" {
		return "", fmt.Errorf("%s tidak ter-mount ke sebuah path", ds)
	}
	mp := filepath.Clean(v[0])
	p := filepath.Join(mp, name)
	fi, err := os.Lstat(p)
	if err != nil {
		return "", fmt.Errorf("folder %s tidak ada", p)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("%s bukan folder (symlink atau berkas)", p)
	}
	base, err := os.Stat(mp)
	if err != nil {
		return "", err
	}
	if a, ok := devOf(fi); ok {
		if b, _ := devOf(base); a != b {
			return "", fmt.Errorf("%s adalah mountpoint, bukan folder biasa", p)
		}
	}
	all, err := e.Run(ctx, "zfs", "list", "-H", "-o", "mountpoint", "-t", "filesystem")
	if err != nil {
		return "", err
	}
	if m := underAny(p, absOnly(all)); m != "" {
		return "", fmt.Errorf("%s berisi mountpoint dataset %s — hapus dataset itu lewat menunya", p, m)
	}
	return p, nil
}

// folderSize: du sebagai root, satu filesystem. Jawabannya byte.
func (e *Executor) folderSize(ctx context.Context, dataset, name string) (string, error) {
	p, err := e.folderPath(ctx, dataset, name)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	out, err := e.Run(ctx, "du", "-sxb", "--", p)
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("terlalu banyak berkas untuk diukur dalam 45 detik")
		}
		return "", err
	}
	f := strings.Fields(out)
	if len(f) == 0 {
		return "", fmt.Errorf("du tidak menjawab")
	}
	if _, err := strconv.ParseInt(f[0], 10, 64); err != nil {
		return "", fmt.Errorf("du menjawab %q", f[0])
	}
	return f[0], nil
}

// destroyFolder: rm -rf satu folder. Lewat systemd-run karena helper melihat
// dataset hanya-baca (ProtectSystem=strict). --one-file-system: mount apa pun
// yang muncul di dalamnya setelah diperiksa tidak ikut terhapus. Path tanpa
// garis miring di ujung: kalau ditukar jadi symlink sesudah diperiksa, yang
// terhapus symlink-nya, bukan tujuannya.
func (e *Executor) destroyFolder(ctx context.Context, dataset, name string) (string, error) {
	p, err := e.folderPath(ctx, dataset, name)
	if err != nil {
		return "", err
	}
	if _, err := e.Run(ctx, "systemd-run", "--pipe", "--wait", "--collect", "--quiet",
		"--unit=issboard-rm-"+strconv.FormatInt(e.Now().UnixNano(), 36),
		"rm", "-rf", "--one-file-system", "--", p); err != nil {
		return "", fmt.Errorf("gagal menghapus %s: %w", p, err)
	}
	return "dihapus " + p, nil
}
