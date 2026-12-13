package backup

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseEnv(t *testing.T) {
	src := `# komentar
R2_REPOSITORY='s3:https://x.r2.cloudflarestorage.com/b'
R2_PASSWORD='it'\''s'
HC_URL='https://hc-ping.com/abc'
WORK_DIR='/tank/db'
PG_STACKS=(
  "aksflow:aksflow-db:aksflow_user"
  "immich:immich_postgres:auto"
)
FILES=(
  "mikhmon|/srv/m/config-v3 /srv/m/data-v3|"
  "panoto|/srv/p/storage|*/customers platform/backup"
)
`
	kv, st, fs := ParseEnv(src)
	if kv["R2_PASSWORD"] != "it's" || kv["WORK_DIR"] != "/tank/db" {
		t.Fatalf("kv %v", kv)
	}
	if len(st) != 2 || st[1].User != "auto" {
		t.Fatalf("stacks %v", st)
	}
	if len(fs) != 2 || len(fs[0].Paths) != 2 || len(fs[0].Excludes) != 0 || fs[1].Excludes[1] != "platform/backup" {
		t.Fatalf("files %+v", fs)
	}
	for _, f := range fs {
		if err := ValidFileSource(f); err != nil {
			t.Fatal(err)
		}
		if l := FileLine(f); !strings.Contains(l, f.Name+"|") {
			t.Fatal(l)
		}
	}
	for _, bad := range []FileSource{
		{Name: "x", Paths: []string{"/"}},
		{Name: "x", Paths: []string{"/proc/1"}},
		{Name: "x", Paths: []string{"/a/../etc"}},
		{Name: "x", Paths: []string{"rel"}},
		{Name: "x y", Paths: []string{"/a"}},
		{Name: "x", Paths: []string{"/a"}, Excludes: []string{"../b"}},
	} {
		if ValidFileSource(bad) == nil {
			t.Errorf("harus ditolak: %+v", bad)
		}
	}
}

func TestManifest(t *testing.T) {
	dump := `CREATE DATABASE a WITH TEMPLATE = template0;
CREATE DATABASE "B" WITH TEMPLATE = template0;
\connect a
COPY public.users (id, name) FROM stdin;
1	x
2	y
\.
COPY public."Order" (id) FROM stdin;
\.
\connect -reuse-previous=on "dbname='B'"
COPY public.t (id) FROM stdin;
1
\.
`
	man, n, rows, err := manifestFrom(strings.NewReader(dump))
	if err != nil || n != 2 || rows != 3 {
		t.Fatalf("n=%d rows=%d err=%v", n, rows, err)
	}
	want := "a\tpublic.users\t2\na\tpublic.\"Order\"\t0\nB\tpublic.t\t1\n"
	if man != want {
		t.Fatalf("manifest\n%q\nwant\n%q", man, want)
	}
}

func TestExcluded(t *testing.T) {
	ex := []string{"*/customers", "platform/backup", "*.tmp"}
	cases := map[string]bool{
		"t1/customers":            true,
		"t1/customers/a.jpg":      false, // folder sudah dilewati di WalkDir
		"t1/sub/customers":        false,
		"platform/backup":         true,
		"platform/logo.png":       false,
		"a/b/c.tmp":               true,
		"customers":               false,
		"t1/customers-lama/x.jpg": false,
	}
	for p, want := range cases {
		if got := excluded(p, ex); got != want {
			t.Errorf("%s: %v, mau %v", p, got, want)
		}
	}
}

func TestCopyAndSums(t *testing.T) {
	src := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "t1", "customers"), 0o755))
	must(os.WriteFile(filepath.Join(src, "t1", "customers", "ktp.jpg"), []byte("x"), 0o644))
	must(os.WriteFile(filepath.Join(src, "t1", "logo.png"), []byte("logo"), 0o640))
	must(os.WriteFile(filepath.Join(src, "conf.json"), []byte("{}"), 0o600))
	must(os.Symlink("conf.json", filepath.Join(src, "link")))
	hasPy := python() != ""
	if hasPy {
		must(exec.Command("python3", "-I", "-c", `import sqlite3,sys
c=sqlite3.connect(sys.argv[1]); c.execute("pragma journal_mode=wal"); c.execute("create table t(x)"); c.execute("insert into t values (1)"); c.commit()`,
			filepath.Join(src, "app.db")).Run())
	}
	stage := t.TempDir()
	r := &runner{cfg: Config{WorkDir: stage}, log: os.Stdout}
	r.cfg.WorkDir = stage
	must(os.MkdirAll(filepath.Join(stage, "staging", "files"), 0o700))
	r.copySource(FileSource{Name: "app", Paths: []string{src}, Excludes: []string{"*/customers"}})
	if len(r.res.Stacks) != 1 || !r.res.Stacks[0].OK {
		t.Fatalf("%+v", r.res.Stacks)
	}
	dst := filepath.Join(stage, "staging", "files", "app")
	if _, err := os.Stat(filepath.Join(dst, "t1", "customers")); !os.IsNotExist(err) {
		t.Fatal("customers ikut tersalin")
	}
	if st, err := os.Stat(filepath.Join(dst, "conf.json")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("mode conf.json: %v %v", st, err)
	}
	if l, err := os.Readlink(filepath.Join(dst, "link")); err != nil || l != "conf.json" {
		t.Fatal("symlink hilang")
	}
	if hasPy {
		if _, err := os.Stat(filepath.Join(dst, "app.db-wal")); !os.IsNotExist(err) {
			t.Fatal("-wal ikut tersalin")
		}
		if !strings.Contains(r.res.Stacks[0].Message, "SQLite") {
			t.Fatal(r.res.Stacks[0].Message)
		}
	}
	st := filepath.Join(stage, "staging")
	must(writeSums(st))
	if n, err := checkSums(st); err != nil || n < 3 {
		t.Fatalf("checkSums %d %v", n, err)
	}
	must(os.WriteFile(filepath.Join(dst, "t1", "logo.png"), []byte("ubah"), 0o640))
	if _, err := checkSums(st); err == nil || !strings.Contains(err.Error(), "logo.png") {
		t.Fatalf("perubahan tidak ketahuan: %v", err)
	}
	r.today = "2026-12-13"
	must(os.MkdirAll(r.cfg.BackupDir(), 0o700))
	must(r.localArchive())
	out := t.TempDir()
	must(untar(filepath.Join(r.cfg.BackupDir(), "berkas-2026-12-13.tar.gz"), out))
	if _, err := os.Stat(filepath.Join(out, "files", "app", "t1", "logo.png")); err != nil {
		t.Fatal(err)
	}
}

