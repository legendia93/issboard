package ops

// Backup dari halaman kelola: kunci R2/B2, daftar container Postgres dan
// sumber berkas ditulis ke /etc/issboard/backup.env (root 0600). Mesinnya
// internal/backup, dijalankan sebagai job atau lewat issboard-backup.timer;
// /etc/issboard/db.env diarahkan ke status.json-nya.
//
// 🔴 Berkas backup.env di-SOURCE oleh bash. Karena itu tiap nilai dicocokkan
// dengan himpunan karakter sempit, dan satu-satunya nilai bebas (kata sandi
// enkripsi) ditulis dalam kutip tunggal dengan ' di-escape — tanpa baris baru
// dan tanpa karakter kendali. Rahasia tidak pernah dikembalikan ke issboard:
// backup.get hanya memberi tahu "sudah diisi".

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/legendia93/issboard/internal/backup"
)

const (
	BackupEnvFile    = "/etc/issboard/backup.env"
	DBEnvFile        = "/etc/issboard/db.env"
	BackupWorkDir    = "/var/lib/backup-pg"
	BackupStatusFile = BackupWorkDir + "/status.json"
	BackupTimer      = "issboard-backup.timer"
	BackupUjiTimer   = "issboard-backup-uji.timer"
)

// BackupTarget: satu tujuan. R2: Account = account ID (32 hex). B2: Account =
// region endpoint (us-west-004). KeyID/Secret kosong = pakai yang tersimpan.
type BackupTarget struct {
	Account string `json:"account"`
	Bucket  string `json:"bucket"`
	KeyID   string `json:"key_id,omitempty"`
	Secret  string `json:"secret,omitempty"`
}

// BackupGD: Google Drive lewat rclone. Token = JSON dari
// `rclone authorize "drive" …` (kosong = pakai yang tersimpan). ClientID/
// ClientSecret opsional; kosong saat token baru = client bawaan rclone.
type BackupGD struct {
	Folder       string `json:"folder"`
	Token        string `json:"token,omitempty"`
	ClientID     string `json:"client_id,omitempty"`
	ClientSecret string `json:"client_secret,omitempty"`
}

type BackupGDView struct {
	Folder      string `json:"folder"`
	TokenSet    bool   `json:"token_set"`
	OwnClient   bool   `json:"own_client"`
	PasswordSet bool   `json:"password_set"`
}

type BackupStack struct {
	Name      string `json:"name"`
	Container string `json:"container"`
	// User: superuser Postgres; "auto" = POSTGRES_USER container itu.
	User string `json:"user"`
}

// BackupConfig: isi form. Tujuan nil = tidak dipakai (dihapus dari berkas).
// Password hanya dipakai untuk tujuan yang BELUM punya kata sandi: repo
// restic yang sudah ada terkunci dengan kata sandinya sendiri, menggantinya
// di berkas hanya membuat backup gagal. HCURL nil = tetap, "" = hapus.
type BackupConfig struct {
	R2       *BackupTarget       `json:"r2,omitempty"`
	B2       *BackupTarget       `json:"b2,omitempty"`
	GD       *BackupGD           `json:"gd,omitempty"`
	Password string              `json:"password,omitempty"`
	Stacks   []BackupStack       `json:"stacks"`
	Files    []backup.FileSource `json:"files"`
	HCURL    *string             `json:"hc_url,omitempty"`
	// DB env untuk mode "skrip sendiri" (backup.dbenv).
	StatusPath string `json:"status_path,omitempty"`
	LibPath    string `json:"lib_path,omitempty"`
}

type BackupTargetView struct {
	Account   string `json:"account"`
	Bucket    string `json:"bucket"`
	KeyHint   string `json:"key_hint"`
	SecretSet bool   `json:"secret_set"`
	// PasswordSet: repo ini sudah punya kata sandi (tidak bisa diganti dari sini).
	PasswordSet bool `json:"password_set"`
}

