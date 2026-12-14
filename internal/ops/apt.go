package ops

// Fase 10A — APT lewat halaman kelola: update, upgrade, full-upgrade, cari,
// pasang, hapus, komponen repo Debian, dan pembaruan otomatis.
//
// Semua yang mengubah paket berjalan sebagai SATU job bernama "apt"
// (unit issboard-job-apt): systemd menolak unit kedua dengan nama yang sama,
// jadi dua dpkg dari issboard tidak pernah berebut. Yang lain (Pembersih,
// pemasang ZFS, apt-daily) diperiksa sebelum mulai.
//
// Simulasi (`apt-get -s`) dijalankan DUA kali: di helper sebelum job
// dinyalakan — supaya penolakan langsung terlihat — dan lagi di dalam job,
// tepat sebelum apt sungguhan. Di antara keduanya bisa terjadi `apt update`
// lain; yang menentukan adalah simulasi terakhir, dengan argumen yang persis
// sama dengan yang dijalankan.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	AptStatus = "apt.status"
	AptSearch = "apt.search"
	AptPlan   = "apt.plan"
	AptRun    = "apt.run"
	// AptInfo: versi terpasang & kandidat untuk daftar nama (katalog, fase 12).
	AptInfo = "apt.info"

	// AptJob: nama job (unit issboard-job-apt) untuk semua operasi paket.
	AptJob = "apt"
	// AptMaxPkgs: batas paket per permintaan pasang/hapus.
	AptMaxPkgs = 20
	// AptMaxUpgrade: batas upgrade pilihan — satu daftar "bisa di-upgrade"
	// utuh muat, tapi bukan tak terbatas.
	AptMaxUpgrade = 500
	// AptMaxInfo: batas nama per permintaan apt.info.
	AptMaxInfo = 100
)

// AptProgressFile: baris status terakhir apt-get (APT::Status-Fd) dari job
// apt yang sedang berjalan. Ditulis job (root, di luar sandbox), dibaca
// jobStatus. Tidak dicampur ke log: puluhan baris per paket akan mendorong
// log asli keluar dari batas 300 baris.
var AptProgressFile = "/run/issboard-apt-progress.json"

// AptRoot: akar /etc/apt, /var/lib/apt, /run untuk pembaca APT; diganti di test.
var AptRoot = "/"

func aptPath(p string) string { return filepath.Join(AptRoot, p) }

// Operasi paket. Kelas S semuanya kecuali update (A) dan unattended (B) —
// pembedaan kelas dilakukan issboard (mutate vs mutateS); helper menjaga
// isinya.
var aptOps = map[string]bool{
	"update": true, "upgrade": true, "full-upgrade": true, "install": true, "remove": true,
	"upgrade-some": true, "component": true, "unattended": true, "repo": true,
}

// ValidAptOp: operasi yang dikenal.
func ValidAptOp(op string) bool { return aptOps[op] }

// planOps: operasi yang mengubah daftar paket — selalu disimulasikan dulu.
var planOps = map[string]bool{"upgrade": true, "full-upgrade": true, "install": true, "remove": true, "upgrade-some": true}

func PlanOp(op string) bool { return planOps[op] }

// Komponen Debian yang boleh dinyalakan. Daftar tertutup: bukan URL bebas —
// repo sembarang adalah jalan memasukkan paket bertanda tangan siapa saja.
var aptComponents = []string{"contrib", "non-free", "non-free-firmware"}

func ValidComponent(c string) bool { return contains(aptComponents, c) }

var unattendedModes = map[string]bool{"off": true, "security": true, "all": true}

func ValidUnattended(m string) bool { return unattendedModes[m] }

// ValidPkgName: nama paket Debian (huruf kecil, angka, + . -), opsional
// :arsitektur. Akhiran '-' (di `install`) dan '+' (di `remove`) dibaca apt
// sebagai perintah sebaliknya — ditolak, bukan ditebak maksudnya.
func ValidPkgName(op, p string) error {
	if len(p) > 100 || !pkgRe.MatchString(p) {
		return fmt.Errorf("nama paket tidak sah: %q", p)
	}
	if (op == "install" || op == "upgrade-some") && strings.HasSuffix(p, "-") {
		return fmt.Errorf("nama paket berakhiran '-' berarti hapus bagi apt: %q", p)
	}
	if op == "remove" && strings.HasSuffix(p, "+") {
		return fmt.Errorf("nama paket berakhiran '+' berarti pasang bagi apt: %q — hapus lewat terminal", p)
	}
	return nil
}

// ValidatePkgs: penyaring awal yang sama di issboard dan helper.
func ValidatePkgs(op string, pkgs []string) error {
	switch op {
	case "install", "remove", "upgrade-some":
		if len(pkgs) == 0 {
			return fmt.Errorf("pilih paketnya dulu")
		}
		max := AptMaxPkgs
		if op == "upgrade-some" {
			max = AptMaxUpgrade
		}
		if len(pkgs) > max {
			return fmt.Errorf("paling banyak %d paket sekali jalan", max)
		}
		seen := map[string]bool{}
		for _, p := range pkgs {
			if err := ValidPkgName(op, p); err != nil {
				return err
			}
			if seen[p] {
				return fmt.Errorf("paket %s disebut dua kali", p)
			}
			seen[p] = true
		}
	default:
		if len(pkgs) > 0 {
			return fmt.Errorf("%s tidak menerima nama paket", op)
		}
	}
	return nil
}

// ---------- rencana (simulasi) ----------

