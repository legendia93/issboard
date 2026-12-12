package ops

// Fase 10D (lanjutan) — swap dan locale. Kelas B: tidak memutus akses.
//
// Swap: zram lewat systemd-zram-generator (berkas config milik issboard
// sendiri), atau swapfile /swapfile di root filesystem ext4/xfs — tidak
// pernah di ZFS (swap di zvol bisa macet saat memori sesak) atau btrfs.
// Locale: membuat locale UTF-8 (locale-gen) dan memilih bawaan sistem
// (update-locale). Pekerjaan yang menulis di luar /etc/issboard jalan
// sebagai job issboard-job-base, di luar sandbox helper.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

const (
	SysBase   = "sys.base"
	SysSwap   = "sys.swap"
	SysLocale = "sys.locale"
	BaseJob   = "base"

	SwapFilePath = "/swapfile"
	zramPkg      = "systemd-zram-generator"
	zramUnit     = "systemd-zram-setup@zram0.service"
	zramMarker   = "# dikelola issboard"
	SwapMinGiB   = 1
	SwapMaxGiB   = 64
)

var (
	ZramConf      = "/etc/systemd/zram-generator.conf"
	ZramGenerator = "/usr/lib/systemd/system-generators/zram-generator"
	FstabFile     = "/etc/fstab"
	ProcSwaps     = "/proc/swaps"
	ProcMeminfo   = "/proc/meminfo"
	LocaleGenFile = "/etc/locale.gen"
	SupportedFile = "/usr/share/i18n/SUPPORTED"
	DefaultLocale = "/etc/default/locale"
	LocaleConf    = "/etc/locale.conf"
)

// zramConfig: setengah RAM, paling besar 4 GiB, zstd, prioritas di atas
// swapfile supaya zram terpakai lebih dulu.
const zramConfig = zramMarker + `
[zram0]
zram-size = min(ram / 2, 4096)
compression-algorithm = zstd
swap-priority = 100
`

// ---------- keadaan ----------

type SwapDev struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // zram | file | partition
	Size int64  `json:"size"` // byte
	Used int64  `json:"used"`
	Prio int    `json:"prio"`
}

type BaseState struct {
	MemTotal int64     `json:"mem_total"`
	Swaps    []SwapDev `json:"swaps"`
	// Zram: generator terpasang, config milik issboard, config milik orang lain.
	ZramInstalled bool `json:"zram_installed"`
	ZramOurs      bool `json:"zram_ours"`
	ZramForeign   bool `json:"zram_foreign"`
	// Swapfile /swapfile: ada di fstab / aktif; atau alasan tidak bisa dibuat.
	SwapFile     bool   `json:"swapfile"`
	SwapFileSize int64  `json:"swapfile_size,omitempty"`
	RootFS       string `json:"root_fs"`
	RootFree     int64  `json:"root_free"`
	SwapFileWhy  string `json:"swapfile_why,omitempty"`
	// Locale.
	Lang         string   `json:"lang"`
	Generated    []string `json:"generated"`
	Supported    []string `json:"supported"`
	LocaleGenBin bool     `json:"locale_gen"` // paket locales terpasang
	Busy         bool     `json:"busy"`
	Errors       []string `json:"errors,omitempty"`
}

// ParseSwaps membaca /proc/swaps (ukuran dalam KiB).
func ParseSwaps(src string) []SwapDev {
	out := []SwapDev{}
	for i, l := range strings.Split(src, "\n") {
		f := strings.Fields(l)
		if i == 0 || len(f) < 5 {
			continue
		}
		size, _ := strconv.ParseInt(f[2], 10, 64)
		used, _ := strconv.ParseInt(f[3], 10, 64)
		prio, _ := strconv.Atoi(f[4])
		d := SwapDev{Name: f[0], Kind: f[1], Size: size * 1024, Used: used * 1024, Prio: prio}
		if strings.HasPrefix(f[0], "/dev/zram") {
			d.Kind = "zram"
		}
		out = append(out, d)
	}
	return out
}

func parseMemTotal(src string) int64 {
	for _, l := range strings.Split(src, "\n") {
		if f := strings.Fields(l); len(f) >= 2 && f[0] == "MemTotal:" {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			return n * 1024
		}
	}
	return 0
}

