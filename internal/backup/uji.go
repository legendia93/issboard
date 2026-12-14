package backup

// Uji pulih: snapshot terbaru dipulihkan ke folder sementara. Tiap dump
// Postgres dipulihkan ke container SEMENTARA (image sama dengan produksi,
// --network none, data di tmpfs), lalu jumlah database + jumlah baris SETIAP
// tabel dibandingkan dengan manifest yang dibuat saat backup. Berkas:
// sha256, SQLite: integrity_check. Container & folder sementara dihapus.

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Uji: src = auto | R2 | B2 | GD | lokal. auto: tujuan yang disiapkan
// bergiliran tiap bulan; tidak ada satu pun → salinan lokal.
func Uji(c Config, src string) error {
	unlock, err := lock(c.LockFile(), time.Hour)
	if err != nil {
		return fmt.Errorf("backup lain masih berjalan > 1 jam — uji dibatalkan")
	}
	defer unlock()
	old := syscall.Umask(0o027)
	defer syscall.Umask(old)
	r, done, err := newRunner(c)
	if err != nil {
		return err
	}
	defer done()
	if src == "" || src == "auto" {
		src = ujiAuto(c, time.Now().Month())
	}
	w, err := os.MkdirTemp(c.WorkDir, "uji-pulih.")
	if err != nil {
		return err
	}
	defer os.RemoveAll(w)
	_ = os.Chmod(w, 0o700)
	rest := filepath.Join(w, "r")
	_ = os.MkdirAll(rest, 0o700)
	fmt.Fprintf(r.log, "=== %s uji pulih dari %s ===\n", time.Now().Format("2006-01-02 15:04:05"), src)

	var items []UjiItem
	add := func(name string, ok bool, detail string) {
		if ok {
			r.logf("OK %s: %s", name, detail)
		} else {
			r.logf("GAGAL %s: %s", name, detail)
		}
		items = append(items, UjiItem{name, ok, detail})
	}
	snap, root := "", ""
	if src == "lokal" {
		snap, root, err = r.restoreLocal(rest, add)
	} else {
		snap, root, err = r.restoreRestic(src, rest)
	}
	if err != nil {
		add("restore", false, err.Error())
	}
	if root != "" {
		metas, _ := filepath.Glob(filepath.Join(root, "pg", "*.meta"))
		sort.Strings(metas)
		for _, m := range metas {
			r.pulihPG(m, add)
		}
		if _, err := os.Stat(filepath.Join(root, "files.sha256")); err == nil {
			if n, err := checkSums(root); err != nil {
				add("file", false, err.Error())
			} else {
				add("file", true, fmt.Sprintf("%d file cocok sha256", n))
			}
			r.checkSQLite(root, add)
		}
		if len(items) == 0 {
			add("restore", false, "snapshot tidak memuat dump maupun berkas")
		}
	}
	res := UjiResult{Date: time.Now().Format("2006-01-02"), At: time.Now().Format(time.RFC3339), Source: src, Items: items, OK: len(items) > 0}
	if snap != "" {
		res.Snapshot = &snap
	}
	for _, it := range items {
		res.OK = res.OK && it.OK
	}
	j, _ := json.MarshalIndent(res, "", " ")
	if err := writeAtomic(c.UjiFile(), j, 0o640); err != nil {
		return err
	}
	if err := WriteStatus(c); err != nil {
		r.logf("GAGAL menulis status.json: %v", err)
	}
	if !res.OK {
		return fmt.Errorf("uji pulih dari %s gagal", src)
	}
	fmt.Fprintf(r.log, "=== uji pulih dari %s: %d/%d lolos ===\n", src, len(items), len(items))
	return nil
}