// AptPkg: satu baris rencana. From kosong = paket baru.
type AptPkg struct {
	Name     string `json:"name"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Security bool   `json:"security,omitempty"`
}

type AptPlanResult struct {
	Op       string   `json:"op"`
	Packages []string `json:"packages,omitempty"`
	Install  []AptPkg `json:"install"`
	Upgrade  []AptPkg `json:"upgrade"`
	Remove   []AptPkg `json:"remove"`
	// Kept: ditahan `upgrade` karena butuh memasang/menghapus paket lain —
	// full-upgrade yang mengerjakannya.
	Kept []string `json:"kept,omitempty"`
	// Blocked: alasan penolakan. Tidak kosong = job tidak akan jalan.
	Blocked  []string `json:"blocked,omitempty"`
	Download string   `json:"download,omitempty"`
	Space    string   `json:"space,omitempty"`
}

// aptArgs: argumen operasi — SAMA untuk simulasi dan untuk yang sungguhan.
func aptArgs(op string, pkgs []string) []string {
	switch op {
	case "upgrade":
		// Seperti `apt upgrade`: boleh memasang dependensi baru, tidak
		// pernah menghapus.
		return []string{"upgrade", "--with-new-pkgs"}
	case "full-upgrade":
		return []string{"dist-upgrade"}
	case "install":
		return append([]string{"install"}, pkgs...)
	case "remove":
		return append([]string{"remove"}, pkgs...)
	case "upgrade-some":
		// Upgrade pilihan: --only-upgrade tidak pernah memasang paket yang
		// belum ada (selain dependensi baru); yang belum terpasang ditolak
		// lebih dulu oleh pkgsInstalled.
		return append([]string{"install", "--only-upgrade"}, pkgs...)
	}
	return nil
}

// aptRealOpts: tanpa dialog (unit tidak punya terminal), berkas config yang
// sudah disunting tidak ditimpa, dan kunci dpkg yang sibuk = gagal saat itu
// juga, bukan menunggu diam-diam. Tanpa --allow-remove-essential: apt
// sendiri menolak menghapus paket Essential tanpa jawaban interaktif.
var aptRealOpts = []string{"-y", "-o", "Dpkg::Options::=--force-confdef", "-o", "Dpkg::Options::=--force-confold",
	"-o", "DPkg::Lock::Timeout=0"}

var (
	instRe     = regexp.MustCompile(`^Inst (\S+) (?:\[([^\]]+)\] )?\((\S+)(.*)\)`)
	remvRe     = regexp.MustCompile(`^(?:Remv|Purg) (\S+)(?: \[([^\]]+)\])?`)
	downloadRe = regexp.MustCompile(`^Need to get (.+?) of archives`)
	spaceRe    = regexp.MustCompile(`^After this operation, (.+)\.$`)
)

// parsePlan membaca `apt-get -s` (LC_ALL=C).
func parsePlan(op string, pkgs []string, out string) AptPlanResult {
	p := AptPlanResult{Op: op, Packages: pkgs, Install: []AptPkg{}, Upgrade: []AptPkg{}, Remove: []AptPkg{}}
	kept := false
	for _, l := range strings.Split(out, "\n") {
		if kept {
			if strings.HasPrefix(l, " ") {
				p.Kept = append(p.Kept, strings.Fields(l)...)
				continue
			}
			kept = false
		}
		switch {
		case strings.HasPrefix(l, "The following packages have been kept back"):
			kept = true
		case strings.HasPrefix(l, "Inst "):
			m := instRe.FindStringSubmatch(l)
			if m == nil {
				continue
			}
			pk := AptPkg{Name: m[1], From: m[2], To: m[3], Security: strings.Contains(m[4], "-security") || strings.Contains(m[4], "Debian-Security")}
			if pk.From == "" {
				p.Install = append(p.Install, pk)
			} else {
				p.Upgrade = append(p.Upgrade, pk)
			}
		case strings.HasPrefix(l, "Remv ") || strings.HasPrefix(l, "Purg "):
			if m := remvRe.FindStringSubmatch(l); m != nil {
				p.Remove = append(p.Remove, AptPkg{Name: m[1], From: m[2]})
			}
		default:
			if m := downloadRe.FindStringSubmatch(l); m != nil {
				p.Download = m[1]
			} else if m := spaceRe.FindStringSubmatch(l); m != nil {
				p.Space = m[1]
			}
		}
	}
	return p
}

// protectedPkgs: tidak pernah boleh ikut terhapus dari halaman ini — tanpa
// mereka server tanpa layar tidak terjangkau lagi, atau kehilangan alasan
// issboard ada di sana. Satu `apt remove` yang menarik ikut openssh-server
// adalah perjalanan ke lokasi.
var protectedPkgs = map[string]string{
	"openssh-server":  "jalan masuk SSH",
	"zfsutils-linux":  "ZFS",
	"zfs-dkms":        "modul ZFS",
	"issboard":        "issboard sendiri",
	"ifupdown":        "jaringan",
	"network-manager": "jaringan",
	"netplan.io":      "jaringan",
	"cloudflared":     "jalan masuk lewat Cloudflare Tunnel",
	"tailscale":       "jalan masuk lewat Tailscale",
}

func protectedWhy(name, runningKernel string) string {
	if why, ok := protectedPkgs[name]; ok {
		return why
	}
	if strings.HasPrefix(name, "docker") {
		return "Docker"
	}
	if runningKernel != "" && name == "linux-image-"+runningKernel {
		return "kernel yang sedang berjalan"
	}
	return ""
}

func baseName(p string) string {
	n, _, _ := strings.Cut(p, ":")
	return n
}

// aptPlan: validasi + simulasi + pagar. Dipakai helper (sebelum job) dan
// job (tepat sebelum apt sungguhan).
func (e *Executor) aptPlan(ctx context.Context, op string, pkgs []string) (AptPlanResult, error) {
	if !PlanOp(op) {
		return AptPlanResult{}, fmt.Errorf("operasi apt tidak dikenal: %q", op)
	}
	if err := ValidatePkgs(op, pkgs); err != nil {
		return AptPlanResult{}, err
	}
	switch op {
	case "install":
		if err := e.pkgsInstallable(ctx, pkgs); err != nil {
			return AptPlanResult{}, err
		}
	case "remove", "upgrade-some":
		if err := e.pkgsInstalled(ctx, pkgs); err != nil {
			return AptPlanResult{}, err
		}
	}
	out, err := e.Run(ctx, "env", append([]string{"LC_ALL=C", "apt-get", "-s", "-o", "Debug::NoLocking=1"}, aptArgs(op, pkgs)...)...)
	if err != nil {
		return AptPlanResult{}, fmt.Errorf("simulasi apt gagal: %w", err)
	}
	p := parsePlan(op, pkgs, out)
	p.Blocked = e.blockedRemovals(ctx, p.Remove)
	return p, nil
}

// blockedRemovals memeriksa SETIAP paket yang akan terhapus — termasuk yang
// tertarik ikut karena dependensi, bukan cuma yang diminta.
func (e *Executor) blockedRemovals(ctx context.Context, rm []AptPkg) []string {
	if len(rm) == 0 {
		return nil
	}
	kernel, _ := e.Run(ctx, "uname", "-r")
	kernel = strings.TrimSpace(kernel)
	var names []string
	for _, r := range rm {
		names = append(names, baseName(r.Name))
	}
	// dpkg-query keluar non-nol bila ada nama yang tidak dikenal, tapi
	// tetap mencetak yang dikenal — keluarannya tetap dipakai.
	out, _ := e.Run(ctx, "dpkg-query", append([]string{"-W", "-f", "${Package}\t${Essential}\t${Priority}\n"}, names...)...)
	meta := map[string][2]string{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\t")
		if len(f) == 3 {
			meta[f[0]] = [2]string{f[1], f[2]}
		}
	}
	var why []string
	for _, n := range names {
		switch {
		case protectedWhy(n, kernel) != "":
			why = append(why, n+": "+protectedWhy(n, kernel)+" — tidak dihapus dari halaman ini")
		case meta[n][0] == "yes":
			why = append(why, n+": paket Essential")
		case meta[n][1] == "required":
			why = append(why, n+": Priority required")
		}
	}
	return why
}

// pkgsInstallable: tiap nama harus punya kandidat di apt-cache policy —
// daftar-putih dari sistem, bukan regex.
func (e *Executor) pkgsInstallable(ctx context.Context, pkgs []string) error {
	out, _ := e.Run(ctx, "env", append([]string{"LC_ALL=C", "apt-cache", "policy"}, pkgs...)...)
	pol := parsePolicy(out)
	for _, p := range pkgs {
		v, ok := pol[p]
		switch {
		case !ok:
			return fmt.Errorf("paket %s tidak ada di daftar paket — perbarui daftar dulu, atau periksa namanya", p)
		case v[1] == "(none)" || v[1] == "":
			return fmt.Errorf("paket %s tidak punya versi yang bisa dipasang (paket virtual atau repo-nya belum aktif)", p)
		case v[0] == v[1]:
			return fmt.Errorf("paket %s sudah terpasang (versi %s)", p, v[0])
		}
	}
	return nil
}

// parsePolicy: nama → [Installed, Candidate].
func parsePolicy(out string) map[string][2]string {
	m := map[string][2]string{}
	cur := ""
	for _, l := range strings.Split(out, "\n") {
		if !strings.HasPrefix(l, " ") && strings.HasSuffix(l, ":") {
			cur = strings.TrimSuffix(l, ":")
			m[cur] = [2]string{}
			continue
		}
		t := strings.TrimSpace(l)
		if cur == "" {
			continue
		}
		v := m[cur]
		if s, ok := strings.CutPrefix(t, "Installed: "); ok {
			v[0] = s
		} else if s, ok := strings.CutPrefix(t, "Candidate: "); ok {
			v[1] = s
		}
		m[cur] = v
	}
	return m
}

// installedSet: nama paket berstatus ii (terpasang penuh) di antara names.
func (e *Executor) installedSet(ctx context.Context, names []string) map[string]string {
	out, _ := e.Run(ctx, "dpkg-query", append([]string{"-W", "-f", "${db:Status-Abbrev}\t${Package}\t${Version}\n"}, names...)...)
	m := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\t")
		if len(f) == 3 && strings.HasPrefix(f[0], "ii") {
			m[f[1]] = f[2]
		}
	}
	return m
}

func (e *Executor) pkgsInstalled(ctx context.Context, pkgs []string) error {
	ins := e.installedSet(ctx, pkgs)
	for _, p := range pkgs {
		if _, ok := ins[baseName(p)]; !ok {
			if _, ok := ins[p]; !ok {
				return fmt.Errorf("paket %s tidak terpasang", p)
			}
		}
	}
	return nil
}

// ---------- info (katalog) ----------

// AptVer: versi satu paket. Installed kosong = belum terpasang; Candidate
// kosong = tidak ada di daftar paket (repo belum aktif, atau belum update).
type AptVer struct {
	Installed string `json:"installed,omitempty"`
	Candidate string `json:"candidate,omitempty"`
}

// aptInfo: versi untuk daftar nama tertutup (katalog di issboard). Hanya
// baca: dpkg-query dan apt-cache policy, tanpa kunci.
func (e *Executor) aptInfo(ctx context.Context, names []string) (string, error) {
	if len(names) == 0 || len(names) > AptMaxInfo {
		return "", fmt.Errorf("apt.info: 1–%d nama paket", AptMaxInfo)
	}
	for _, n := range names {
		if err := ValidPkgName("info", n); err != nil {
			return "", err
		}
	}
	ins := e.installedSet(ctx, names)
	pol, _ := e.Run(ctx, "env", append([]string{"LC_ALL=C", "apt-cache", "policy"}, names...)...)
	pm := parsePolicy(pol)
	out := map[string]AptVer{}
	for _, n := range names {
		v := AptVer{Installed: ins[n]}
		if c := pm[n][1]; c != "(none)" {
			v.Candidate = c
		}
		out[n] = v
	}
	b, _ := json.Marshal(map[string]any{"pkgs": out})
	return string(b), nil
}

// ---------- cari ----------

type AptHit struct {
	Name      string `json:"name"`
	Desc      string `json:"desc"`
	Installed string `json:"installed,omitempty"`
	Candidate string `json:"candidate,omitempty"`
}

var searchRe = regexp.MustCompile(`^[a-z0-9][a-z0-9+.\- ]{1,59}$`)

// ValidSearch: satu atau beberapa kata (semuanya harus cocok), huruf kecil.
func ValidSearch(q string) error {
	if !searchRe.MatchString(q) {
		return fmt.Errorf("kata kunci: 2–60 huruf kecil, angka, + . - atau spasi")
	}
	for _, w := range strings.Fields(q) {
		if w[0] == '-' {
			return fmt.Errorf("kata kunci tidak boleh diawali '-'")
		}
	}
	return nil
}

const searchLimit = 40

func (e *Executor) aptSearch(ctx context.Context, q string) (string, error) {
	q = strings.TrimSpace(strings.ToLower(q))
	if err := ValidSearch(q); err != nil {
		return "", err
	}
	out, err := e.Run(ctx, "env", append([]string{"LC_ALL=C", "apt-cache", "search", "--"}, strings.Fields(q)...)...)
	if err != nil {
		return "", err
	}
	hits := parseSearch(out, strings.Fields(q)[0])
	if len(hits) > searchLimit {
		hits = hits[:searchLimit]
	}
	if len(hits) > 0 {
		var names []string
		for _, h := range hits {
			names = append(names, h.Name)
		}
		ins := e.installedSet(ctx, names)
		pol, _ := e.Run(ctx, "env", append([]string{"LC_ALL=C", "apt-cache", "policy"}, names...)...)
		pm := parsePolicy(pol)
		for i := range hits {
			hits[i].Installed = ins[hits[i].Name]
			if c := pm[hits[i].Name][1]; c != "(none)" {
				hits[i].Candidate = c
			}
		}
	}
	b, _ := json.Marshal(map[string]any{"hits": hits, "more": strings.Count(out, "\n") > searchLimit})
	return string(b), nil
}

// parseSearch: "nama - deskripsi". Urutan: nama persis, nama berawalan kata
// pertama, nama memuatnya, baru yang cocok di deskripsi saja.
func parseSearch(out, first string) []AptHit {
	hits := []AptHit{}
	for _, l := range strings.Split(out, "\n") {
		n, d, ok := strings.Cut(l, " - ")
		if !ok || !pkgRe.MatchString(n) {
			continue
		}
		hits = append(hits, AptHit{Name: n, Desc: d})
	}
	rank := func(h AptHit) int {
		switch {
		case h.Name == first:
			return 0
		case strings.HasPrefix(h.Name, first):
			return 1
		case strings.Contains(h.Name, first):
			return 2
		}
		return 3
	}
	sort.SliceStable(hits, func(i, j int) bool {
		ri, rj := rank(hits[i]), rank(hits[j])
		if ri != rj {
			return ri < rj
		}
		if ri < 3 && len(hits[i].Name) != len(hits[j].Name) {
			return len(hits[i].Name) < len(hits[j].Name)
		}
		return hits[i].Name < hits[j].Name
	})
	return hits
}

// ---------- keadaan ----------

type Unattended struct {
	Installed bool `json:"installed"`
	Enabled   bool `json:"enabled"`
	// Mode: security | all bila diatur issboard; "" = aturan bawaan distro.
	Mode string `json:"mode,omitempty"`
}

type AptComponent struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
}

type AptState struct {
	Distro     string     `json:"distro"`
	Debian     bool       `json:"debian"`
	Updated    *time.Time `json:"updated,omitempty"`
	Upgradable []AptPkg   `json:"upgradable"`
	// New: dependensi baru yang ikut terpasang saat upgrade.
	New      []AptPkg `json:"new"`
	Kept     []string `json:"kept,omitempty"`
	Security int      `json:"security"`
	Reboot   bool     `json:"reboot"`
	// RebootPkgs: paket yang meminta reboot (/run/reboot-required.pkgs).
	RebootPkgs []string       `json:"reboot_pkgs,omitempty"`
	Unattended Unattended     `json:"unattended"`
	Components []AptComponent `json:"components,omitempty"`
	// Busy: pekerjaan apt lain yang sedang memegang dpkg.
	Busy   string   `json:"busy,omitempty"`
	Errors []string `json:"errors,omitempty"`
}

func (e *Executor) aptStatus(ctx context.Context) (string, error) {
	osr := osReleaseAt(aptPath("etc/os-release"))
	st := AptState{Distro: osr["PRETTY_NAME"], Debian: isDebian(osr), Upgradable: []AptPkg{}, New: []AptPkg{}}

	if out, err := e.Run(ctx, "env", "LC_ALL=C", "apt-get", "-s", "-o", "Debug::NoLocking=1", "upgrade", "--with-new-pkgs"); err != nil {
		st.Errors = append(st.Errors, "simulasi upgrade: "+err.Error())
	} else {
		p := parsePlan("upgrade", nil, out)
		st.Upgradable, st.New, st.Kept = p.Upgrade, p.Install, p.Kept
		for _, u := range p.Upgrade {
			if u.Security {
				st.Security++
			}
		}
	}
	st.Updated = listsUpdated(aptPath("var/lib/apt/lists"))

	if _, err := os.Stat(aptPath("run/reboot-required")); err == nil {
		st.Reboot = true
		if b, err := os.ReadFile(aptPath("run/reboot-required.pkgs")); err == nil {
			for _, p := range strings.Fields(string(b)) {
				if !contains(st.RebootPkgs, p) {
					st.RebootPkgs = append(st.RebootPkgs, p)
				}
			}
		}
	}

	st.Unattended.Installed = e.installedSet(ctx, []string{"unattended-upgrades"})["unattended-upgrades"] != ""
	if out, err := e.Run(ctx, "apt-config", "dump"); err == nil {
		st.Unattended.Enabled = st.Unattended.Installed && aptConfigOn(out, "APT::Periodic::Unattended-Upgrade")
	}
	if b, err := os.ReadFile(aptPath(unattendedConfFile)); err == nil {
		if m := regexp.MustCompile(`mode=(\w+)`).FindSubmatch(b); m != nil {
			st.Unattended.Mode = string(m[1])
		}
	}

	if st.Debian {
		on := debComponentsOn()
		for _, c := range aptComponents {
			if c == "non-free-firmware" && debianMajor(osr) > 0 && debianMajor(osr) < 12 {
				continue // baru ada sejak Debian 12
			}
			st.Components = append(st.Components, AptComponent{Name: c, On: on[c]})
		}
	}
	st.Busy = e.aptBusy(ctx, "")

	b, _ := json.Marshal(st)
	return string(b), nil
}

func osReleaseAt(path string) map[string]string {
	m := map[string]string{}
	b, _ := os.ReadFile(path)
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(l, "=")
		if ok {
			m[k] = strings.Trim(v, `"`)
		}
	}
	return m
}