// swapFileWhy: alasan swapfile tidak bisa dibuat di root filesystem ini.
func swapFileWhy(fs string) string {
	switch fs {
	case "ext4", "ext3", "xfs":
		return ""
	case "zfs":
		return "root di ZFS — swap di ZFS bisa macet saat memori sesak; pakai zram"
	case "btrfs":
		return "root di btrfs — swapfile butuh langkah khusus; pakai zram"
	case "":
		return "jenis filesystem root tidak terbaca"
	}
	return "filesystem root " + fs + " tidak didukung untuk swapfile; pakai zram"
}

func (e *Executor) sysBase(ctx context.Context) (string, error) {
	st := BaseState{Swaps: []SwapDev{}, Generated: []string{}, Supported: []string{}}
	fail := func(what string, err error) { st.Errors = append(st.Errors, what+": "+err.Error()) }

	if b, err := e.ReadFile(ProcMeminfo); err == nil {
		st.MemTotal = parseMemTotal(string(b))
	}
	if b, err := e.ReadFile(ProcSwaps); err == nil {
		st.Swaps = ParseSwaps(string(b))
	} else {
		fail("swap", err)
	}
	st.ZramInstalled = fileExists(ZramGenerator)
	if b, err := e.ReadFile(ZramConf); err == nil {
		st.ZramOurs = strings.HasPrefix(string(b), zramMarker)
		st.ZramForeign = !st.ZramOurs
	}
	if b, err := e.ReadFile(FstabFile); err == nil {
		st.SwapFile = FstabHasSwap(string(b), SwapFilePath)
	}
	for _, d := range st.Swaps {
		if d.Name == SwapFilePath {
			st.SwapFile, st.SwapFileSize = true, d.Size
		}
	}
	if out, err := e.Run(ctx, "findmnt", "-n", "-o", "FSTYPE", "--target", "/"); err == nil {
		st.RootFS = strings.TrimSpace(out)
	}
	var sf syscall.Statfs_t
	if syscall.Statfs("/", &sf) == nil {
		st.RootFree = int64(sf.Bavail) * int64(sf.Bsize)
	}
	st.SwapFileWhy = swapFileWhy(st.RootFS)

	st.Lang = e.currentLang()
	if out, err := e.Run(ctx, "locale", "-a"); err == nil {
		st.Generated = GeneratedUTF8(out)
	}
	st.LocaleGenBin = fileExists("/usr/sbin/locale-gen")
	st.Supported = e.supportedLocales()
	if js, _ := e.jobState(ctx, JobPrefix+BaseJob); js.State == "running" {
		st.Busy = true
	}
	b, _ := json.Marshal(st)
	return string(b), nil
}

// currentLang: LANG bawaan sistem dari /etc/default/locale (Debian/Ubuntu)
// atau /etc/locale.conf.
func (e *Executor) currentLang() string {
	for _, p := range []string{DefaultLocale, LocaleConf} {
		b, err := e.ReadFile(p)
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			l = strings.TrimSpace(l)
			if v, ok := strings.CutPrefix(l, "LANG="); ok {
				return strings.Trim(v, `"'`)
			}
		}
	}
	return ""
}

// fallbackLocales: kalau paket locales belum ada, daftar SUPPORTED juga
// belum ada. Pilihan ini cukup untuk memulai; paketnya dipasang job.
var fallbackLocales = []string{"C.UTF-8", "en_US.UTF-8", "en_GB.UTF-8", "id_ID.UTF-8"}

func (e *Executor) supportedLocales() []string {
	b, err := e.ReadFile(SupportedFile)
	if err != nil {
		return append([]string{}, fallbackLocales...)
	}
	return ParseSupported(string(b))
}

// ParseSupported: hanya locale UTF-8, ditambah C.UTF-8 (bawaan libc).
func ParseSupported(src string) []string {
	seen := map[string]bool{"C.UTF-8": true}
	out := []string{"C.UTF-8"}
	for _, l := range strings.Split(src, "\n") {
		f := strings.Fields(l)
		if len(f) != 2 || f[1] != "UTF-8" || !ValidLocale(f[0]) || seen[f[0]] {
			continue
		}
		seen[f[0]] = true
		out = append(out, f[0])
	}
	sort.Strings(out[1:])
	return out
}

// GeneratedUTF8: keluaran `locale -a` ("id_ID.utf8") → "id_ID.UTF-8".
func GeneratedUTF8(out string) []string {
	res := []string{}
	for _, l := range strings.Fields(out) {
		base, enc, ok := strings.Cut(l, ".")
		if !ok {
			continue
		}
		mod := ""
		if i := strings.IndexByte(enc, '@'); i >= 0 {
			enc, mod = enc[:i], enc[i:]
		}
		if strings.EqualFold(strings.ReplaceAll(enc, "-", ""), "utf8") {
			res = append(res, base+".UTF-8"+mod)
		}
	}
	sort.Strings(res)
	return res
}

