package ops

// Backup database dari halaman kelola: kunci R2/B2 dan daftar container
// ditulis ke /etc/issboard/backup.env (root 0600), skrip bawaan paket
// (backup-pg-restic.sh) dijalankan sebagai job atau lewat timer
// issboard-backup.timer, dan /etc/issboard/db.env diarahkan ke status.json-nya.
//
// 🔴 Berkas backup.env di-SOURCE oleh bash. Karena itu tiap nilai dicocokkan
// dengan himpunan karakter sempit, dan satu-satunya nilai bebas (kata sandi
// enkripsi) ditulis dalam kutip tunggal dengan ' di-escape — tanpa baris baru
// dan tanpa karakter kendali. Rahasia tidak pernah dikembalikan ke issboard:
// backup.get hanya memberi tahu "sudah diisi".

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	BackupEnvFile    = "/etc/issboard/backup.env"
	DBEnvFile        = "/etc/issboard/db.env"
	BackupWorkDir    = "/var/lib/backup-pg"
	BackupStatusFile = BackupWorkDir + "/status.json"
	BackupTimer      = "issboard-backup.timer"
	BackupUjiTimer   = "issboard-backup-uji.timer"
)

// backupScripts: paket .deb memasang di /usr/share, install.sh di /usr/local/share.
var backupScripts = []string{"/usr/share/issboard/backup-pg-restic.sh", "/usr/local/share/issboard/backup-pg-restic.sh"}

