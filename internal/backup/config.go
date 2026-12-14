// Package backup: mesin backup issboard — Postgres (pg_dumpall), folder &
// berkas (SQLite disalin lewat API backup-nya), ke R2/B2 dengan restic, plus
// uji pulih. Dijalankan sebagai job root (`issboard-helper job backup-run`,
// issboard-backup.timer); hasilnya status.json yang dibaca issboard, dan
// issboard-agent yang mengabari.
//
// Asalnya skrip backup iss di repo Panoto (plan 51), dipindah ke sini supaya
// app tidak mengurus backup server. Bentuk staging (pg/<nama>.sql + .manifest
// + .meta, files/<nama>/…, files.sha256), restic (--host, --tag malam, path
// /data lewat image Docker) dan riwayat/status sengaja SAMA, supaya snapshot
// dan riwayat lama tetap menyambung.
package backup

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Target: satu tujuan restic.
type Target struct {
	Name      string // R2 | B2 | GD
	Repo      string
	KeyID     string
	Secret    string
	Region    string
	Password  string
	QuotaByte int64
	LimitPct  int // batas pakai dari kuota; di atasnya retensi diperketat
	// Rclone: rclone.conf untuk repo "rclone:…" (Google Drive). Repo seperti
	// itu selalu lewat restic di host: image restic tidak memuat rclone.
	Rclone string
	// QuotaAuto: GD tanpa GD_QUOTA_GB — kuota = ruang Drive yang bisa
	// dipakai backup (total − terpakai lain), dibaca tiap malam.
	QuotaAuto bool
}

// TargetNames: urutan tetap tujuan (status, uji pulih, form).
var TargetNames = []string{"R2", "B2", "GD"}

// RcloneConf: rclone.conf milik issboard (root 0600), satu remote.
const (
	RcloneConf   = "/etc/issboard/rclone.conf"
	RcloneRemote = "issboard-gd"
)

func (t Target) Ready() bool { return t.Repo != "" && t.Password != "" }

// LimitByte: batas pakai repo (0 = tanpa batas).
func (t Target) LimitByte() int64 {
	if t.QuotaByte <= 0 || t.LimitPct <= 0 {
		return 0
	}
	return t.QuotaByte / 100 * int64(t.LimitPct)
}

// PGStack: nama:container:superuser ("auto" = POSTGRES_USER container).
type PGStack struct{ Name, Container, User string }

// FileSource: satu sumber berkas. Satu jalur folder → isinya langsung di
// files/<nama>/; beberapa jalur (atau satu berkas) → files/<nama>/<basename>.
// Exclude: pola relatif terhadap akar jalur (filepath.Match per segmen),
// mis. "*/customers" atau "platform/backup".
type FileSource struct {
	Name     string
	Paths    []string
	Excludes []string
}

// DefaultLimitPct: repo dijaga di bawah 75% kuota (QUOTA_LIMIT_PCT, 50–95).
const DefaultLimitPct = 75

type Config struct {
	Targets    []Target
	HCURL      string
	WorkDir    string
	StatusFile string
	Host       string // --host restic; bawaan hostname
	Stacks     []PGStack
	Files      []FileSource
	KeepDays   int    // salinan lokal
	ResticMode string // auto | docker | native
}

// Jalur kerja di bawah WorkDir — sama dengan skrip lama.
func (c Config) BackupDir() string { return c.WorkDir + "/backup" }
func (c Config) Staging() string   { return c.WorkDir + "/staging" }
func (c Config) RunDir() string    { return c.WorkDir + "/run" }
func (c Config) CacheDir() string  { return c.WorkDir + "/restic-cache" }
func (c Config) Riwayat() string   { return c.WorkDir + "/backup-riwayat.jsonl" }
func (c Config) UjiFile() string   { return c.WorkDir + "/backup-uji-pulih.json" }
func (c Config) LockFile() string  { return c.WorkDir + "/.backup.lock" }
func (c Config) LogFile() string   { return c.WorkDir + "/backup.log" }
func (c Config) TargetNamed(n string) *Target {
	for i := range c.Targets {
		if c.Targets[i].Name == n {
			return &c.Targets[i]
		}
	}
	return nil
}

var (
	reName   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	reAbs    = regexp.MustCompile(`^/[A-Za-z0-9._/@+-]{1,250}$`)
	reExcl   = regexp.MustCompile(`^[A-Za-z0-9._*?/@+-]{1,120}$`)
	reStack  = regexp.MustCompile(`^\s*"([^":\s]+):([^":\s]+):([^":\s]+)"`)
	reFileLn = regexp.MustCompile(`^\s*"([^"|]+)\|([^"|]*)\|([^"|]*)"`)
)