var localeRe = regexp.MustCompile(`^([a-z]{2,3}(_[A-Z]{2})?|C)\.UTF-8(@[a-z]{2,12})?$`)

func ValidLocale(s string) bool { return len(s) <= 40 && localeRe.MatchString(s) }

// ---------- fstab & locale.gen (murni) ----------

// FstabHasSwap: ada baris aktif `<path> … swap …`.
func FstabHasSwap(src, path string) bool {
	for _, l := range strings.Split(src, "\n") {
		f := strings.Fields(l)
		if len(f) >= 3 && f[0] == path && f[2] == "swap" {
			return true
		}
	}
	return false
}

// AddFstabSwap menambahkan baris swapfile bila belum ada.
func AddFstabSwap(src, path string) (string, bool) {
	if FstabHasSwap(src, path) {
		return src, false
	}
	if src != "" && !strings.HasSuffix(src, "\n") {
		src += "\n"
	}
	return src + path + " none swap sw 0 0\n", true
}

// RemoveFstabSwap membuang baris swap untuk path itu saja.
func RemoveFstabSwap(src, path string) (string, bool) {
	var keep []string
	changed := false
	lines := strings.Split(src, "\n")
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) >= 3 && f[0] == path && f[2] == "swap" {
			changed = true
			continue
		}
		keep = append(keep, l)
	}
	return strings.Join(keep, "\n"), changed
}

// EnableLocaleGen membuka komentar "# id_ID.UTF-8 UTF-8" di /etc/locale.gen,
// atau menambahkan barisnya.
func EnableLocaleGen(src, name string) (string, bool) {
	want := name + " UTF-8"
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.Join(strings.Fields(t), " ") == want {
			return src, false
		}
		if c, ok := strings.CutPrefix(t, "#"); ok && strings.Join(strings.Fields(c), " ") == want {
			lines[i] = want
			return strings.Join(lines, "\n"), true
		}
	}
	if src != "" && !strings.HasSuffix(src, "\n") {
		src += "\n"
	}
	return src + want + "\n", true
}

// ---------- aksi (helper) ----------

func (e *Executor) baseBusy(ctx context.Context) error {
	if js, _ := e.jobState(ctx, JobPrefix+BaseJob); js.State == "running" {
		return fmt.Errorf("pekerjaan swap/locale sebelumnya masih berjalan")
	}
	return nil
}

// sysSwap: Target zram|file, Name on|off (zram) atau ukuran GiB|off (file).
func (e *Executor) sysSwap(ctx context.Context, req Request) (string, error) {
	if err := e.baseBusy(ctx); err != nil {
		return "", err
	}
	raw, _ := e.sysBase(ctx)
	var st BaseState
	_ = json.Unmarshal([]byte(raw), &st)
	var args []string
	switch req.Target {
	case "zram":
		switch req.Name {
		case "on":
			if st.ZramForeign {
				return "", fmt.Errorf("%s sudah ada dan bukan buatan issboard — tidak ditimpa", ZramConf)
			}
			if !st.ZramInstalled {
				if busy := e.aptBusy(ctx, ""); busy != "" {
					return "", fmt.Errorf("%s — zram perlu memasang %s; tunggu sampai selesai", busy, zramPkg)
				}
				if err := e.pkgsInstallable(ctx, []string{zramPkg}); err != nil {
					return "", err
				}
			}
		case "off":
			if !st.ZramOurs {
				return "", fmt.Errorf("zram tidak dinyalakan lewat issboard")
			}
		default:
			return "", fmt.Errorf("zram: on atau off")
		}
		args = []string{"zram", req.Name}
	case "file":
		if req.Name == "off" {
			if !st.SwapFile {
				return "", fmt.Errorf("%s tidak ada", SwapFilePath)
			}
			if !swapOffFits(st) {
				return "", fmt.Errorf("isi %s tidak muat di RAM yang tersisa — tutup sebagian aplikasi dulu", SwapFilePath)
			}
			args = []string{"file", "off"}
			break
		}
		gib, err := strconv.Atoi(req.Name)
		if err != nil || gib < SwapMinGiB || gib > SwapMaxGiB {
			return "", fmt.Errorf("ukuran swapfile %d–%d GiB", SwapMinGiB, SwapMaxGiB)
		}
		if st.SwapFile {
			return "", fmt.Errorf("%s sudah ada — hapus dulu untuk mengganti ukurannya", SwapFilePath)
		}
		if st.SwapFileWhy != "" {
			return "", fmt.Errorf("%s", st.SwapFileWhy)
		}
		if fileExists(SwapFilePath) {
			return "", fmt.Errorf("%s sudah ada tapi bukan swap aktif — periksa dengan tangan", SwapFilePath)
		}
		need := int64(gib)<<30 + 2<<30
		if st.RootFree < need {
			return "", fmt.Errorf("ruang kosong di / tinggal %.1f GiB; perlu %d GiB + 2 GiB sisa", float64(st.RootFree)/(1<<30), gib)
		}
		args = []string{"file", strconv.Itoa(gib)}
	default:
		return "", fmt.Errorf("jenis swap tidak dikenal: %q", req.Target)
	}
	if _, err := e.startJob(ctx, BaseJob, args...); err != nil {
		return "", err
	}
	return "swap " + strings.Join(args, " ") + " berjalan — log tampil di halaman ini", nil
}