// restoreRestic: snapshot terbaru host ini → rest. Kembali (id, akar isi).
func (r *runner) restoreRestic(src, rest string) (string, string, error) {
	t := r.cfg.TargetNamed(src)
	if t == nil || !t.Ready() {
		return "", "", fmt.Errorf("%s belum disiapkan", src)
	}
	out, err := r.rs.run(*t, "", "snapshots", "--host", r.cfg.Host, "--latest", "1", "--json")
	if err != nil {
		return "", "", fmt.Errorf("%s snapshots: %v", src, err)
	}
	var snaps []struct {
		ShortID string    `json:"short_id"`
		Time    time.Time `json:"time"`
		Paths   []string  `json:"paths"`
	}
	if json.Unmarshal([]byte(out), &snaps) != nil || len(snaps) == 0 {
		return "", "", fmt.Errorf("%s: tidak ada snapshot", src)
	}
	// --latest 1 berlaku per jalur: setelah pindah mode Docker ↔ host ada
	// dua (/data dan staging). Ambil yang terbaru.
	s := snaps[0]
	for _, x := range snaps[1:] {
		if x.Time.After(s.Time) {
			s = x
		}
	}
	if _, err := r.rs.run(*t, absRestore(rest), "restore", s.ShortID, "--target", r.rs.forT(*t).restoreDir(rest), "--quiet"); err != nil {
		return s.ShortID, "", fmt.Errorf("%s restore: %v", src, err)
	}
	root := rest
	if len(s.Paths) == 1 {
		root = filepath.Join(rest, s.Paths[0]) // restic memulihkan dengan jalur aslinya
	}
	r.logf("restore %s snapshot %s: %s", src, s.ShortID, decBytes(dirBytes(root)))
	return s.ShortID, root, nil
}

// restoreLocal: berkas-<tgl>.tar.gz terbaru + dump <stack>-<tgl>.sql.gz.
func (r *runner) restoreLocal(rest string, add func(string, bool, string)) (string, string, error) {
	m, _ := filepath.Glob(filepath.Join(r.cfg.BackupDir(), "berkas-*.tar.gz"))
	if len(m) == 0 {
		return "", "", fmt.Errorf("tidak ada berkas-*.tar.gz")
	}
	sort.Strings(m)
	tgl := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(m[len(m)-1]), "berkas-"), ".tar.gz")
	if err := untar(m[len(m)-1], rest); err != nil {
		return "", "", err
	}
	metas, _ := filepath.Glob(filepath.Join(rest, "pg", "*.meta"))
	for _, meta := range metas {
		app := strings.TrimSuffix(filepath.Base(meta), ".meta")
		gz := filepath.Join(r.cfg.BackupDir(), app+"-"+tgl+".sql.gz")
		if err := copyFile(gz, filepath.Join(rest, "pg", app+".sql.gz")); err != nil {
			add(app, false, "dump "+filepath.Base(gz)+" tidak ada")
			_ = os.Remove(meta)
		}
	}
	return "lokal " + tgl, rest, nil
}

func untar(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		p := filepath.Join(dst, filepath.Clean("/"+h.Name))
		switch h.Typeflag {
		case '5':
			_ = os.MkdirAll(p, 0o700)
		case '0', 0:
			_ = os.MkdirAll(filepath.Dir(p), 0o700)
			o, err := os.OpenFile(p, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(o, tr)
			o.Close()
			if err != nil {
				return err
			}
		case '2':
			_ = os.MkdirAll(filepath.Dir(p), 0o700)
			_ = os.Symlink(h.Linkname, p)
		}
	}
}