func TestStatus(t *testing.T) {
	d := t.TempDir()
	c := Config{WorkDir: d, StatusFile: filepath.Join(d, "status.json"), Host: "h",
		Targets: []Target{{Name: "R2", QuotaByte: 10e9}, {Name: "B2", QuotaByte: 10e9}}}
	r := &runner{cfg: c, log: os.Stdout}
	sz := int64(123)
	for _, day := range []string{"2026-12-11", "2026-12-12", "2026-12-12"} {
		r.res = RunResult{Date: day, OK: true, Stacks: []StackResult{{Name: "a", OK: true, Bytes: 5}},
			Targets: []TargetResult{{Name: "R2", State: "ok", RepoBytes: &sz}, {Name: "B2", State: "off"}}}
		if err := r.saveRun(); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(loadRuns(c.Riwayat())); n != 2 {
		t.Fatalf("riwayat %d baris, mau 2 (hari sama menimpa)", n)
	}
	b, _ := os.ReadFile(c.StatusFile)
	var s struct {
		LastRun RunResult `json:"lastRun"`
		History []struct {
			Date    string            `json:"date"`
			Targets map[string]string `json:"targets"`
		} `json:"history"`
		Repos []struct {
			Name  string `json:"name"`
			Bytes *int64 `json:"bytes"`
		} `json:"repos"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if s.LastRun.Date != "2026-12-12" || s.History[0].Date != "2026-12-12" || s.History[0].Targets["B2"] != "off" {
		t.Fatalf("%s", b)
	}
	if s.Repos[0].Name != "R2" || s.Repos[0].Bytes == nil || *s.Repos[0].Bytes != 123 || s.Repos[1].Bytes != nil {
		t.Fatalf("repos %s", b)
	}
	if st, _ := os.Stat(c.StatusFile); st.Mode().Perm() != 0o644 {
		t.Fatal("status.json harus 0644")
	}
}

// TestE2E: backup → restic (Docker, repo lokal) → uji pulih, terhadap
// container Postgres sungguhan. BACKUP_E2E=<nama container> go test -run E2E
func TestE2E(t *testing.T) {
	ctr := os.Getenv("BACKUP_E2E")
	if ctr == "" {
		t.Skip("BACKUP_E2E=<container postgres> untuk menjalankan")
	}
	retryWait = 0
	d := t.TempDir()
	t.Cleanup(func() { // berkas milik root dari container restic
		_ = exec.Command("docker", "run", "--rm", "--entrypoint", "rm", "-v", d+":/x", ResticImage, "-rf", "/x/repo", "/x/w").Run()
	})
	src := filepath.Join(d, "src")
	_ = os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "sub", "a.txt"), []byte("halo"), 0o644)
	_ = exec.Command("python3", "-I", "-c", `import sqlite3,sys
c=sqlite3.connect(sys.argv[1]); c.execute("create table t(x)"); c.commit()`, filepath.Join(src, "x.db")).Run()
	c := Config{WorkDir: filepath.Join(d, "w"), Host: "uji-e2e", KeepDays: 7, ResticMode: "docker",
		Stacks: []PGStack{{"pg", ctr, "auto"}},
		Files:  []FileSource{{Name: "berkas", Paths: []string{src}}},
		Targets: []Target{{Name: "R2", Repo: filepath.Join(d, "repo"), Password: "rahasia-uji-123", QuotaByte: 10e9},
			{Name: "B2", QuotaByte: 10e9}}}
	c.StatusFile = c.WorkDir + "/status.json"
	if err := Init(c); err != nil {
		t.Fatal(err)
	}
	if err := Run(c); err != nil {
		b, _ := os.ReadFile(c.LogFile())
		t.Fatalf("%v\n%s", err, b)
	}
	if err := Uji(c, "R2"); err != nil {
		b, _ := os.ReadFile(c.UjiFile())
		t.Fatalf("%v\n%s", err, b)
	}
	if err := Uji(c, "lokal"); err != nil {
		b, _ := os.ReadFile(c.UjiFile())
		t.Fatalf("%v\n%s", err, b)
	}
	b, _ := os.ReadFile(c.StatusFile)
	t.Logf("%s", b)
}