// swapOffFits: perkiraan kasar — isi swapfile yang terpakai harus kurang dari
// separuh RAM. swapoff yang tidak muat bisa memicu OOM.
func swapOffFits(st BaseState) bool {
	for _, d := range st.Swaps {
		if d.Name == SwapFilePath {
			return d.Used < st.MemTotal/2
		}
	}
	return true
}

// sysLocale: Target nama locale, Name add|default.
func (e *Executor) sysLocale(ctx context.Context, req Request) (string, error) {
	if err := e.baseBusy(ctx); err != nil {
		return "", err
	}
	if !ValidLocale(req.Target) {
		return "", fmt.Errorf("locale tidak sah: %q (contoh id_ID.UTF-8)", req.Target)
	}
	if req.Name != "add" && req.Name != "default" {
		return "", fmt.Errorf("locale: add atau default")
	}
	if !contains(e.supportedLocales(), req.Target) {
		return "", fmt.Errorf("locale %q tidak ada di daftar yang didukung sistem", req.Target)
	}
	if !fileExists("/usr/sbin/locale-gen") && req.Target != "C.UTF-8" {
		if busy := e.aptBusy(ctx, ""); busy != "" {
			return "", fmt.Errorf("%s — perlu memasang paket locales; tunggu sampai selesai", busy)
		}
	}
	if _, err := e.startJob(ctx, BaseJob, "locale", req.Target, req.Name); err != nil {
		return "", err
	}
	return "locale " + req.Target + " berjalan — log tampil di halaman ini", nil
}

// ---------- job (di luar sandbox) ----------

func runBaseJob(args []string) error {
	switch {
	case len(args) == 2 && args[0] == "zram":
		if args[1] == "on" {
			return zramOn()
		}
		if args[1] == "off" {
			return zramOff()
		}
	case len(args) == 2 && args[0] == "file":
		if args[1] == "off" {
			return swapFileOff()
		}
		gib, err := strconv.Atoi(args[1])
		if err != nil || gib < SwapMinGiB || gib > SwapMaxGiB {
			return fmt.Errorf("ukuran swapfile tidak sah: %q", args[1])
		}
		return swapFileOn(gib)
	case len(args) == 3 && args[0] == "locale":
		if !ValidLocale(args[1]) || (args[2] != "add" && args[2] != "default") {
			return fmt.Errorf("argumen locale tidak sah")
		}
		return localeJob(args[1], args[2] == "default")
	}
	return fmt.Errorf("job base tidak dikenal: %v", args)
}

func aptInstallOne(pkg string) error {
	step("pasang " + pkg)
	os.Setenv("DEBIAN_FRONTEND", "noninteractive")
	os.Setenv("NEEDRESTART_MODE", "l")
	return aptGet(append(append([]string{}, aptRealOpts...), "install", "--no-install-recommends", pkg)...)
}

func zramOn() error {
	if b, err := os.ReadFile(ZramConf); err == nil && !strings.HasPrefix(string(b), zramMarker) {
		return fmt.Errorf("%s bukan buatan issboard — tidak ditimpa", ZramConf)
	}
	if !fileExists(ZramGenerator) {
		if err := aptInstallOne(zramPkg); err != nil {
			return err
		}
	}
	step("tulis " + ZramConf)
	fmt.Print(zramConfig)
	if err := writeAtomic(ZramConf, []byte(zramConfig), 0o644); err != nil {
		return err
	}
	if err := sh("systemctl", "daemon-reload"); err != nil {
		return err
	}
	step("nyalakan zram")
	if err := sh("systemctl", "restart", zramUnit); err != nil {
		return err
	}
	return sh("swapon", "--show")
}