// ValidFileSource: nama, jalur absolut yang rapi (bukan / dan bukan sistem
// berkas semu), pola exclude tanpa "..".
func ValidFileSource(f FileSource) error {
	if !reName.MatchString(f.Name) {
		return fmt.Errorf("nama sumber %q tidak sah", f.Name)
	}
	if len(f.Paths) == 0 || len(f.Paths) > 20 {
		return fmt.Errorf("%s: 1–20 jalur", f.Name)
	}
	for _, p := range f.Paths {
		if !reAbs.MatchString(p) || strings.Contains(p, "..") || p == "/" || strings.TrimRight(p, "/") != p {
			return fmt.Errorf("%s: jalur %q tidak sah", f.Name, p)
		}
		for _, bad := range []string{"/proc", "/sys", "/dev", "/run"} {
			if p == bad || strings.HasPrefix(p, bad+"/") {
				return fmt.Errorf("%s: %s bukan data", f.Name, bad)
			}
		}
	}
	for _, x := range f.Excludes {
		if !reExcl.MatchString(x) || strings.Contains(x, "..") || strings.HasPrefix(x, "/") {
			return fmt.Errorf("%s: pola %q tidak sah", f.Name, x)
		}
	}
	return nil
}

// FileLine: bentuk satu baris FILES=( … ) di backup.env.
func FileLine(f FileSource) string {
	return fmt.Sprintf("  \"%s|%s|%s\"", f.Name, strings.Join(f.Paths, " "), strings.Join(f.Excludes, " "))
}

// ParseEnv: backup.env yang ditulis issboard — KUNCI='nilai' per baris,
// blok PG_STACKS=( … ) dan FILES=( … ). Tidak pernah dieksekusi.
func ParseEnv(src string) (map[string]string, []PGStack, []FileSource) {
	kv := map[string]string{}
	var stacks []PGStack
	var files []FileSource
	block := ""
	for _, l := range strings.Split(src, "\n") {
		t := strings.TrimSpace(l)
		if block != "" {
			switch {
			case t == ")":
				block = ""
			case block == "PG":
				if m := reStack.FindStringSubmatch(l); m != nil {
					stacks = append(stacks, PGStack{m[1], m[2], m[3]})
				}
			case block == "FILES":
				if m := reFileLn.FindStringSubmatch(l); m != nil {
					files = append(files, FileSource{Name: m[1], Paths: strings.Fields(m[2]), Excludes: strings.Fields(m[3])})
				}
			}
			continue
		}
		switch t {
		case "PG_STACKS=(":
			block = "PG"
			continue
		case "FILES=(":
			block = "FILES"
			continue
		}
		k, v, ok := strings.Cut(t, "=")
		if !ok || strings.HasPrefix(t, "#") {
			continue
		}
		if len(v) >= 2 && v[0] == '\'' && v[len(v)-1] == '\'' {
			v = strings.ReplaceAll(v[1:len(v)-1], `'\''`, "'")
		}
		kv[k] = v
	}
	return kv, stacks, files
}

// Load membaca backup.env.
func Load(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	kv, stacks, files := ParseEnv(string(b))
	c := Config{HCURL: kv["HC_URL"], WorkDir: kv["WORK_DIR"], StatusFile: kv["STATUS_JSON"], Host: kv["BACKUP_HOST"],
		Stacks: stacks, KeepDays: 7, ResticMode: kv["RESTIC_MODE"]}
	if c.ResticMode != "docker" && c.ResticMode != "native" {
		c.ResticMode = "auto"
	}
	if c.WorkDir == "" {
		c.WorkDir = "/var/lib/backup-pg"
	}
	if c.StatusFile == "" {
		c.StatusFile = c.WorkDir + "/status.json"
	}
	if c.Host == "" {
		c.Host, _ = os.Hostname()
	}
	if n, err := strconv.Atoi(kv["KEEP_LOCAL_DAYS"]); err == nil && n > 0 && n <= 60 {
		c.KeepDays = n
	}
	for _, f := range files {
		if err := ValidFileSource(f); err != nil {
			return c, err
		}
		c.Files = append(c.Files, f)
	}
	limit := DefaultLimitPct
	if n, err := strconv.Atoi(kv["QUOTA_LIMIT_PCT"]); err == nil && n >= 50 && n <= 95 {
		limit = n
	}
	for _, n := range TargetNames {
		t := Target{Name: n, Repo: kv[n+"_REPOSITORY"], KeyID: kv[n+"_ACCESS_KEY_ID"], Secret: kv[n+"_SECRET_ACCESS_KEY"],
			Region: kv[n+"_REGION"], Password: kv[n+"_PASSWORD"], QuotaByte: 10e9, LimitPct: limit}
		if n == "GD" {
			t.QuotaByte = 15e9 // Drive gratis; dipakai bersama Gmail & Foto
		}
		if strings.HasPrefix(t.Repo, "rclone:") {
			t.Rclone = RcloneConf
			if p := kv["RCLONE_CONFIG"]; p != "" {
				t.Rclone = p
			}
		}
		if gb, err := strconv.ParseFloat(kv[n+"_QUOTA_GB"], 64); err == nil && gb > 0 {
			t.QuotaByte = int64(gb * 1e9)
		} else if n == "GD" {
			t.QuotaAuto = true
		}
		c.Targets = append(c.Targets, t)
	}
	return c, nil
}
