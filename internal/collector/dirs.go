package collector

// Ukuran folder yang dipantau (watch_dirs). Menghitungnya berarti membaca
// metadata setiap berkas — berat, dan membangunkan HDD yang tidur — jadi
// TIDAK PERNAH di jalur request. issboard-dirs.service (root, Nice/idle I/O)
// menjalankan MeasureDirs malam hari atau saat tombol "Hitung sekarang"
// ditekan, lalu menulis cache JSON yang dibaca halaman.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"syscall"
	"time"
)

type DirChild struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Dir  bool   `json:"dir"`
}

type DirSize struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"` // terpakai di disk (blok), bukan panjang berkas
	Files int64  `json:"files"`
	// Top: 10 isi terbesar langsung di bawah folder ini.
	Top    []DirChild `json:"top"`
	Others int        `json:"others,omitempty"` // isi lain di luar Top
	// Skipped: mount di dalamnya yang tidak ikut dihitung (overlay Docker,
	// tmpfs, proc, …) — supaya angka yang lebih kecil dari dugaan terjelaskan.
	Skipped    []string `json:"skipped,omitempty"`
	Unreadable int64    `json:"unreadable,omitempty"`
	Partial    bool     `json:"partial,omitempty"` // batas waktu habis
	Error      string   `json:"error,omitempty"`
	TookMS     int64    `json:"took_ms"`
}

type DirReport struct {
	WrittenAt time.Time `json:"written_at"`
	Dirs      []DirSize `json:"dirs"`
	Present   bool      `json:"present"`
}

var DirsCache = "/var/cache/issboard/dirs.json"

// ReadDirCache: berkas yang belum ada = belum pernah dihitung, bukan error.
func ReadDirCache(path string) (DirReport, error) {
	var r DirReport
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return DirReport{Dirs: []DirSize{}}, nil
	}
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return DirReport{Dirs: []DirSize{}}, fmt.Errorf("cache folder %s rusak: %w", path, err)
	}
	r.Present = true
	return r, nil
}

// Filesystem yang boleh dimasuki saat menyeberang mount. Selain ini
// (overlay, tmpfs, proc, sysfs, cgroup, fuse, nsfs, …) dilewati: overlay
// Docker menghitung ulang isi image, sisanya bukan data di disk.
var crossFS = map[int64]bool{
	0xEF53:     true, // ext2/3/4
	0x58465342: true, // xfs
	0x9123683E: true, // btrfs
	0x2FC12FC1: true, // zfs
	0xF2F52010: true, // f2fs
	0x4D44:     true, // vfat
	0x2011BAB0: true, // exfat
	0x5346544E: true, // ntfs
}

// MeasureDirs mengukur tiap folder, berbagi satu batas waktu.
func MeasureDirs(paths []string, budget time.Duration) DirReport {
	end := time.Now().Add(budget)
	r := DirReport{WrittenAt: time.Now(), Dirs: []DirSize{}, Present: true}
	for _, p := range paths {
		r.Dirs = append(r.Dirs, measureDir(p, end))
	}
	r.WrittenAt = time.Now()
	return r
}

type inoKey struct{ dev, ino uint64 }

func measureDir(root string, end time.Time) (d DirSize) {
	start := time.Now()
	d = DirSize{Path: root, Top: []DirChild{}}
	// Hasil bernama: defer harus mengubah nilai yang dikembalikan, bukan salinan.
	defer func() { d.TookMS = time.Since(start).Milliseconds() }()

	var rst syscall.Stat_t
	if err := syscall.Lstat(root, &rst); err != nil {
		d.Error = err.Error()
		return d
	}
	if rst.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		d.Error = "bukan folder"
		return d
	}
	seen := map[inoKey]bool{}
	devOK := map[uint64]bool{uint64(rst.Dev): true}
	children := map[string]*DirChild{}

	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if time.Now().After(end) {
			d.Partial = true
			return filepath.SkipAll
		}
		if err != nil {
			d.Unreadable++
			if e != nil && e.IsDir() && p != root {
				return fs.SkipDir
			}
			return nil
		}
		var st syscall.Stat_t
		if syscall.Lstat(p, &st) != nil {
			d.Unreadable++
			return nil
		}
		dev := uint64(st.Dev)
		if e.IsDir() && !devOK[dev] {
			var sf syscall.Statfs_t
			if syscall.Statfs(p, &sf) != nil || !crossFS[int64(sf.Type)] {
				d.Skipped = append(d.Skipped, p)
				return fs.SkipDir
			}
			devOK[dev] = true
		}
		if st.Nlink > 1 && !e.IsDir() {
			k := inoKey{dev, uint64(st.Ino)}
			if seen[k] {
				return nil
			}
			seen[k] = true
		}
		size := st.Blocks * 512
		d.Size += size
		if !e.IsDir() {
			d.Files++
		}
		if p != root {
			rel, _ := filepath.Rel(root, p)
			top := rel
			if i := indexSep(rel); i >= 0 {
				top = rel[:i]
			}
			c := children[top]
			if c == nil {
				c = &DirChild{Name: top}
				children[top] = c
			}
			if top == rel {
				c.Dir = e.IsDir()
			}
			c.Size += size
		}
		return nil
	})
	if err != nil && d.Error == "" {
		d.Error = err.Error()
	}
	all := make([]DirChild, 0, len(children))
	for _, c := range children {
		all = append(all, *c)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Size != all[j].Size {
			return all[i].Size > all[j].Size
		}
		return all[i].Name < all[j].Name
	})
	if len(all) > 10 {
		d.Others = len(all) - 10
		all = all[:10]
	}
	d.Top = all
	if len(d.Skipped) > 20 {
		d.Skipped = append(d.Skipped[:20], fmt.Sprintf("… dan %d lagi", len(d.Skipped)-20))
	}
	return d
}

func indexSep(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] == filepath.Separator {
			return i
		}
	}
	return -1
}

// WriteDirCache menulis atomik (rename), 0644: daftar folder dan ukurannya
// dibaca issboard tanpa root; halaman hanya menampilkannya ke yang sudah masuk.
func WriteDirCache(path string, r DirReport) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
