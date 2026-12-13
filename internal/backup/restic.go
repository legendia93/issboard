package backup

// restic: biner bawaan kalau terpasang, kalau tidak lewat image Docker
// (seperti skrip lama di iss). Lewat Docker staging selalu terlihat sebagai
// /data, jadi snapshot lama dan baru satu kelompok retensi. Rahasia lewat
// --env-file 0600 atau env proses, tidak pernah lewat argumen (terlihat di ps).

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const ResticImage = "restic/restic:0.18.1"

type restic struct {
	cfg    Config
	native string // jalur biner, "" = Docker
}

func newRestic(c Config) restic {
	r := restic{cfg: c}
	// docker: snapshot lama berjalur /data (skrip lama lewat image) tetap
	// satu kelompok retensi. auto: biner bila ada, kalau tidak Docker.
	if c.ResticMode != "docker" {
		if p, err := exec.LookPath("restic"); err == nil {
			r.native = p
		}
	}
	return r
}

// Kind untuk log.
func (r restic) Kind() string {
	if r.native != "" {
		return "restic " + r.native
	}
	return "restic lewat Docker (" + ResticImage + ")"
}

// dataPath: jalur staging seperti yang dilihat restic.
func (r restic) dataPath() string {
	if r.native != "" {
		return r.cfg.Staging()
	}
	return "/data"
}

// restoreDir: jalur folder pulih seperti yang dilihat restic.
func (r restic) restoreDir(host string) string {
	if r.native != "" {
		return host
	}
	return "/restore"
}

func (t Target) env(cache string) []string {
	region := t.Region
	if region == "" {
		region = "auto"
	}
	return []string{
		"RESTIC_REPOSITORY=" + t.Repo,
		"RESTIC_PASSWORD=" + t.Password,
		"AWS_ACCESS_KEY_ID=" + t.KeyID,
		"AWS_SECRET_ACCESS_KEY=" + t.Secret,
		"AWS_DEFAULT_REGION=" + region,
		"RESTIC_CACHE_DIR=" + cache,
		"RESTIC_COMPRESSION=auto",
	}
}

// cmd: perintah restic untuk satu tujuan. restoreHost: folder pulih di host
// (kosong = tidak ada). cleanup wajib dipanggil (menghapus env-file).
func (r restic) cmd(t Target, restoreHost string, args ...string) (*exec.Cmd, func(), error) {
	if r.native != "" {
		c := exec.Command(r.native, args...)
		c.Env = append(os.Environ(), t.env(r.cfg.CacheDir())...)
		return c, func() {}, nil
	}
	if err := os.MkdirAll(r.cfg.RunDir(), 0o700); err != nil {
		return nil, nil, err
	}
	f, err := os.CreateTemp(r.cfg.RunDir(), ".restic-"+t.Name+".*")
	if err != nil {
		return nil, nil, err
	}
	_ = f.Chmod(0o600)
	_, _ = f.WriteString(strings.Join(t.env("/cache"), "\n") + "\n")
	_ = f.Close()
	cleanup := func() { _ = os.Remove(f.Name()) }
	_ = os.MkdirAll(r.cfg.Staging(), 0o700)
	_ = os.MkdirAll(r.cfg.CacheDir(), 0o700)
	a := []string{"run", "--rm", "--hostname", r.cfg.Host, "--env-file", f.Name(),
		"-v", r.cfg.Staging() + ":/data:ro", "-v", r.cfg.CacheDir() + ":/cache"}
	if restoreHost != "" {
		a = append(a, "-v", restoreHost+":/restore")
	}
	if strings.HasPrefix(t.Repo, "/") { // repo lokal (uji)
		_ = os.MkdirAll(t.Repo, 0o700)
		a = append(a, "-v", t.Repo+":"+t.Repo)
	}
	a = append(append(a, ResticImage), args...)
	return exec.Command("docker", a...), cleanup, nil
}

// run: jalankan, kembalikan stdout; galat memuat baris terakhir stderr.
func (r restic) run(t Target, restoreHost string, args ...string) (string, error) {
	c, cleanup, err := r.cmd(t, restoreHost, args...)
	if err != nil {
		return "", err
	}
	defer cleanup()
	var out, errb strings.Builder
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		return out.String(), fmt.Errorf("%s", lastLine(errb.String(), err))
	}
	return out.String(), nil
}

// lastLine: baris terakhir stderr; JSON restic → "message".
func lastLine(s string, err error) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	l := strings.TrimSpace(ls[len(ls)-1])
	if l == "" {
		return err.Error()
	}
	if i := strings.Index(l, `"message":"`); i >= 0 {
		m := l[i+11:]
		if j := strings.Index(m, `"`); j >= 0 {
			l = m[:j]
		}
	}
	if len(l) > 200 {
		l = l[:200]
	}
	return l
}

// absRestore: folder pulih absolut untuk mount Docker.
func absRestore(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

// Init: repo restic di tiap tujuan yang disiapkan (yang sudah ada dibiarkan).
func Init(c Config) error {
	rs := newRestic(c)
	fmt.Println("memakai " + rs.Kind())
	var bad []string
	n := 0
	for _, t := range c.Targets {
		if !t.Ready() {
			fmt.Printf("%s: belum disiapkan — dilewati\n", t.Name)
			continue
		}
		n++
		if _, err := rs.run(t, "", "cat", "config"); err == nil {
			fmt.Printf("%s: repo sudah ada\n", t.Name)
			continue
		}
		if _, err := rs.run(t, "", "init"); err != nil {
			fmt.Printf("%s: init gagal: %v\n", t.Name, err)
			bad = append(bad, t.Name)
			continue
		}
		fmt.Printf("%s: repo dibuat\n", t.Name)
	}
	if n == 0 {
		return fmt.Errorf("belum ada tujuan yang disiapkan")
	}
	if len(bad) > 0 {
		return fmt.Errorf("init gagal: %s", strings.Join(bad, ", "))
	}
	return nil
}