func isDebian(osr map[string]string) bool {
	return osr["ID"] == "debian" || (strings.Contains(osr["ID_LIKE"], "debian") && !isUbuntu(osr))
}

func isUbuntu(osr map[string]string) bool {
	return osr["ID"] == "ubuntu" || strings.Contains(osr["ID_LIKE"], "ubuntu")
}

func debianMajor(osr map[string]string) int {
	if osr["ID"] != "debian" {
		return 0
	}
	n, _ := strconv.Atoi(strings.Split(osr["VERSION_ID"], ".")[0])
	return n
}

// listsUpdated: waktu `apt update` terakhir yang berhasil mengambil sesuatu —
// berkas Release terbaru di /var/lib/apt/lists.
func listsUpdated(dir string) *time.Time {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var last time.Time
	for _, en := range ents {
		n := en.Name()
		if !strings.HasSuffix(n, "_InRelease") && !strings.HasSuffix(n, "_Release") {
			continue
		}
		if fi, err := en.Info(); err == nil && fi.ModTime().After(last) {
			last = fi.ModTime()
		}
	}
	if last.IsZero() {
		return nil
	}
	return &last
}

// aptConfigOn: nilai `apt-config dump` untuk kunci itu bukan "0"/"false".
func aptConfigOn(dump, key string) bool {
	val := ""
	for _, l := range strings.Split(dump, "\n") {
		if v, ok := strings.CutPrefix(l, key+" "); ok {
			val = strings.Trim(strings.TrimSuffix(strings.TrimSpace(v), ";"), `"`)
		}
	}
	return val != "" && val != "0" && val != "false"
}