func backupScript() string {
	for _, p := range backupScripts {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// BackupTarget: satu tujuan. R2: Account = account ID (32 hex). B2: Account =
// region endpoint (us-west-004). KeyID/Secret kosong = pakai yang tersimpan.
type BackupTarget struct {
	Account string `json:"account"`
	Bucket  string `json:"bucket"`
	KeyID   string `json:"key_id,omitempty"`
	Secret  string `json:"secret,omitempty"`
}

type BackupStack struct {
	Name      string `json:"name"`
	Container string `json:"container"`
	// User: superuser Postgres; "auto" = POSTGRES_USER container itu.
	User string `json:"user"`
}

// BackupConfig: isi form. Tujuan nil = tidak dipakai (dihapus dari berkas).
type BackupConfig struct {
	R2       *BackupTarget `json:"r2,omitempty"`
	B2       *BackupTarget `json:"b2,omitempty"`
	Password string        `json:"password,omitempty"`
	Stacks   []BackupStack `json:"stacks"`
	// DB env untuk mode "skrip sendiri" (backup.dbenv).
	StatusPath string `json:"status_path,omitempty"`
	LibPath    string `json:"lib_path,omitempty"`
}

type BackupTargetView struct {
	Account   string `json:"account"`
	Bucket    string `json:"bucket"`
	KeyHint   string `json:"key_hint"`
	SecretSet bool   `json:"secret_set"`
}

// BackupView: keadaan untuk halaman — tanpa satu pun rahasia.
type BackupView struct {
	Configured  bool              `json:"configured"`
	R2          *BackupTargetView `json:"r2,omitempty"`
	B2          *BackupTargetView `json:"b2,omitempty"`
	PasswordSet bool              `json:"password_set"`
	Stacks      []BackupStack     `json:"stacks"`
	Timer       bool              `json:"timer"`
	Script      string            `json:"script"`
	Restic      bool              `json:"restic"`
	StatusPath  string            `json:"status_path"`
	LibPath     string            `json:"lib_path"`
	// Mode: off | bawaan (db.env menunjuk skrip bawaan) | sendiri.
	Mode string `json:"mode"`
}

var (
	reR2Account = regexp.MustCompile(`^[0-9a-f]{32}$`)
	reB2Region  = regexp.MustCompile(`^[a-z]{2}-[a-z]+-[0-9]{3}$`)
	reBucket    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{1,61}[A-Za-z0-9]$`)
	reKeyID     = regexp.MustCompile(`^[A-Za-z0-9]{10,128}$`)
	reSecret    = regexp.MustCompile(`^[A-Za-z0-9+/=_-]{20,256}$`)
	reStackPart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	reAbsPath   = regexp.MustCompile(`^/[A-Za-z0-9._/-]{1,250}$`)
	reR2Repo    = regexp.MustCompile(`^s3:https://([0-9a-f]{32})\.r2\.cloudflarestorage\.com/([A-Za-z0-9-]+)$`)
	reB2Repo    = regexp.MustCompile(`^s3:https://s3\.([a-z]{2}-[a-z]+-[0-9]{3})\.backblazeb2\.com/([A-Za-z0-9-]+)$`)
)

func r2Repo(t BackupTarget) string {
	return "s3:https://" + t.Account + ".r2.cloudflarestorage.com/" + t.Bucket
}
func b2Repo(t BackupTarget) string {
	return "s3:https://s3." + t.Account + ".backblazeb2.com/" + t.Bucket
}

// shQuote: kutip tunggal bash. Nilai sudah dipastikan tanpa baris baru.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// parseBackupEnv membaca berkas yang ditulis writeBackupEnv sendiri:
// KUNCI='nilai' per baris, dan blok PG_STACKS=( ... ).
func parseBackupEnv(src string) (map[string]string, []BackupStack) {
	kv := map[string]string{}
	var stacks []BackupStack
	in := false
	reStack := regexp.MustCompile(`^\s*"([^":\s]+):([^":\s]+):([^":\s]+)"`)
	for _, l := range strings.Split(src, "\n") {
		t := strings.TrimSpace(l)
		if in {
			if t == ")" {
				in = false
			} else if m := reStack.FindStringSubmatch(l); m != nil {
				stacks = append(stacks, BackupStack{m[1], m[2], m[3]})
			}
			continue
		}
		if t == "PG_STACKS=(" {
			in = true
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
	return kv, stacks
}

func validBackupPassword(p string) error {
	if len(p) < 12 || len(p) > 256 {
		return fmt.Errorf("kata sandi enkripsi 12–256 karakter")
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("kata sandi enkripsi memuat karakter kendali")
		}
	}
	return nil
}

// mergeTarget: isian form + nilai lama dari berkas (kunci kosong = tetap).
func mergeTarget(prefix string, t *BackupTarget, old map[string]string, accRe *regexp.Regexp, repo func(BackupTarget) string) ([]string, error) {
	if t == nil {
		return nil, nil
	}
	if !accRe.MatchString(t.Account) {
		return nil, fmt.Errorf("%s: %s tidak sah", prefix, map[string]string{"R2": "account ID (32 karakter hex)", "B2": "region endpoint (mis. us-west-004)"}[prefix])
	}
	if !reBucket.MatchString(t.Bucket) {
		return nil, fmt.Errorf("%s: nama bucket tidak sah", prefix)
	}
	key, sec := t.KeyID, t.Secret
	if key == "" {
		key = old[prefix+"_ACCESS_KEY_ID"]
	}
	if sec == "" {
		sec = old[prefix+"_SECRET_ACCESS_KEY"]
	}
	if !reKeyID.MatchString(key) {
		return nil, fmt.Errorf("%s: access key ID belum diisi atau tidak sah", prefix)
	}
	if !reSecret.MatchString(sec) {
		return nil, fmt.Errorf("%s: secret key belum diisi atau tidak sah", prefix)
	}
	region := "auto"
	if prefix == "B2" {
		region = t.Account
	}
	return []string{
		prefix + "_REPOSITORY=" + shQuote(repo(*t)),
		prefix + "_ACCESS_KEY_ID=" + shQuote(key),
		prefix + "_SECRET_ACCESS_KEY=" + shQuote(sec),
		prefix + "_REGION=" + shQuote(region),
	}, nil
}

func (e *Executor) backupSave(ctx context.Context, c *BackupConfig) (string, error) {
	if c == nil {
		return "", fmt.Errorf("isi pengaturan backup kosong")
	}
	if c.R2 == nil && c.B2 == nil {
		return "", fmt.Errorf("isi minimal satu tujuan: R2 atau B2")
	}
	oldSrc, _ := e.ReadFile(e.BackupEnv)
	old, _ := parseBackupEnv(string(oldSrc))
	pw := c.Password
	if pw == "" {
		pw = old["R2_PASSWORD"]
		if pw == "" {
			pw = old["B2_PASSWORD"]
		}
	}
	if err := validBackupPassword(pw); err != nil {
		return "", err
	}
	if len(c.Stacks) == 0 {
		return "", fmt.Errorf("pilih minimal satu container Postgres")
	}
	seen := map[string]bool{}
	for _, s := range c.Stacks {
		if !reStackPart.MatchString(s.Name) || !reStackPart.MatchString(s.Container) || !reStackPart.MatchString(s.User) {
			return "", fmt.Errorf("stack %q tidak sah: huruf/angka/_ . - saja", s.Name)
		}
		if seen[s.Name] {
			return "", fmt.Errorf("nama stack %q dipakai dua kali", s.Name)
		}
		seen[s.Name] = true
	}
	r2, err := mergeTarget("R2", c.R2, old, reR2Account, r2Repo)
	if err != nil {
		return "", err
	}
	b2, err := mergeTarget("B2", c.B2, old, reB2Region, b2Repo)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# Ditulis issboard (Kelola → Database & backup). Ubah dari sana:\n# berkas ini ditulis ulang utuh setiap kali disimpan.\n")
	for _, set := range [][]string{r2, b2} {
		if set == nil {
			continue
		}
		for _, l := range set {
			b.WriteString(l + "\n")
		}
		b.WriteString(set[0][:2] + "_PASSWORD=" + shQuote(pw) + "\n")
	}
	b.WriteString("WORK_DIR=" + shQuote(BackupWorkDir) + "\n")
	b.WriteString("STATUS_JSON=" + shQuote(BackupStatusFile) + "\n")
	b.WriteString("PG_STACKS=(\n")
	for _, s := range c.Stacks {
		fmt.Fprintf(&b, "  \"%s:%s:%s\"\n", s.Name, s.Container, s.User)
	}
	b.WriteString(")\n")
	if err := e.WriteFile(e.BackupEnv, []byte(b.String()), 0o600); err != nil {
		return "", err
	}
	// Sambungkan pemantauan ke skrip bawaan.
	if err := e.writeDBEnv(ctx, BackupStatusFile, e.BackupEnv); err != nil {
		return "", err
	}
	return "pengaturan backup tersimpan", nil
}

func (e *Executor) writeDBEnv(ctx context.Context, status, lib string) error {
	body := "# Ditulis issboard (Kelola → Database & backup).\nISSBOARD_BACKUP_STATUS=" + status + "\n"
	if lib != "" {
		body += "ISSBOARD_BACKUP_LIB=" + lib + "\n"
	}
	if err := e.WriteFile(e.DBEnv, []byte(body), 0o644); err != nil {
		return err
	}
	// Segarkan cache supaya halaman langsung melihat hasilnya; gagal di sini
	// tidak membatalkan apa pun — timer menit berikutnya mengulang.
	_, _ = e.Run(ctx, "systemctl", "start", "--no-block", "issboard-db.service")
	return nil
}

// ValidDBPath: jalur status/daftar milik skrip sendiri. Tanpa ../, tanpa
// karakter aneh; status harus .json, daftar .sh/.env/.conf — issboard-db-collect
// (root) membacanya, jadi jalur ini tidak boleh menunjuk sembarang berkas.
func ValidDBPath(p string, status bool) error {
	if !reAbsPath.MatchString(p) || filepath.Clean(p) != p || strings.Contains(p, "/.") {
		return fmt.Errorf("jalur %q tidak sah: harus absolut, tanpa .. atau karakter khusus", p)
	}
	if status && !strings.HasSuffix(p, ".json") {
		return fmt.Errorf("berkas status harus berakhiran .json")
	}
	if !status && !(strings.HasSuffix(p, ".sh") || strings.HasSuffix(p, ".env") || strings.HasSuffix(p, ".conf")) {
		return fmt.Errorf("berkas daftar stack harus berakhiran .sh, .env, atau .conf")
	}
	return nil
}

// backupDBEnv: mode "skrip sendiri" (status di jalur lain) atau matikan.
func (e *Executor) backupDBEnv(ctx context.Context, c *BackupConfig) (string, error) {
	if c == nil || c.StatusPath == "" {
		if err := e.Remove(e.DBEnv); err != nil && !os.IsNotExist(err) {
			return "", err
		}
		_, _ = e.Run(ctx, "systemctl", "start", "--no-block", "issboard-db.service")
		return "pemantauan backup dimatikan", nil
	}
	if err := ValidDBPath(c.StatusPath, true); err != nil {
		return "", err
	}
	if c.LibPath != "" {
		if err := ValidDBPath(c.LibPath, false); err != nil {
			return "", err
		}
	}
	if err := e.writeDBEnv(ctx, c.StatusPath, c.LibPath); err != nil {
		return "", err
	}
	return "issboard membaca " + c.StatusPath, nil
}

func (e *Executor) backupGet(ctx context.Context) (string, error) {
	v := BackupView{Stacks: []BackupStack{}, Script: backupScript(), Mode: "off"}
	_, err := exec.LookPath("restic")
	v.Restic = err == nil
	if src, err := e.ReadFile(e.BackupEnv); err == nil {
		kv, stacks := parseBackupEnv(string(src))
		v.Configured = true
		if stacks != nil {
			v.Stacks = stacks
		}
		v.PasswordSet = kv["R2_PASSWORD"] != "" || kv["B2_PASSWORD"] != ""
		view := func(p string, re *regexp.Regexp) *BackupTargetView {
			m := re.FindStringSubmatch(kv[p+"_REPOSITORY"])
			if m == nil {
				return nil
			}
			k := kv[p+"_ACCESS_KEY_ID"]
			if len(k) > 4 {
				k = "…" + k[len(k)-4:]
			}
			return &BackupTargetView{Account: m[1], Bucket: m[2], KeyHint: k, SecretSet: kv[p+"_SECRET_ACCESS_KEY"] != ""}
		}
		v.R2, v.B2 = view("R2", reR2Repo), view("B2", reB2Repo)
	}
	if src, err := e.ReadFile(e.DBEnv); err == nil {
		for _, l := range strings.Split(string(src), "\n") {
			k, val, _ := strings.Cut(strings.TrimSpace(l), "=")
			switch k {
			case "ISSBOARD_BACKUP_STATUS":
				v.StatusPath = val
			case "ISSBOARD_BACKUP_LIB":
				v.LibPath = val
			}
		}
	}
	switch {
	case v.StatusPath == "":
	case v.StatusPath == BackupStatusFile:
		v.Mode = "bawaan"
	default:
		v.Mode = "sendiri"
	}
	if out, err := e.Run(ctx, "systemctl", "is-enabled", BackupTimer); err == nil && strings.TrimSpace(out) == "enabled" {
		v.Timer = true
	}
	b, _ := json.Marshal(v)
	return string(b), nil
}

// backupTimer: nyalakan/matikan jadwal malam (02.30) + uji pulih bulanan.
// systemctl enable dikerjakan PID 1 lewat D-Bus, jadi tidak terhalang
// sandbox helper.
func (e *Executor) backupTimer(ctx context.Context, on bool) (string, error) {
	if on {
		if _, err := e.ReadFile(e.BackupEnv); err != nil {
			return "", fmt.Errorf("simpan kunci backup dulu")
		}
		if _, err := e.Run(ctx, "systemctl", "enable", "--now", BackupTimer, BackupUjiTimer); err != nil {
			return "", err
		}
		return "jadwal menyala: backup tiap malam 02.30, uji pulih tiap tanggal 1", nil
	}
	if _, err := e.Run(ctx, "systemctl", "disable", "--now", BackupTimer, BackupUjiTimer); err != nil {
		return "", err
	}
	return "jadwal dimatikan", nil
}

// backupJob: init / backup sekarang / uji pulih — hanya bila kunci sudah ada.
func (e *Executor) backupJob(ctx context.Context, name string) (string, error) {
	if !strings.HasPrefix(name, "backup-") || !ValidJob(name) {
		return "", fmt.Errorf("job backup tidak dikenal: %q", name)
	}
	if _, err := e.ReadFile(e.BackupEnv); err != nil {
		return "", fmt.Errorf("simpan kunci backup dulu")
	}
	if backupScript() == "" {
		return "", fmt.Errorf("skrip backup tidak ditemukan di %s", strings.Join(backupScripts, " atau "))
	}
	return e.startJob(ctx, name)
}

// runBackupJob: dijalankan systemd di luar sandbox (RunJob).
func runBackupJob(name string) error {
	script := backupScript()
	if script == "" {
		return fmt.Errorf("skrip backup tidak ditemukan")
	}
	if name == "backup-init" {
		var miss []string
		for _, p := range []string{"restic", "jq"} {
			if _, err := exec.LookPath(p); err != nil {
				miss = append(miss, p)
			}
		}
		if len(miss) > 0 {
			step("memasang " + strings.Join(miss, " "))
			if err := sh("apt-get", append([]string{"install", "-y"}, miss...)...); err != nil {
				return err
			}
		}
	}
	arg := map[string][]string{"backup-init": {"init"}, "backup-run": nil, "backup-uji": {"uji"}}[name]
	step(map[string]string{"backup-init": "membuat repo restic di tiap tujuan", "backup-run": "backup sekarang", "backup-uji": "uji pulih"}[name])
	os.Setenv("BACKUP_ENV", BackupEnvFile)
	return sh(script, arg...)
}