// BackupView: keadaan untuk halaman — tanpa satu pun rahasia.
type BackupView struct {
	Configured  bool                `json:"configured"`
	R2          *BackupTargetView   `json:"r2,omitempty"`
	B2          *BackupTargetView   `json:"b2,omitempty"`
	GD          *BackupGDView       `json:"gd,omitempty"`
	PasswordSet bool                `json:"password_set"`
	Stacks      []BackupStack       `json:"stacks"`
	Files       []backup.FileSource `json:"files"`
	HCSet       bool                `json:"hc_set"`
	WorkDir     string              `json:"work_dir"`
	Timer       bool                `json:"timer"`
	// Restic: "restic" (biner), "docker" (image), "" = belum ada keduanya.
	Restic     string `json:"restic"`
	StatusPath string `json:"status_path"`
	LibPath    string `json:"lib_path"`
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
	reHCURL     = regexp.MustCompile(`^https://[A-Za-z0-9.-]{1,100}(:[0-9]{2,5})?/[A-Za-z0-9._/-]{1,200}$`)
	reR2Repo    = regexp.MustCompile(`^s3:https://([0-9a-f]{32})\.r2\.cloudflarestorage\.com/([A-Za-z0-9-]+)$`)
	reB2Repo    = regexp.MustCompile(`^s3:https://s3\.([a-z]{2}-[a-z]+-[0-9]{3})\.backblazeb2\.com/([A-Za-z0-9-]+)$`)
	reGDFolder  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)
	reGDRepo    = regexp.MustCompile(`^rclone:` + backup.RcloneRemote + `:([A-Za-z0-9][A-Za-z0-9._-]{0,62})$`)
	reGClientID = regexp.MustCompile(`^[0-9]{6,20}-[a-z0-9]{10,64}\.apps\.googleusercontent\.com$`)
	reGSecret   = regexp.MustCompile(`^[A-Za-z0-9_-]{10,64}$`)
	reGToken    = regexp.MustCompile(`^[A-Za-z0-9._/+=-]+$`)
	reGTokType  = regexp.MustCompile(`^[A-Za-z]{1,20}$`)
	reGExpiry   = regexp.MustCompile(`^[0-9T:.+Z-]{10,40}$`)
)

// gdToken: token rclone dirapikan ulang jadi JSON satu baris dengan medan
// yang dikenal saja — tidak ada teks bebas yang masuk ke rclone.conf.
func gdToken(raw string) (string, error) {
	raw = unwrapGDToken(strings.TrimSpace(raw))
	if i := strings.Index(raw, "{"); i > 0 { // tempelan "Paste the following…\n--->{…}<---"
		raw = raw[i:]
	}
	if i := strings.LastIndex(raw, "}"); i >= 0 {
		raw = raw[:i+1]
	}
	var t struct {
		AccessToken  string `json:"access_token"`
		TokenType    string `json:"token_type"`
		RefreshToken string `json:"refresh_token"`
		Expiry       string `json:"expiry"`
		ExpiresIn    int64  `json:"expires_in,omitempty"`
	}
	if err := json.Unmarshal([]byte(raw), &t); err != nil {
		return "", fmt.Errorf("Google Drive: token bukan JSON dari rclone authorize")
	}
	okTok := func(x string) bool { return len(x) >= 10 && len(x) <= 4096 && reGToken.MatchString(x) }
	if !okTok(t.RefreshToken) || !okTok(t.AccessToken) {
		return "", fmt.Errorf("Google Drive: token tanpa refresh_token/access_token yang sah")
	}
	if t.TokenType != "" && !reGTokType.MatchString(t.TokenType) || t.Expiry != "" && !reGExpiry.MatchString(t.Expiry) {
		return "", fmt.Errorf("Google Drive: token tidak sah")
	}
	b, _ := json.Marshal(t)
	return string(b), nil
}

var reB64Run = regexp.MustCompile(`[A-Za-z0-9+/_-]{40,}={0,2}`)

// unwrapGDToken: rclone baru (authorize dengan blob config base64) mencetak
// hasilnya sebagai base64 dari {"token":"{…json token…}"}, bukan JSON
// polos. Bentuk itu dibuka dulu; tempelan yang sudah JSON dibiarkan.
func unwrapGDToken(raw string) string {
	if strings.Contains(raw, "{") {
		return raw
	}
	// Tempelan dari terminal bisa terpotong baris.
	flat := strings.Join(strings.Fields(raw), "")
	for _, run := range reB64Run.FindAllString(flat, -1) {
		trim := strings.TrimRight(run, "=")
		for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
			b, err := enc.DecodeString(trim)
			if err != nil {
				continue
			}
			var w struct {
				Token string `json:"token"`
			}
			if json.Unmarshal(b, &w) == nil && w.Token != "" {
				return w.Token
			}
			if strings.Contains(string(b), "refresh_token") {
				return string(b)
			}
		}
	}
	return raw
}

// rcloneConf: satu remote Drive, scope drive.file (rclone hanya melihat
// berkas yang ia buat sendiri).
func rcloneConf(token, id, secret string) string {
	s := "# Ditulis issboard (Kelola → Database & backup). Token diperbarui rclone sendiri.\n[" +
		backup.RcloneRemote + "]\ntype = drive\nscope = drive.file\n"
	if id != "" {
		s += "client_id = " + id + "\nclient_secret = " + secret + "\n"
	}
	return s + "token = " + token + "\n"
}