// debSourceFiles: berkas sumber utama Debian (bukan pihak ketiga).
func debSourceFiles() []string {
	return []string{aptPath("etc/apt/sources.list.d/debian.sources"), aptPath("etc/apt/sources.list")}
}

// debComponentsOn: komponen yang aktif di entri Debian yang memuat "main".
func debComponentsOn() map[string]bool {
	on := map[string]bool{}
	for _, f := range debSourceFiles() {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, words := range sourceComponents(string(b), strings.HasSuffix(f, ".sources")) {
			if contains(words, "main") {
				for _, w := range words {
					on[w] = true
				}
			}
		}
	}
	return on
}

// sourceComponents: daftar komponen per entri yang tidak dikomentari.
func sourceComponents(src string, deb822 bool) [][]string {
	var out [][]string
	for _, l := range strings.Split(src, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") {
			continue
		}
		if deb822 {
			if v, ok := strings.CutPrefix(t, "Components:"); ok {
				out = append(out, strings.Fields(v))
			}
		} else if strings.HasPrefix(t, "deb ") || strings.HasPrefix(t, "deb-src ") {
			f := strings.Fields(t)
			// deb [opsi] URI suite komponen…
			i := 1
			if i < len(f) && strings.HasPrefix(f[i], "[") {
				for i < len(f) && !strings.HasSuffix(f[i], "]") {
					i++
				}
				i++
			}
			if i+2 <= len(f) {
				out = append(out, f[i+2:])
			}
		}
	}
	return out
}

