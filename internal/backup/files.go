package backup

// Sumber berkas: disalin ke staging/files/<nama>/ dengan mode, pemilik dan
// waktu ubah dipertahankan. Database SQLite (dikenali dari header-nya)
// TIDAK disalin mentah — saat app menulis, salinan mentah bisa rusak, dan
// dalam mode WAL isinya sebagian ada di -wal. Disalin lewat API backup
// SQLite (python3) lalu PRAGMA integrity_check; -wal/-shm/-journal-nya
// dilewati.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

var sqliteMagic = []byte("SQLite format 3\x00")

func isSQLite(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 16)
	n, _ := io.ReadFull(f, b)
	return n == 16 && bytes.Equal(b, sqliteMagic)
}

const sqliteBackupPy = `import sqlite3, sys
src = sqlite3.connect(sys.argv[1], timeout=30)
dst = sqlite3.connect(sys.argv[2])
src.backup(dst)
ok = dst.execute("pragma integrity_check").fetchone()[0]
dst.close(); src.close()
sys.exit(0 if ok == "ok" else "integrity_check: " + ok)
`

const sqliteCheckPy = `import sqlite3, sys
print(sqlite3.connect(sys.argv[1]).execute("pragma integrity_check").fetchone()[0])
`

func python() string {
	p, _ := exec.LookPath("python3")
	return p
}

// sqliteCopy: salinan konsisten + cek. Tanpa python3: salin biasa, dengan
// catatan (tetap lebih baik daripada tidak ada).
func sqliteCopy(src, dst string) (string, error) {
	py := python()
	if py == "" {
		return "tanpa python3: disalin mentah", copyFile(src, dst)
	}
	var errb strings.Builder
	c := exec.Command(py, "-I", "-c", sqliteBackupPy, src, dst)
	c.Stderr = &errb
	if err := c.Run(); err != nil {
		_ = os.Remove(dst)
		return "", fmt.Errorf("%s: %s", filepath.Base(src), lastLine(errb.String(), err))
	}
	return "", nil
}

// excluded: pola tanpa "/" dicocokkan ke nama di kedalaman mana pun; pola
// dengan "/" ke seluruh jalur relatif (jumlah segmen harus sama).
func excluded(rel string, pats []string) bool {
	base := filepath.Base(rel)
	for _, p := range pats {
		p = strings.TrimPrefix(strings.TrimSuffix(p, "/"), "./")
		if strings.Contains(p, "/") {
			if ok, _ := filepath.Match(p, rel); ok {
				return true
			}
		} else if ok, _ := filepath.Match(p, base); ok {
			return true
		}
	}
	return false
}

type copyStats struct {
	files, sqlite int
	notes         []string
}

// copyTree: src (folder atau berkas) → dst. rel untuk exclude dihitung dari src.
func copyTree(src, dst string, excl []string, st *copyStats) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return copyOne(src, dst, info, st)
	}
	// Berkas SQLite yang disalin lewat API: -wal/-shm/-journal-nya tidak perlu.
	skip := map[string]bool{}
	var dirs []string
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if rel != "." && excluded(rel, excl) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if skip[p] {
			return nil
		}
		target := filepath.Join(dst, rel)
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return err
			}
			dirs = append(dirs, p)
			return nil
		}
		if fi.Mode().IsRegular() && isSQLite(p) {
			for _, sfx := range []string{"-wal", "-shm", "-journal"} {
				skip[p+sfx] = true
				_ = os.Remove(target + sfx) // sempat tersalin sebelum db-nya (urutan nama)
			}
		}
		return copyOne(p, target, fi, st)
	})
	if err != nil {
		return err
	}
	// Atribut folder setelah isinya (mtime berubah saat diisi).
	for i := len(dirs) - 1; i >= 0; i-- {
		rel, _ := filepath.Rel(src, dirs[i])
		fi, err := os.Lstat(dirs[i])
		if err == nil {
			setAttrs(filepath.Join(dst, rel), fi)
		}
	}
	return nil
}