func zramOff() error {
	step("matikan zram")
	if err := sh("systemctl", "stop", zramUnit); err != nil {
		return fmt.Errorf("%w — isi zram mungkin tidak muat di RAM; config tidak dihapus", err)
	}
	if err := os.Remove(ZramConf); err != nil && !os.IsNotExist(err) {
		return err
	}
	return sh("systemctl", "daemon-reload")
}

func swapFileOn(gib int) error {
	if _, err := os.Lstat(SwapFilePath); err == nil {
		return fmt.Errorf("%s sudah ada", SwapFilePath)
	}
	out, _ := shTee("findmnt", "-n", "-o", "FSTYPE", "--target", "/")
	if why := swapFileWhy(strings.TrimSpace(out)); why != "" {
		return fmt.Errorf("%s", why)
	}
	cleanup := func(err error) error {
		_ = exec.Command("swapoff", SwapFilePath).Run()
		_ = os.Remove(SwapFilePath)
		return err
	}
	step(fmt.Sprintf("buat %s %d GiB", SwapFilePath, gib))
	if err := sh("fallocate", "-l", fmt.Sprintf("%dG", gib), SwapFilePath); err != nil {
		return cleanup(err)
	}
	if err := os.Chmod(SwapFilePath, 0o600); err != nil {
		return cleanup(err)
	}
	if err := sh("mkswap", SwapFilePath); err != nil {
		return cleanup(err)
	}
	if err := sh("swapon", SwapFilePath); err != nil {
		return cleanup(err)
	}
	step("tambahkan ke " + FstabFile)
	b, err := os.ReadFile(FstabFile)
	if err != nil {
		return cleanup(err)
	}
	if out, changed := AddFstabSwap(string(b), SwapFilePath); changed {
		if err := writeAtomic(FstabFile, []byte(out), 0o644); err != nil {
			return cleanup(err)
		}
	}
	return sh("swapon", "--show")
}

func swapFileOff() error {
	step("matikan " + SwapFilePath)
	if b, err := os.ReadFile(ProcSwaps); err == nil {
		for _, d := range ParseSwaps(string(b)) {
			if d.Name == SwapFilePath {
				if err := sh("swapoff", SwapFilePath); err != nil {
					return fmt.Errorf("%w — isinya mungkin tidak muat di RAM; tidak ada yang dihapus", err)
				}
			}
		}
	}
	if b, err := os.ReadFile(FstabFile); err == nil {
		if out, changed := RemoveFstabSwap(string(b), SwapFilePath); changed {
			step("hapus dari " + FstabFile)
			if err := writeAtomic(FstabFile, []byte(out), 0o644); err != nil {
				return err
			}
		}
	}
	if fi, err := os.Lstat(SwapFilePath); err == nil && fi.Mode().IsRegular() {
		step("hapus " + SwapFilePath)
		return os.Remove(SwapFilePath)
	}
	return nil
}

func localeJob(name string, makeDefault bool) error {
	if name != "C.UTF-8" {
		if !fileExists("/usr/sbin/locale-gen") {
			if err := aptInstallOne("locales"); err != nil {
				return err
			}
		}
		if b, err := os.ReadFile(SupportedFile); err == nil && !contains(ParseSupported(string(b)), name) {
			return fmt.Errorf("locale %s tidak didukung sistem ini", name)
		}
		step("buat locale " + name)
		if isUbuntu(osRelease()) {
			if err := sh("locale-gen", name); err != nil {
				return err
			}
		} else {
			b, err := os.ReadFile(LocaleGenFile)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			if out, changed := EnableLocaleGen(string(b), name); changed {
				if err := writeAtomic(LocaleGenFile, []byte(out), 0o644); err != nil {
					return err
				}
			}
			if err := sh("locale-gen"); err != nil {
				return err
			}
		}
	}
	if makeDefault {
		step("jadikan bawaan sistem")
		var err error
		if fileExists("/usr/sbin/update-locale") {
			err = sh("update-locale", "LANG="+name)
		} else {
			err = sh("localectl", "set-locale", "LANG="+name)
		}
		if err != nil {
			return err
		}
		fmt.Println("berlaku untuk login berikutnya; layanan memakainya setelah restart/reboot")
	}
	return nil
}