// aptBusy: pekerjaan lain yang memegang (atau akan memegang) kunci dpkg.
// except: nama unit milik pemanggil sendiri, tidak dihitung.
func (e *Executor) aptBusy(ctx context.Context, except string) string {
	units := []struct{ unit, what string }{
		{JobPrefix + AptJob + ".service", "pekerjaan APT sebelumnya"},
		{aptUnit + ".service", "Pembersih APT"},
		{JobPrefix + "zfs-install.service", "pemasangan ZFS"},
		{JobPrefix + DockerJob + ".service", "pemasangan Docker"},
		{JobPrefix + "backup-init.service", "penyiapan backup (memasang restic)"},
		{JobPrefix + BaseJob + ".service", "penyiapan swap/locale"},
		{"apt-daily.service", "apt-daily (pembaruan daftar otomatis)"},
		{"apt-daily-upgrade.service", "apt-daily-upgrade (pembaruan otomatis)"},
		{"unattended-upgrades.service", "unattended-upgrades"},
	}
	for _, u := range units {
		if u.unit == except+".service" {
			continue
		}
		out, _ := e.Run(ctx, "systemctl", "show", u.unit, "-p", "ActiveState", "-p", "SubState")
		// unattended-upgrades.service hanya "active" sepanjang hidup mesin
		// (menunggu shutdown); yang menahan dpkg adalah yang sedang start.
		if strings.Contains(out, "ActiveState=activating") || strings.Contains(out, "ActiveState=deactivating") ||
			(u.unit != "unattended-upgrades.service" && strings.Contains(out, "SubState=running")) {
			return u.what + " sedang berjalan"
		}
	}
	return ""
}

