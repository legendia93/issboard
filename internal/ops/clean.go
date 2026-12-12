package ops

// Pembersih: APT dan journal (bagian Docker dikerjakan issboard sendiri lewat
// socket Docker — lihat internal/collector/dockerclean.go).
//
// Helper TIDAK menerima nama paket dari luar. apt.autoremove dan apt.purge
// mengerjakan daftar yang dihitung apt/dpkg sendiri pada saat itu juga — yang
// bisa diminta issboard hanyalah "kerjakan yang memang sudah layak dibuang".

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const (
	CleanStatus    = "clean.status"
	AptClean       = "apt.clean"
	AptAutoremove  = "apt.autoremove"
	AptPurge       = "apt.purge"
	JournalVacuum  = "journal.vacuum"
	aptUnit        = "issboard-clean-apt"
	JournalMinSize = int64(50) << 20
	JournalMaxSize = int64(10) << 30
)

// HostClean: keadaan yang bisa dibersihkan di sisi host. Hanya angka dan nama
// paket — tidak ada isi berkas.
type HostClean struct {
	AptCacheBytes int64    `json:"apt_cache_bytes"`
	Autoremove    []string `json:"autoremove"`
	// AutoremoveBytes: perkiraan apt sendiri ("will be freed"); 0 = tidak tahu.
	AutoremoveBytes int64    `json:"autoremove_bytes"`
	Residual        []string `json:"residual"` // status rc: sudah dihapus, config tertinggal
	JournalBytes    int64    `json:"journal_bytes"`
	Kernel          Kernels  `json:"kernel"`
	// AptJob: unit apt yang sedang/baru jalan, dan baris terakhir log-nya.
	AptRunning bool     `json:"apt_running"`
	AptLog     []string `json:"apt_log,omitempty"`
	Errors     []string `json:"errors,omitempty"`
}

type Kernels struct {
	Running   string   `json:"running"`
	Installed []string `json:"installed"`
	// Reboot: ada kernel terpasang yang lebih baru dari yang sedang jalan.
	Reboot bool `json:"reboot"`
}

var (
	freedRe   = regexp.MustCompile(`After this operation, ([0-9.,]+) ?([kMG]?B) disk space will be freed`)
	journalRe = regexp.MustCompile(`take up ([0-9.]+)([BKMGT]?)`)
)

func (e *Executor) cleanStatus(ctx context.Context) (string, error) {
	var h HostClean
	fail := func(what string, err error) { h.Errors = append(h.Errors, what+": "+err.Error()) }

	if out, err := e.Run(ctx, "du", "-sb", "/var/cache/apt"); err != nil {
		fail("cache apt", err)
	} else if f := strings.Fields(out); len(f) > 0 {
		h.AptCacheBytes, _ = strconv.ParseInt(f[0], 10, 64)
	}

	if out, err := e.Run(ctx, "env", "LC_ALL=C", "apt-get", "-s", "autoremove", "--purge"); err != nil {
		fail("apt autoremove", err)
	} else {
		h.Autoremove, h.AutoremoveBytes = parseAutoremove(out)
	}

	if out, err := e.Run(ctx, "dpkg-query", "-W", "-f", "${db:Status-Abbrev} ${Package}\n"); err != nil {
		fail("dpkg", err)
	} else {
		h.Residual, h.Kernel.Installed = parseDpkg(out)
	}
	if out, err := e.Run(ctx, "uname", "-r"); err == nil {
		h.Kernel.Running = strings.TrimSpace(out)
	}
	h.Kernel.Reboot = len(h.Kernel.Installed) > 0 && h.Kernel.Running != "" &&
		compareVersions(h.Kernel.Installed[len(h.Kernel.Installed)-1], h.Kernel.Running) > 0

	if out, err := e.Run(ctx, "journalctl", "--disk-usage"); err != nil {
		fail("journal", err)
	} else {
		h.JournalBytes = parseJournal(out)
	}

	if out, _ := e.Run(ctx, "systemctl", "is-active", aptUnit+".service"); strings.TrimSpace(out) == "active" ||
		strings.TrimSpace(out) == "activating" {
		h.AptRunning = true
	}
	if out, err := e.Run(ctx, "journalctl", "-u", aptUnit+".service", "-n", "12", "-o", "cat", "--no-pager", "--since", "-1d"); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
			if l = strings.TrimSpace(l); l != "" && l != "-- No entries --" {
				h.AptLog = append(h.AptLog, l)
			}
		}
	}

	b, _ := json.Marshal(h)
	return string(b), nil
}

// parseAutoremove membaca `apt-get -s autoremove` (LC_ALL=C): baris "Remv
// paket [versi]" dan perkiraan ruang yang dibebaskan.
func parseAutoremove(out string) ([]string, int64) {
	var pkgs []string
	var freed int64
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "Remv ") || strings.HasPrefix(l, "Purg ") {
			if f := strings.Fields(l); len(f) > 1 && !contains(pkgs, f[1]) {
				pkgs = append(pkgs, f[1])
			}
		}
		if m := freedRe.FindStringSubmatch(l); m != nil {
			v, _ := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
			mult := map[string]float64{"B": 1, "kB": 1e3, "MB": 1e6, "GB": 1e9}[m[2]]
			freed = int64(v * mult)
		}
	}
	return pkgs, freed
}