func copyOne(src, dst string, fi fs.FileInfo, st *copyStats) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	switch {
	case fi.Mode()&fs.ModeSymlink != 0:
		l, err := os.Readlink(src)
		if err != nil {
			return err
		}
		_ = os.Remove(dst)
		if err := os.Symlink(l, dst); err != nil {
			return err
		}
		if s, ok := fi.Sys().(*syscall.Stat_t); ok {
			_ = os.Lchown(dst, int(s.Uid), int(s.Gid))
		}
		return nil
	case !fi.Mode().IsRegular():
		return nil // soket, fifo, device: bukan data
	}
	if isSQLite(src) {
		note, err := sqliteCopy(src, dst)
		if err != nil {
			return err
		}
		if note != "" {
			st.notes = append(st.notes, note)
		}
		st.sqlite++
	} else if err := copyFile(src, dst); err != nil {
		return err
	}
	st.files++
	setAttrs(dst, fi)
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func setAttrs(p string, fi fs.FileInfo) {
	if s, ok := fi.Sys().(*syscall.Stat_t); ok {
		_ = os.Lchown(p, int(s.Uid), int(s.Gid))
	}
	_ = os.Chmod(p, fi.Mode().Perm())
	_ = os.Chtimes(p, fi.ModTime(), fi.ModTime())
}

// copySource: satu jalur → isinya langsung di files/<nama>/; beberapa →
// files/<nama>/<basename>.
func (r *runner) copySource(f FileSource) {
	dst := filepath.Join(r.cfg.Staging(), "files", f.Name)
	var st copyStats
	var err error
	for _, p := range f.Paths {
		target := dst
		if len(f.Paths) > 1 {
			target = filepath.Join(dst, filepath.Base(p))
		} else if fi, e := os.Stat(p); e == nil && !fi.IsDir() {
			target = filepath.Join(dst, filepath.Base(p))
		}
		if err = copyTree(p, target, f.Excludes, &st); err != nil {
			break
		}
	}
	if err != nil {
		msg := err.Error()
		if len(msg) > 200 {
			msg = msg[:200]
		}
		r.logf("GAGAL %s: %s", f.Name, msg)
		r.res.Stacks = append(r.res.Stacks, StackResult{Name: f.Name, Message: msg})
		return
	}
	msg := fmt.Sprintf("%d file", st.files)
	if st.sqlite > 0 {
		msg += fmt.Sprintf(", %d SQLite integrity ok", st.sqlite)
	}
	if len(st.notes) > 0 {
		msg += " (" + st.notes[0] + ")"
	}
	size := dirBytes(dst)
	r.logf("OK %s: %s, %s", f.Name, msg, decBytes(size))
	r.res.Stacks = append(r.res.Stacks, StackResult{Name: f.Name, OK: true, Bytes: size, Message: msg})
}

func dirBytes(p string) int64 {
	var n int64
	_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, e := d.Info(); e == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// writeSums: files.sha256 (format sha256sum, jalur relatif staging).
func writeSums(staging string) error {
	var paths []string
	_ = filepath.WalkDir(filepath.Join(staging, "files"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			rel, _ := filepath.Rel(staging, p)
			paths = append(paths, rel)
		}
		return nil
	})
	sort.Strings(paths)
	var b strings.Builder
	for _, rel := range paths {
		h, err := sumFile(filepath.Join(staging, rel))
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s  %s\n", h, rel)
	}
	return os.WriteFile(filepath.Join(staging, "files.sha256"), []byte(b.String()), 0o600)
}

func sumFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// checkSums: sha256sum -c di Go. Kembali (jumlah, galat pertama).
func checkSums(root string) (int, error) {
	b, err := os.ReadFile(filepath.Join(root, "files.sha256"))
	if err != nil {
		return 0, err
	}
	n, bad := 0, []string{}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		want, rel, ok := strings.Cut(l, "  ")
		if !ok {
			continue
		}
		n++
		got, err := sumFile(filepath.Join(root, rel))
		if err != nil {
			bad = append(bad, rel+": tidak ada")
		} else if got != want {
			bad = append(bad, rel+": isi beda")
		}
	}
	if len(bad) > 0 {
		if len(bad) > 2 {
			bad = append(bad[:2], fmt.Sprintf("+%d lagi", len(bad)-2))
		}
		return n, fmt.Errorf("%s", strings.Join(bad, "; "))
	}
	return n, nil
}