// confValue: nilai "kunci = …" dari rclone.conf.
func confValue(src, key string) string {
	for _, l := range strings.Split(src, "\n") {
		k, v, ok := strings.Cut(l, "=")
		if ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// mergeGD: baris backup.env + isi rclone.conf baru ("" = tidak diubah).
func (e *Executor) mergeGD(g *BackupGD) ([]string, string, error) {
	if g == nil {
		return nil, "", nil
	}
	if !reGDFolder.MatchString(g.Folder) {
		return nil, "", fmt.Errorf("Google Drive: nama folder huruf/angka/. _ - saja")
	}
	conf := ""
	if g.Token != "" {
		tok, err := gdToken(g.Token)
		if err != nil {
			return nil, "", err
		}
		if g.ClientID != "" || g.ClientSecret != "" {
			if !reGClientID.MatchString(g.ClientID) || !reGSecret.MatchString(g.ClientSecret) {
				return nil, "", fmt.Errorf("Google Drive: client ID/secret tidak sah")
			}
		}
		conf = rcloneConf(tok, g.ClientID, g.ClientSecret)
	} else if old, err := e.ReadFile(e.RcloneConf); err != nil || confValue(string(old), "token") == "" {
		return nil, "", fmt.Errorf("Google Drive: tempel token dari rclone authorize")
	}
	return []string{"GD_REPOSITORY=" + shQuote("rclone:"+backup.RcloneRemote+":"+g.Folder)}, conf, nil
}

func r2Repo(t BackupTarget) string {
	return "s3:https://" + t.Account + ".r2.cloudflarestorage.com/" + t.Bucket
}
func b2Repo(t BackupTarget) string {
	return "s3:https://s3." + t.Account + ".backblazeb2.com/" + t.Bucket
}

// shQuote: kutip tunggal bash. Nilai sudah dipastikan tanpa baris baru.
func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// parseBackupEnv: backup.env yang ditulis issboard (lihat backup.ParseEnv).
func parseBackupEnv(src string) (map[string]string, []BackupStack, []backup.FileSource) {
	kv, st, files := backup.ParseEnv(src)
	var stacks []BackupStack
	for _, x := range st {
		stacks = append(stacks, BackupStack{x.Name, x.Container, x.User})
	}
	return kv, stacks, files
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
	if c.R2 == nil && c.B2 == nil && c.GD == nil {
		return "", fmt.Errorf("isi minimal satu tujuan: R2, B2, atau Google Drive")
	}
	oldSrc, _ := e.ReadFile(e.BackupEnv)
	old, _, _ := parseBackupEnv(string(oldSrc))
	if c.Password != "" {
		if err := validBackupPassword(c.Password); err != nil {
			return "", err
		}
	}
	if len(c.Stacks) == 0 && len(c.Files) == 0 {
		return "", fmt.Errorf("pilih minimal satu container Postgres atau folder")
	}
	seen := map[string]bool{}
	for _, s := range c.Stacks {
		if !reStackPart.MatchString(s.Name) || !reStackPart.MatchString(s.Container) || !reStackPart.MatchString(s.User) {
			return "", fmt.Errorf("stack %q tidak sah: huruf/angka/_ . - saja", s.Name)
		}
		if seen[s.Name] {
			return "", fmt.Errorf("nama %q dipakai dua kali", s.Name)
		}
		seen[s.Name] = true
	}
	for _, f := range c.Files {
		if err := backup.ValidFileSource(f); err != nil {
			return "", err
		}
		if seen[f.Name] {
			return "", fmt.Errorf("nama %q dipakai dua kali", f.Name)
		}
		seen[f.Name] = true
	}
	hc := old["HC_URL"]
	if c.HCURL != nil {
		hc = strings.TrimSpace(*c.HCURL)
		if hc != "" && !reHCURL.MatchString(hc) {
			return "", fmt.Errorf("alamat healthchecks harus https://…/<id>")
		}
	}
	r2, err := mergeTarget("R2", c.R2, old, reR2Account, r2Repo)
	if err != nil {
		return "", err
	}
	b2, err := mergeTarget("B2", c.B2, old, reB2Region, b2Repo)
	if err != nil {
		return "", err
	}
	gd, gdConf, err := e.mergeGD(c.GD)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# Ditulis issboard (Kelola → Database & backup). Ubah dari sana:\n# berkas ini ditulis ulang utuh setiap kali disimpan.\n")
	for _, set := range [][]string{r2, b2, gd} {
		if set == nil {
			continue
		}
		p := set[0][:2]
		pw := old[p+"_PASSWORD"]
		if pw == "" {
			pw = c.Password
		}
		if pw == "" {
			return "", fmt.Errorf("%s: kata sandi enkripsi belum diisi", p)
		}
		for _, l := range set {
			b.WriteString(l + "\n")
		}
		b.WriteString(p + "_PASSWORD=" + shQuote(pw) + "\n")
		if q := old[p+"_QUOTA_GB"]; q != "" {
			b.WriteString(p + "_QUOTA_GB=" + shQuote(q) + "\n")
		}
	}
	if hc != "" {
		b.WriteString("HC_URL=" + shQuote(hc) + "\n")
	}
	work, status := old["WORK_DIR"], old["STATUS_JSON"]
	if work == "" {
		work = BackupWorkDir
	}
	if status == "" {
		status = work + "/status.json"
	}
	b.WriteString("WORK_DIR=" + shQuote(work) + "\n")
	b.WriteString("STATUS_JSON=" + shQuote(status) + "\n")
	for _, k := range []string{"BACKUP_HOST", "RESTIC_MODE", "KEEP_LOCAL_DAYS", "QUOTA_LIMIT_PCT", "RCLONE_CONFIG"} {
		if v := old[k]; v != "" {
			b.WriteString(k + "=" + shQuote(v) + "\n")
		}
	}
	b.WriteString("PG_STACKS=(\n")
	for _, s := range c.Stacks {
		fmt.Fprintf(&b, "  \"%s:%s:%s\"\n", s.Name, s.Container, s.User)
	}
	b.WriteString(")\nFILES=(\n")
	for _, f := range c.Files {
		b.WriteString(backup.FileLine(f) + "\n")
	}
	b.WriteString(")\n")
	if gdConf != "" {
		if err := e.WriteFile(e.RcloneConf, []byte(gdConf), 0o600); err != nil {
			return "", err
		}
	}
	if err := e.WriteFile(e.BackupEnv, []byte(b.String()), 0o600); err != nil {
		return "", err
	}
	// Sambungkan pemantauan ke backup bawaan.
	if err := e.writeDBEnv(ctx, status, e.BackupEnv); err != nil {
		return "", err
	}
	return "pengaturan backup tersimpan", nil
}

// backupAdd: tambahkan container Postgres dan/atau sumber berkas ke
// pengaturan yang sudah ada (12C) — semua yang lain tetap. Yang bernama sama
// (atau container yang sama) diganti. Tujuan dibaca ulang dari berkas;
// berkas yang ditulis tangan dan tidak dikenali ditolak, bukan dibuang.
func (e *Executor) backupAdd(ctx context.Context, c *BackupConfig) (string, error) {
	if c == nil || len(c.Stacks)+len(c.Files) == 0 {
		return "", fmt.Errorf("tidak ada yang ditambahkan")
	}
	src, err := e.ReadFile(e.BackupEnv)
	if err != nil {
		return "", fmt.Errorf("siapkan backup bawaan dulu (Database & backup)")
	}
	kv, stacks, files := parseBackupEnv(string(src))
	full := &BackupConfig{}
	for _, x := range []struct {
		p  string
		re *regexp.Regexp
		to **BackupTarget
	}{{"R2", reR2Repo, &full.R2}, {"B2", reB2Repo, &full.B2}} {
		repo := kv[x.p+"_REPOSITORY"]
		if repo == "" {
			continue
		}
		m := x.re.FindStringSubmatch(repo)
		if m == nil {
			return "", fmt.Errorf("%s_REPOSITORY di backup.env tidak dikenali — tambahkan lewat form Database & backup", x.p)
		}
		*x.to = &BackupTarget{Account: m[1], Bucket: m[2]}
	}
	if repo := kv["GD_REPOSITORY"]; repo != "" {
		m := reGDRepo.FindStringSubmatch(repo)
		if m == nil {
			return "", fmt.Errorf("GD_REPOSITORY di backup.env tidak dikenali — tambahkan lewat form Database & backup")
		}
		full.GD = &BackupGD{Folder: m[1]}
	}
	for _, s := range stacks {
		keep := true
		for _, n := range c.Stacks {
			keep = keep && s.Name != n.Name && s.Container != n.Container
		}
		if keep {
			full.Stacks = append(full.Stacks, s)
		}
	}
	full.Stacks = append(full.Stacks, c.Stacks...)
	for _, f := range files {
		keep := true
		for _, n := range c.Files {
			keep = keep && f.Name != n.Name
		}
		if keep {
			full.Files = append(full.Files, f)
		}
	}
	full.Files = append(full.Files, c.Files...)
	if _, err := e.backupSave(ctx, full); err != nil {
		return "", err
	}
	var names []string
	for _, s := range c.Stacks {
		names = append(names, "Postgres "+s.Container)
	}
	for _, f := range c.Files {
		names = append(names, fmt.Sprintf("%d jalur (%s)", len(f.Paths), f.Name))
	}
	return "masuk backup: " + strings.Join(names, ", "), nil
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
	v := BackupView{Stacks: []BackupStack{}, Files: []backup.FileSource{}, Mode: "off", WorkDir: BackupWorkDir}
	if _, err := exec.LookPath("restic"); err == nil {
		v.Restic = "restic"
	} else if _, err := exec.LookPath("docker"); err == nil {
		v.Restic = "docker"
	}
	ownStatus := BackupStatusFile
	if src, err := e.ReadFile(e.BackupEnv); err == nil {
		kv, stacks, files := parseBackupEnv(string(src))
		v.Configured = true
		if stacks != nil {
			v.Stacks = stacks
		}
		if files != nil {
			v.Files = files
		}
		v.HCSet = kv["HC_URL"] != ""
		if kv["WORK_DIR"] != "" {
			v.WorkDir = kv["WORK_DIR"]
		}
		ownStatus = v.WorkDir + "/status.json"
		if kv["STATUS_JSON"] != "" {
			ownStatus = kv["STATUS_JSON"]
		}
		view := func(p string, re *regexp.Regexp) *BackupTargetView {
			m := re.FindStringSubmatch(kv[p+"_REPOSITORY"])
			if m == nil {
				return nil
			}
			k := kv[p+"_ACCESS_KEY_ID"]
			if len(k) > 4 {
				k = "…" + k[len(k)-4:]
			}
			return &BackupTargetView{Account: m[1], Bucket: m[2], KeyHint: k, SecretSet: kv[p+"_SECRET_ACCESS_KEY"] != "",
				PasswordSet: kv[p+"_PASSWORD"] != ""}
		}
		v.R2, v.B2 = view("R2", reR2Repo), view("B2", reB2Repo)
		if m := reGDRepo.FindStringSubmatch(kv["GD_REPOSITORY"]); m != nil {
			v.GD = &BackupGDView{Folder: m[1], PasswordSet: kv["GD_PASSWORD"] != ""}
			if conf, err := e.ReadFile(e.RcloneConf); err == nil {
				v.GD.TokenSet = confValue(string(conf), "token") != ""
				v.GD.OwnClient = confValue(string(conf), "client_id") != ""
			}
		}
		v.PasswordSet = (v.R2 != nil || v.B2 != nil || v.GD != nil) && (v.R2 == nil || v.R2.PasswordSet) &&
			(v.B2 == nil || v.B2.PasswordSet) && (v.GD == nil || v.GD.PasswordSet)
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
	case v.StatusPath == ownStatus && v.Configured:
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
	return e.startJob(ctx, name)
}

// runBackupJob: dijalankan systemd di luar sandbox (RunJob). Mesinnya
// internal/backup; skrip bash lama tidak dipakai lagi.
func runBackupJob(name string, args []string) error {
	cfg, err := backup.Load(BackupEnvFile)
	if err != nil {
		return err
	}
	switch name {
	case "backup-init":
		_, errR := exec.LookPath("restic")
		_, errD := exec.LookPath("docker")
		var pkgs []string
		if errR != nil && (errD != nil || cfg.ResticMode == "native") {
			pkgs = append(pkgs, "restic")
		}
		// Google Drive: restic + rclone di host, apa pun RESTIC_MODE-nya.
		if t := cfg.TargetNamed("GD"); t != nil && t.Ready() {
			if errR != nil && len(pkgs) == 0 {
				pkgs = append(pkgs, "restic")
			}
			if _, err := exec.LookPath("rclone"); err != nil {
				pkgs = append(pkgs, "rclone")
			}
		}
		if len(pkgs) > 0 {
			step("memasang " + strings.Join(pkgs, " dan "))
			if err := sh("apt-get", append([]string{"install", "-y"}, pkgs...)...); err != nil {
				return err
			}
		}
		step("membuat repo restic di tiap tujuan")
		return backup.Init(cfg)
	case "backup-run":
		step("backup sekarang")
		return backup.Run(cfg)
	case "backup-uji":
		src := "auto"
		if len(args) > 0 {
			src = args[0]
		}
		step("uji pulih dari " + src)
		return backup.Uji(cfg, src)
	}
	return fmt.Errorf("job backup tidak dikenal: %q", name)
}