// parseDpkg memisahkan paket berstatus rc dan versi kernel yang terpasang
// (linux-image-<versi>, bukan paket meta seperti linux-image-amd64).
func parseDpkg(out string) (residual, kernels []string) {
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		st, pkg := f[0], f[1]
		if strings.HasPrefix(st, "rc") {
			residual = append(residual, pkg)
			continue
		}
		if strings.HasPrefix(st, "ii") && strings.HasPrefix(pkg, "linux-image-") {
			v := strings.TrimPrefix(pkg, "linux-image-")
			if v != "" && unicode.IsDigit(rune(v[0])) && !strings.HasSuffix(v, "-dbg") && !strings.HasSuffix(v, "-unsigned") {
				kernels = append(kernels, v)
			}
		}
	}
	sort.Slice(kernels, func(i, j int) bool { return compareVersions(kernels[i], kernels[j]) < 0 })
	return residual, kernels
}

func parseJournal(out string) int64 {
	m := journalRe.FindStringSubmatch(out)
	if m == nil {
		return 0
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	shift := map[string]uint{"": 0, "B": 0, "K": 10, "M": 20, "G": 30, "T": 40}[m[2]]
	return int64(v * float64(int64(1)<<shift))
}

// compareVersions membandingkan potongan angka sebagai angka dan sisanya
// sebagai teks: 6.12.121 > 6.12.113, 6.12.9 < 6.12.10.
func compareVersions(a, b string) int {
	split := func(s string) []string {
		var parts []string
		cur, digit := "", false
		for i, r := range s {
			d := unicode.IsDigit(r)
			if i > 0 && d != digit {
				parts = append(parts, cur)
				cur = ""
			}
			cur += string(r)
			digit = d
		}
		return append(parts, cur)
	}
	pa, pb := split(a), split(b)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, ea := strconv.Atoi(pa[i])
		nb, eb := strconv.Atoi(pb[i])
		if ea == nil && eb == nil {
			if na < nb {
				return -1
			}
			return 1
		}
		return strings.Compare(pa[i], pb[i])
	}
	return len(pa) - len(pb)
}

// aptJob menjalankan apt/dpkg sebagai unit sementara di namespace host, TANPA
// menunggu. Dua alasan:
//   - Helper melihat /var dan /usr hanya-baca (ProtectSystem=strict); apt
//     harus berjalan di luar sandbox itu.
//   - autoremove yang membuang kernel bisa makan lebih dari satu menit
//     (initramfs, grub) — melewati batas waktu satu panggilan helper.
//
// Nama unitnya tetap: systemd menolak menyalakan unit kedua dengan nama yang
// sama selama yang pertama masih jalan, jadi dua dpkg tidak pernah berebut.
func (e *Executor) aptJob(ctx context.Context, what string, cmd ...string) (string, error) {
	if busy := e.aptBusy(ctx, aptUnit); busy != "" {
		return "", fmt.Errorf("%s — tunggu sampai selesai", busy)
	}
	args := append([]string{"--collect", "--quiet", "--unit=" + aptUnit,
		"-E", "DEBIAN_FRONTEND=noninteractive", "-E", "LC_ALL=C"}, cmd...)
	if _, err := e.Run(ctx, "systemd-run", args...); err != nil {
		if strings.Contains(err.Error(), "already") {
			return "", fmt.Errorf("pekerjaan apt sebelumnya masih berjalan — tunggu sampai selesai")
		}
		return "", err
	}
	return what + " berjalan di latar — hasilnya tampil di halaman ini setelah selesai", nil
}

func (e *Executor) aptPurgeResidual(ctx context.Context) (string, error) {
	out, err := e.Run(ctx, "dpkg-query", "-W", "-f", "${db:Status-Abbrev} ${Package}\n")
	if err != nil {
		return "", err
	}
	rc, _ := parseDpkg(out)
	if len(rc) == 0 {
		return "tidak ada sisa config paket", nil
	}
	for _, p := range rc {
		// Nama dari dpkg sendiri, tapi tetap dicek: satu argumen per paket,
		// tidak ada yang berawalan '-'.
		if !pkgRe.MatchString(p) {
			return "", fmt.Errorf("nama paket tak terduga dari dpkg: %q", p)
		}
	}
	return e.aptJob(ctx, fmt.Sprintf("membuang sisa config %d paket", len(rc)), append([]string{"dpkg", "--purge"}, rc...)...)
}

var pkgRe = regexp.MustCompile(`^[a-z0-9][a-z0-9+.:-]+$`)

// journalVacuum memangkas journal sampai ukuran tertentu. Sinkron (cepat), tapi
// tetap lewat systemd-run: /var/log/journal hanya-baca di dalam sandbox helper.
func (e *Executor) journalVacuum(ctx context.Context, size int64) (string, error) {
	if size < JournalMinSize || size > JournalMaxSize {
		return "", fmt.Errorf("target journal harus antara %d MiB dan %d GiB", JournalMinSize>>20, JournalMaxSize>>30)
	}
	out, err := e.Run(ctx, "systemd-run", "--pipe", "--wait", "--collect", "--quiet",
		"--unit=issboard-clean-journal-"+strconv.FormatInt(e.Now().UnixNano(), 36),
		"journalctl", "--vacuum-size="+strconv.FormatInt(size>>20, 10)+"M")
	if err != nil {
		return "", err
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "freed") {
			return strings.TrimSpace(l), nil
		}
	}
	return "journal dipangkas ke " + strconv.FormatInt(size>>20, 10) + " MiB", nil
}