// ---------- menyalakan job ----------

// aptRun: semua operasi paket. Argumen job dirakit di sini dari nilai yang
// sudah lolos validasi, dan divalidasi lagi oleh job sendiri.
func (e *Executor) aptRun(ctx context.Context, req Request) (string, error) {
	op := req.Target
	if !ValidAptOp(op) {
		return "", fmt.Errorf("operasi apt tidak dikenal: %q", op)
	}
	if busy := e.aptBusy(ctx, ""); busy != "" {
		return "", fmt.Errorf("%s — tunggu sampai selesai", busy)
	}
	args := []string{op}
	switch {
	case PlanOp(op):
		p, err := e.aptPlan(ctx, op, req.Packages)
		if err != nil {
			return "", err
		}
		if len(p.Blocked) > 0 {
			return "", fmt.Errorf("ditolak: %s", strings.Join(p.Blocked, "; "))
		}
		if len(p.Install)+len(p.Upgrade)+len(p.Remove) == 0 {
			return "tidak ada yang perlu dikerjakan", nil
		}
		args = append(args, req.Packages...)
	case op == "component":
		if !isDebian(osReleaseAt(aptPath("etc/os-release"))) {
			return "", fmt.Errorf("komponen repo hanya untuk Debian")
		}
		if !ValidComponent(req.Name) {
			return "", fmt.Errorf("komponen tidak dikenal: %q (boleh: %s)", req.Name, strings.Join(aptComponents, ", "))
		}
		args = append(args, req.Name)
	case op == "repo":
		r := VendorRepoByID(req.Name)
		if r == nil {
			return "", fmt.Errorf("repo tidak dikenal: %q", req.Name)
		}
		if vendorRepoPresent(*r) {
			return "", fmt.Errorf("repo %s sudah ada di sumber APT — perbarui daftar paket saja", r.Name)
		}
		osr := osReleaseAt(aptPath("etc/os-release"))
		if !isDebian(osr) && !isUbuntu(osr) {
			return "", fmt.Errorf("repo %s hanya untuk Debian dan Ubuntu", r.Name)
		}
		args = append(args, r.ID)
	case op == "unattended":
		if !ValidUnattended(req.Name) {
			return "", fmt.Errorf("mode pembaruan otomatis tidak dikenal: %q", req.Name)
		}
		if _, err := unattendedConf(osReleaseAt(aptPath("etc/os-release")), req.Name); err != nil && req.Name != "off" {
			return "", err
		}
		args = append(args, req.Name)
	}
	if _, err := e.startJob(ctx, AptJob, args...); err != nil {
		return "", err
	}
	return "apt " + strings.Join(args, " ") + " berjalan — log tampil di halaman ini", nil
}

// ---------- job (di luar sandbox, sebagai root) ----------

