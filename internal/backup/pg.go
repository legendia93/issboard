package backup

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const countDBs = "select count(*) from pg_database where not datistemplate and datname <> 'postgres'"

// retryWait: jeda antar percobaan pg_dumpall (variabel supaya tes cepat).
var retryWait = 5 * time.Minute

func dockerOut(args ...string) (string, error) {
	var out, errb strings.Builder
	c := exec.Command("docker", args...)
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("%s", lastLine(errb.String(), err))
	}
	return strings.TrimSpace(out.String()), nil
}

// superuser: "auto" = POSTGRES_USER container, bawaan postgres.
func superuser(s PGStack) string {
	if s.User != "auto" {
		return s.User
	}
	if u, err := dockerOut("exec", s.Container, "printenv", "POSTGRES_USER"); err == nil && u != "" {
		return u
	}
	return "postgres"
}

// dumpPG: pg_dumpall satu cluster ke staging/pg/<nama>.sql + .manifest +
// .meta, salinan gzip ke backup/. pg_dumpall, BUKAN pg_dump: app
// multi-tenant diam-diam kehilangan database tenant-nya. Dump utuh bila
// jumlah CREATE DATABASE sama dengan isi cluster saat itu.
func (r *runner) dumpPG(s PGStack) {
	user := superuser(s)
	pgDir := filepath.Join(r.cfg.Staging(), "pg")
	raw := filepath.Join(pgDir, s.Name+".sql")
	gz := filepath.Join(r.cfg.BackupDir(), s.Name+"-"+r.today+".sql.gz")
	fail := func(dbs int, msg string) {
		r.logf("GAGAL %s: %s", s.Name, msg)
		r.res.Stacks = append(r.res.Stacks, StackResult{Name: s.Name, DBs: dbs, Message: msg})
	}
	wantS, err := dockerOut("exec", s.Container, "psql", "-U", user, "-d", "postgres", "-Atc", countDBs)
	want, err2 := strconv.Atoi(wantS)
	if err != nil || err2 != nil {
		fail(0, "tidak bisa membaca jumlah database")
		return
	}
	ok := false
	for try := 1; try <= 3; try++ {
		if err := dumpTo(s.Container, user, raw+".part"); err == nil {
			ok = true
			break
		} else {
			r.logf("dump %s gagal (percobaan %d/3): %v", s.Name, try, err)
		}
		_ = os.Remove(raw + ".part")
		if try < 3 {
			time.Sleep(retryWait)
		}
	}
	if !ok {
		fail(0, "pg_dumpall gagal 3x")
		return
	}
	man, n, rows, err := manifest(raw + ".part")
	if err != nil {
		fail(0, "dump tidak terbaca: "+err.Error())
		return
	}
	if n != want {
		_ = gzipFile(raw+".part", gz+".RUSAK")
		_ = os.Remove(raw + ".part")
		fail(n, fmt.Sprintf("%d CREATE DATABASE, cluster punya %d", n, want))
		return
	}
	if err := os.Rename(raw+".part", raw); err != nil {
		fail(n, err.Error())
		return
	}
	if err := gzipFile(raw, gz); err != nil {
		fail(n, "gzip: "+err.Error())
		return
	}
	_ = os.WriteFile(filepath.Join(pgDir, s.Name+".manifest"), []byte(man), 0o600)
	image, _ := dockerOut("inspect", "-f", "{{.Config.Image}}", s.Container)
	meta := fmt.Sprintf("stack=%s\ncontainer=%s\nimage=%s\nsuperuser=%s\ndatabases=%d\ndumped=%s\n",
		s.Name, s.Container, image, user, n, time.Now().Format(time.RFC3339))
	_ = os.WriteFile(filepath.Join(pgDir, s.Name+".meta"), []byte(meta), 0o600)

	last := filepath.Join(r.cfg.BackupDir(), ".jumlah-"+s.Name)
	if b, err := os.ReadFile(last); err == nil {
		if prev := strings.TrimSpace(string(b)); prev != "" && prev != strconv.Itoa(n) {
			r.logf("INFO %s: jumlah database berubah %s → %d", s.Name, prev, n)
			r.res.Info = append(r.res.Info, fmt.Sprintf("%s: jumlah database %s → %d", s.Name, prev, n))
		}
	}
	_ = os.WriteFile(last, []byte(strconv.Itoa(n)+"\n"), 0o640)
	var size int64
	if st, err := os.Stat(gz); err == nil {
		size = st.Size()
	}
	r.logf("OK %s: %d database, %s gzip, %d baris", s.Name, n, decBytes(size), rows)
	r.res.Stacks = append(r.res.Stacks, StackResult{Name: s.Name, OK: true, DBs: n, Bytes: size, Rows: rows})
}

func dumpTo(ctr, user, path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	var errb strings.Builder
	c := exec.Command("docker", "exec", ctr, "pg_dumpall", "-U", user)
	c.Stdout, c.Stderr = f, &errb
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s", lastLine(errb.String(), err))
	}
	return f.Sync()
}

// manifest: jumlah baris per tabel dari blok COPY dump itu sendiri
// (db \t tabel \t baris), jumlah CREATE DATABASE, dan total baris.
func manifest(path string) (string, int, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, 0, err
	}
	defer f.Close()
	return manifestFrom(f)
}

func manifestFrom(rd io.Reader) (string, int, int64, error) {
	br := bufio.NewReaderSize(rd, 1<<20)
	var out strings.Builder
	db, table := "", ""
	var rows, total int64
	inCopy := false
	creates := 0
	for {
		line, err := br.ReadString('\n')
		if line != "" {
			switch {
			case inCopy:
				if line == "\\.\n" {
					fmt.Fprintf(&out, "%s\t%s\t%d\n", db, table, rows)
					total += rows
					inCopy = false
				} else {
					rows++
				}
			case strings.HasPrefix(line, "CREATE DATABASE"):
				creates++
			case strings.HasPrefix(line, "\\connect "):
				db = strings.Trim(strings.TrimSpace(strings.SplitN(line, " ", 2)[1]), `"`)
				// pg_dumpall baru: \connect -reuse-previous=on "dbname='x'"
				if i := strings.Index(db, "dbname='"); i >= 0 {
					db = strings.TrimSuffix(db[i+8:], "'")
				}
			case strings.HasPrefix(line, "COPY ") && strings.HasSuffix(strings.TrimRight(line, "\n"), "FROM stdin;"):
				t := strings.TrimSuffix(strings.TrimRight(line, "\n")[5:], " FROM stdin;")
				table, _, _ = strings.Cut(t, " (")
				rows, inCopy = 0, true
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", 0, 0, err
		}
	}
	return out.String(), creates, total, nil
}

func gzipFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(out)
	if _, err := io.Copy(zw, in); err != nil {
		out.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(dst+".part", dst)
}