func readMeta(p string) map[string]string {
	m := map[string]string{}
	b, _ := os.ReadFile(p)
	for _, l := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			m[k] = v
		}
	}
	return m
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// pulihPG: satu dump ke container sementara, lalu cocokkan.
func (r *runner) pulihPG(metaPath string, add func(string, bool, string)) {
	meta := readMeta(metaPath)
	dir := filepath.Dir(metaPath)
	app := strings.TrimSuffix(filepath.Base(metaPath), ".meta")
	su := meta["superuser"]
	if su == "" {
		su = "postgres"
	}
	image := meta["image"]
	want := meta["databases"]
	dump := filepath.Join(dir, app+".sql")
	if _, err := os.Stat(dump); err != nil {
		dump += ".gz"
		if _, err := os.Stat(dump); err != nil {
			add(app, false, "dump tidak ada di backup")
			return
		}
	}
	if image == "" || !reStackSafe(su) {
		add(app, false, "meta tidak lengkap")
		return
	}
	t0 := time.Now()
	ctr := fmt.Sprintf("uji-pulih-%s-%d", app, os.Getpid())
	defer func() { _, _ = dockerOut("rm", "-fv", ctr) }()
	if _, err := dockerOut("run", "-d", "--name", ctr, "--network", "none", "--tmpfs", "/var/lib/postgresql:rw,size=4g",
		"-e", "POSTGRES_USER="+su, "-e", "POSTGRES_PASSWORD="+randHex(16), "-e", "POSTGRES_DB=postgres", image); err != nil {
		add(app, false, fmt.Sprintf("container %s gagal: %v", image, err))
		return
	}
	// tunggu init selesai (server sementara entrypoint berhenti) lalu server sungguhan siap
	ready := false
	for i := 0; i < 120 && !ready; i++ {
		logs, _ := exec.Command("docker", "logs", ctr).CombinedOutput()
		if strings.Contains(string(logs), "PostgreSQL init process complete") {
			if exec.Command("docker", "exec", ctr, "pg_isready", "-U", su, "-d", "postgres", "-q").Run() == nil {
				ready = true
				break
			}
		}
		time.Sleep(2 * time.Second)
	}
	if !ready {
		add(app, false, "postgres sementara tidak siap")
		return
	}
	errs, err := psqlLoad(ctr, su, dump)
	if err != nil {
		add(app, false, "psql: "+err.Error())
		return
	}
	other := []string{}
	for _, e := range errs {
		if !strings.Contains(e, fmt.Sprintf(`role "%s" already exists`, su)) {
			other = append(other, e)
		}
	}
	got, _ := dockerOut("exec", ctr, "psql", "-U", su, "-d", "postgres", "-Atc", countDBs)
	var why []string
	if want != "" && got != want {
		why = append(why, fmt.Sprintf("database %s, seharusnya %s", got, want))
	}
	nTab, nRow := 0, int64(0)
	if b, err := os.ReadFile(filepath.Join(dir, app+".manifest")); err == nil {
		var bad []string
		nTab, nRow, bad = banding(string(b), ctr, su)
		why = append(why, bad...)
	}
	if len(other) > 0 {
		why = append(why, fmt.Sprintf("%d error psql: %s", len(other), other[0]))
	}
	dur := int(time.Since(t0).Seconds())
	if len(why) > 0 {
		add(app, false, strings.Join(why, "; "))
		return
	}
	if nTab > 0 {
		add(app, true, fmt.Sprintf("%s database · %d tabel · %s baris cocok · %d dtk", got, nTab, ribuan(nRow), dur))
	} else {
		add(app, true, fmt.Sprintf("%s database · %d dtk", got, dur))
	}
}

func reStackSafe(s string) bool { return reName.MatchString(s) }

// psqlLoad: dump (.sql atau .sql.gz) lewat stdin. Kembali baris ERROR:.
func psqlLoad(ctr, su, dump string) ([]string, error) {
	f, err := os.Open(dump)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var in io.Reader = f
	if strings.HasSuffix(dump, ".gz") {
		zr, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		in = zr
	}
	c := exec.Command("docker", "exec", "-i", ctr, "psql", "-U", su, "-d", "postgres", "-q")
	c.Stdin = in
	c.Stdout = io.Discard
	pr, pw := io.Pipe()
	c.Stderr = pw
	var errs []string
	done := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			if strings.Contains(sc.Text(), "ERROR:") {
				errs = append(errs, strings.TrimSpace(sc.Text()))
			}
		}
		_, _ = io.Copy(io.Discard, pr)
		close(done)
	}()
	err = c.Run()
	pw.Close()
	<-done
	if err != nil && len(errs) == 0 {
		return nil, err
	}
	return errs, nil
}