// runAptJob: `issboard-helper job apt <op> [arg…]`.
func runAptJob(args []string) error {
	if len(args) == 0 || !ValidAptOp(args[0]) {
		return fmt.Errorf("operasi apt tidak dikenal: %v", args)
	}
	op, rest := args[0], args[1:]
	fmt.Printf("apt %s %s\n", op, strings.Join(rest, " "))
	// needrestart (Ubuntu) bawaannya me-restart layanan sendiri — termasuk
	// Docker, yang ikut menghentikan semua container. Cukup didaftar.
	os.Setenv("NEEDRESTART_MODE", "l")
	os.Setenv("APT_LISTCHANGES_FRONTEND", "none")
	ctx := context.Background()

	switch {
	case op == "update":
		return aptUpdate()
	case PlanOp(op):
		e := NewExecutor()
		step("simulasi ulang, tepat sebelum dijalankan")
		p, err := e.aptPlan(ctx, op, rest)
		if err != nil {
			return err
		}
		if len(p.Blocked) > 0 {
			return fmt.Errorf("ditolak: %s", strings.Join(p.Blocked, "; "))
		}
		fmt.Printf("dipasang baru %d · di-upgrade %d · dihapus %d\n", len(p.Install), len(p.Upgrade), len(p.Remove))
		step("apt-get " + strings.Join(aptArgs(op, rest), " "))
		if err := aptGetProgress(append(append([]string{}, aptRealOpts...), aptArgs(op, rest)...)...); err != nil {
			return err
		}
		if _, err := os.Stat(aptPath("run/reboot-required")); err == nil {
			fmt.Println("\n⚠ paket baru meminta reboot — jadwalkan dari bagian Reboot")
		}
		return nil
	case op == "component":
		if len(rest) != 1 || !ValidComponent(rest[0]) {
			return fmt.Errorf("komponen tidak dikenal: %v", rest)
		}
		step("menyalakan komponen " + rest[0])
		changed, err := enableComponent(rest[0])
		if err != nil {
			return err
		}
		if len(changed) == 0 {
			fmt.Println(rest[0] + " sudah aktif")
		}
		for _, f := range changed {
			fmt.Printf("ditambahkan ke %s (cadangan: %s.issboard-bak)\n", f, f)
		}
		return aptUpdate()
	case op == "repo":
		if len(rest) != 1 || VendorRepoByID(rest[0]) == nil {
			return fmt.Errorf("repo tidak dikenal: %v", rest)
		}
		r := *VendorRepoByID(rest[0])
		if vendorRepoPresent(r) {
			fmt.Println("repo " + r.Name + " sudah ada di sumber APT")
		} else if err := addVendorRepo(r, osReleaseAt(aptPath("etc/os-release"))); err != nil {
			return err
		}
		return aptUpdate()
	case op == "unattended":
		if len(rest) != 1 || !ValidUnattended(rest[0]) {
			return fmt.Errorf("mode tidak dikenal: %v", rest)
		}
		return setUnattended(rest[0])
	}
	return fmt.Errorf("operasi apt tidak dikenal: %q", op)
}

var aptFailRe = regexp.MustCompile(`^(Err:|W: Failed to fetch|E: Failed to fetch|W: GPG error|E: The repository|W: The repository|E: Release file)`)

func aptUpdate() error {
	step("apt-get update")
	out, err := shTee("apt-get", "-o", "DPkg::Lock::Timeout=0", "update")
	var bad []string
	for _, l := range strings.Split(out, "\n") {
		if aptFailRe.MatchString(l) {
			bad = append(bad, l)
		}
	}
	if len(bad) > 0 {
		fmt.Println("\n⚠ repo yang gagal:")
		for _, l := range bad {
			fmt.Println("  " + l)
		}
	}
	return lockHint(out, err)
}

// AptProgress: baris status apt-get yang terakhir, untuk bilah progres.
// Phase: download | install. Percent: seluruh fase itu (bukan per paket).
type AptProgress struct {
	Phase   string  `json:"phase"`
	Percent float64 `json:"percent"`
	Pkg     string  `json:"pkg,omitempty"`
	Msg     string  `json:"msg,omitempty"`
}

// parseStatusLine: "dlstatus:1:12.5:Retrieving file 1 of 4" atau
// "pmstatus:openssl:37.5:Unpacking openssl". Baris lain → ok=false.
func parseStatusLine(l string) (AptProgress, bool) {
	f := strings.SplitN(strings.TrimSpace(l), ":", 4)
	if len(f) != 4 {
		return AptProgress{}, false
	}
	pct, err := strconv.ParseFloat(f[2], 64)
	if err != nil {
		return AptProgress{}, false
	}
	switch f[0] {
	case "dlstatus":
		return AptProgress{Phase: "download", Percent: pct, Msg: f[3]}, true
	case "pmstatus":
		return AptProgress{Phase: "install", Percent: pct, Pkg: f[1], Msg: f[3]}, true
	}
	return AptProgress{}, false
}

// aptGetProgress: aptGet dengan APT::Status-Fd=3 — fd 3 pipe yang dibaca
// di sini; baris terakhir ditulis ke AptProgressFile (ganti atomik). Berkas
// dihapus lagi begitu apt-get selesai.
func aptGetProgress(args ...string) error {
	pr, pw, err := os.Pipe()
	if err != nil {
		return aptGet(args...)
	}
	_ = os.Remove(AptProgressFile)
	defer os.Remove(AptProgressFile)
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			if p, ok := parseStatusLine(sc.Text()); ok {
				b, _ := json.Marshal(p)
				tmp := AptProgressFile + ".tmp"
				if os.WriteFile(tmp, b, 0o644) == nil {
					_ = os.Rename(tmp, AptProgressFile)
				}
			}
		}
	}()
	full := append([]string{"-o", "APT::Status-Fd=3"}, args...)
	fmt.Printf("$ apt-get %s\n", strings.Join(args, " "))
	var buf bytes.Buffer
	c := exec.Command("apt-get", full...)
	w := io.MultiWriter(os.Stdout, &buf)
	c.Stdout, c.Stderr = w, w
	c.ExtraFiles = []*os.File{pw}
	err = c.Start()
	pw.Close() // salinan milik anak tetap terbuka; EOF begitu apt-get selesai
	if err == nil {
		err = c.Wait()
	}
	pr.Close()
	<-done
	return lockHint(buf.String(), err)
}

// readAptProgress: progres job apt yang sedang berjalan; nil bila tidak ada.
func readAptProgress() *AptProgress {
	b, err := os.ReadFile(AptProgressFile)
	if err != nil {
		return nil
	}
	var p AptProgress
	if json.Unmarshal(b, &p) != nil {
		return nil
	}
	return &p
}

func aptGet(args ...string) error {
	out, err := shTee("apt-get", args...)
	return lockHint(out, err)
}

// lockHint: kunci dpkg yang dipegang proses lain dilaporkan dengan jelas.
func lockHint(out string, err error) error {
	if err != nil && (strings.Contains(out, "Could not get lock") || strings.Contains(out, "Unable to acquire the dpkg frontend lock")) {
		return fmt.Errorf("dpkg sedang dipakai proses lain (lihat baris di atas: biasanya unattended-upgrades atau apt di terminal) — coba lagi beberapa menit lagi")
	}
	return err
}

// shTee: seperti sh, sambil menyimpan keluarannya untuk dibaca.
func shTee(name string, args ...string) (string, error) {
	fmt.Printf("$ %s %s\n", name, strings.Join(args, " "))
	var buf bytes.Buffer
	c := exec.Command(name, args...)
	w := io.MultiWriter(os.Stdout, &buf)
	c.Stdout, c.Stderr = w, w
	err := c.Run()
	return buf.String(), err
}

// ---------- pembaruan otomatis ----------

// Dua berkas milik issboard, dibaca apt SETELAH milik paket: nilai tunggal
// yang belakangan menang, dan daftar asal dikosongkan dulu dengan #clear.
// Berkas 50unattended-upgrades milik paket tidak pernah disunting.
const (
	autoUpgradesFile   = "etc/apt/apt.conf.d/21issboard-auto-upgrades"
	unattendedConfFile = "etc/apt/apt.conf.d/52issboard-unattended"
)

// unattendedConf: isi 52issboard-unattended untuk distro itu. ${distro_*}
// diisi unattended-upgrades sendiri saat jalan.
func unattendedConf(osr map[string]string, mode string) (string, error) {
	var pats []string
	switch {
	case isUbuntu(osr):
		pats = []string{"origin=Ubuntu,archive=${distro_codename}-security"}
		if mode == "all" {
			pats = append(pats, "origin=Ubuntu,archive=${distro_codename}", "origin=Ubuntu,archive=${distro_codename}-updates")
		}
	case isDebian(osr):
		pats = []string{"origin=Debian,codename=${distro_codename}-security,label=Debian-Security",
			"origin=Debian,codename=${distro_codename},label=Debian-Security"}
		if mode == "all" {
			pats = append(pats, "origin=Debian,codename=${distro_codename},label=Debian",
				"origin=Debian,codename=${distro_codename}-updates,label=Debian")
		}
	default:
		return "", fmt.Errorf("pembaruan otomatis belum dikenal untuk distro %q", osr["ID"])
	}
	var b strings.Builder
	fmt.Fprintf(&b, "// Ditulis issboard (mode=%s). Hapus berkas ini untuk kembali ke aturan bawaan distro.\n", mode)
	b.WriteString("#clear Unattended-Upgrade::Allowed-Origins;\n#clear Unattended-Upgrade::Origins-Pattern;\n")
	b.WriteString("Unattended-Upgrade::Origins-Pattern {\n")
	for _, p := range pats {
		fmt.Fprintf(&b, "\t\"%s\";\n", p)
	}
	b.WriteString("};\n")
	return b.String(), nil
}

func setUnattended(mode string) error {
	osr := osReleaseAt(aptPath("etc/os-release"))
	if mode == "off" {
		step("mematikan pembaruan otomatis")
		if err := writeAtomic(aptPath(autoUpgradesFile), []byte("// Ditulis issboard.\nAPT::Periodic::Unattended-Upgrade \"0\";\n"), 0o644); err != nil {
			return err
		}
		if err := os.Remove(aptPath(unattendedConfFile)); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else {
		conf, err := unattendedConf(osr, mode)
		if err != nil {
			return err
		}
		if _, err := exec.LookPath("unattended-upgrade"); err != nil {
			step("memasang unattended-upgrades")
			if err := aptGet(append(append([]string{}, aptRealOpts...), "install", "unattended-upgrades")...); err != nil {
				return err
			}
		}
		step("menulis aturan: " + map[string]string{"security": "pembaruan keamanan saja", "all": "semua pembaruan stabil"}[mode])
		if err := writeAtomic(aptPath(autoUpgradesFile), []byte("// Ditulis issboard.\nAPT::Periodic::Update-Package-Lists \"1\";\nAPT::Periodic::Unattended-Upgrade \"1\";\n"), 0o644); err != nil {
			return err
		}
		if err := writeAtomic(aptPath(unattendedConfFile), []byte(conf), 0o644); err != nil {
			return err
		}
	}
	step("yang berlaku sekarang (apt-config)")
	out, err := exec.Command("apt-config", "dump").Output()
	if err != nil {
		return err
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "APT::Periodic::Unattended-Upgrade ") || strings.HasPrefix(l, "APT::Periodic::Update-Package-Lists ") ||
			strings.HasPrefix(l, "Unattended-Upgrade::Origins-Pattern:: ") || strings.HasPrefix(l, "Unattended-Upgrade::Allowed-Origins:: ") {
			fmt.Println("  " + l)
		}
	}
	return nil
}

// ---------- komponen repo ----------

// enableComponent menambahkan komponen ke entri Debian yang memuat "main"
// (deb822 maupun sources.list lama). Berkas aslinya dicadangkan sekali.
func enableComponent(comp string) ([]string, error) {
	var changed []string
	for _, f := range debSourceFiles() {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		out, ok := addComponent(string(b), strings.HasSuffix(f, ".sources"), comp)
		if !ok {
			continue
		}
		if _, err := os.Stat(f + ".issboard-bak"); os.IsNotExist(err) {
			if err := os.WriteFile(f+".issboard-bak", b, 0o644); err != nil {
				return changed, err
			}
		}
		if err := writeAtomic(f, []byte(out), 0o644); err != nil {
			return changed, err
		}
		changed = append(changed, f)
	}
	return changed, nil
}