// banding: jumlah baris per tabel di DB hasil pulih vs manifest.
func banding(man, ctr, su string) (int, int64, []string) {
	want := map[string]map[string]int64{}
	var dbs []string
	for _, l := range strings.Split(strings.TrimSpace(man), "\n") {
		p := strings.Split(l, "\t")
		if len(p) != 3 {
			continue
		}
		n, _ := strconv.ParseInt(p[2], 10, 64)
		if want[p[0]] == nil {
			want[p[0]] = map[string]int64{}
			dbs = append(dbs, p[0])
		}
		want[p[0]][p[1]] = n
	}
	nTab := 0
	var total int64
	var bad []string
	for _, db := range dbs {
		tables := want[db]
		var names []string
		for t := range tables {
			names = append(names, t)
		}
		sort.Strings(names)
		var q []string
		for _, t := range names {
			q = append(q, fmt.Sprintf("select $q$%s$q$, count(*) from %s", t, t))
			nTab++
			total += tables[t]
		}
		c := exec.Command("docker", "exec", "-i", ctr, "psql", "-U", su, "-d", db, "-AtF", "\t", "-v", "ON_ERROR_STOP=1")
		c.Stdin = strings.NewReader(strings.Join(q, "\nunion all\n") + ";\n")
		var out, errb strings.Builder
		c.Stdout, c.Stderr = &out, &errb
		if err := c.Run(); err != nil {
			bad = append(bad, fmt.Sprintf("%s: %s", db, lastLine(errb.String(), err)))
			continue
		}
		got := map[string]string{}
		for _, l := range strings.Split(out.String(), "\n") {
			if k, v, ok := strings.Cut(l, "\t"); ok {
				got[k] = v
			}
		}
		var diff []string
		for _, t := range names {
			if strconv.FormatInt(tables[t], 10) != got[t] {
				diff = append(diff, fmt.Sprintf("%s %d→%s", t, tables[t], got[t]))
			}
		}
		if len(diff) > 0 {
			if len(diff) > 3 {
				diff = diff[:3]
			}
			bad = append(bad, fmt.Sprintf("%s: tabel beda (%s)", db, strings.Join(diff, "; ")))
		}
	}
	if len(bad) > 2 {
		bad = append(bad[:2], fmt.Sprintf("+%d DB lagi", len(bad)-2))
	}
	return nTab, total, bad
}

// checkSQLite: integrity_check tiap SQLite di files/.
func (r *runner) checkSQLite(root string, add func(string, bool, string)) {
	py := python()
	if py == "" {
		return
	}
	_ = filepath.WalkDir(filepath.Join(root, "files"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !isSQLite(p) {
			return nil
		}
		rel, _ := filepath.Rel(filepath.Join(root, "files"), p)
		out, _ := exec.Command(py, "-I", "-c", sqliteCheckPy, p).CombinedOutput()
		res := strings.TrimSpace(string(out))
		add(rel, res == "ok", "integrity_check "+res)
		return nil
	})
}

func ribuan(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

// ujiAuto: tujuan siap bergiliran per bulan (R2 bulan ganjil, B2 bulan
// genap bila hanya keduanya — sama seperti sebelum GD ada).
func ujiAuto(c Config, m time.Month) string {
	var ready []string
	for _, n := range TargetNames {
		if t := c.TargetNamed(n); t != nil && t.Ready() {
			ready = append(ready, n)
		}
	}
	if len(ready) == 0 {
		return "lokal"
	}
	return ready[(int(m)+len(ready)-1)%len(ready)]
}
