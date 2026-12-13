package ops

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const simUpgrade = `NOTE: This is only a simulation!
Reading package lists...
Calculating upgrade...
The following packages have been kept back:
  linux-image-amd64 zfs-dkms
The following packages will be upgraded:
  libssl3t64 openssl tzdata
3 upgraded, 1 newly installed, 0 to remove and 2 not upgraded.
Need to get 4,321 kB of archives.
After this operation, 1,024 kB of additional disk space will be used.
Inst libfoo-new (1.0-1 Debian:13.2/stable [amd64])
Inst libssl3t64 [3.5.1-1] (3.5.1-1+deb13u1 Debian-Security:13/stable-security [amd64])
Inst openssl [3.5.1-1] (3.5.1-1+deb13u1 Debian-Security:13/stable-security [amd64])
Inst tzdata [2025b-4] (2025b-4+deb13u1 Debian:13.2/stable [all])
Conf libssl3t64 (3.5.1-1+deb13u1 Debian-Security:13/stable-security [amd64])
`

func TestParsePlanUpgrade(t *testing.T) {
	p := parsePlan("upgrade", nil, simUpgrade)
	if len(p.Upgrade) != 3 || len(p.Install) != 1 || len(p.Remove) != 0 {
		t.Fatalf("rencana salah baca: %+v", p)
	}
	if !p.Upgrade[0].Security || p.Upgrade[2].Security {
		t.Fatalf("tanda keamanan salah: %+v", p.Upgrade)
	}
	if p.Upgrade[0].From != "3.5.1-1" || p.Upgrade[0].To != "3.5.1-1+deb13u1" {
		t.Fatalf("versi salah: %+v", p.Upgrade[0])
	}
	if strings.Join(p.Kept, ",") != "linux-image-amd64,zfs-dkms" {
		t.Fatalf("kept back salah: %v", p.Kept)
	}
	if p.Download != "4,321 kB" || !strings.Contains(p.Space, "1,024 kB") {
		t.Fatalf("ukuran salah: %q %q", p.Download, p.Space)
	}
}

// aptFake: apt-get -s mengembalikan sim, dpkg-query/apt-cache dari peta.
type aptSys struct {
	ran       [][]string
	sim       string
	installed map[string]string // nama → versi (ii)
	candidate map[string]string // nama → kandidat
	meta      map[string]string // nama → "Essential\tPriority"
	active    map[string]string // unit → keluaran systemctl show
}

func aptFake(t *testing.T) (*aptSys, *Executor) {
	t.Helper()
	root := t.TempDir()
	AptRoot = root
	t.Cleanup(func() { AptRoot = "/" })
	w := func(p, v string) {
		full := filepath.Join(root, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("etc/os-release", "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nID=debian\nVERSION_ID=\"13\"\n")
	w("etc/apt/sources.list.d/debian.sources", "Types: deb\nURIs: http://deb.debian.org/debian\nSuites: trixie trixie-updates\nComponents: main contrib\n")

	s := &aptSys{installed: map[string]string{"openssh-server": "1:10.0", "htop": "3.4", "libc6": "2.41"},
		candidate: map[string]string{"htop": "3.4", "jq": "1.7", "openssh-server": "1:10.0"},
		meta:      map[string]string{"openssh-server": "no\tstandard", "htop": "no\toptional", "libc6": "no\trequired", "bash": "yes\trequired"},
		active:    map[string]string{}}
	_, e := newFake()
	e.Run = func(_ context.Context, name string, args ...string) (string, error) {
		s.ran = append(s.ran, append([]string{name}, args...))
		switch {
		case name == "env" && len(args) > 2 && args[1] == "apt-get":
			return s.sim, nil
		case name == "env" && len(args) > 2 && args[1] == "apt-cache" && args[2] == "policy":
			var b strings.Builder
			for _, p := range args[3:] {
				c, ok := s.candidate[p]
				if !ok {
					continue
				}
				inst := s.installed[p]
				if inst == "" {
					inst = "(none)"
				}
				b.WriteString(p + ":\n  Installed: " + inst + "\n  Candidate: " + c + "\n  Version table:\n")
			}
			return b.String(), nil
		case name == "dpkg-query":
			var b strings.Builder
			f := args[2]
			for _, p := range args[3:] {
				if strings.Contains(f, "Essential") {
					if m, ok := s.meta[p]; ok {
						b.WriteString(p + "\t" + m + "\n")
					}
				} else if v, ok := s.installed[p]; ok {
					b.WriteString("ii \t" + p + "\t" + v + "\n")
				}
			}
			return b.String(), nil
		case name == "uname":
			return "6.12.43+deb13-amd64\n", nil
		case name == "systemctl" && args[0] == "show":
			if v, ok := s.active[args[1]]; ok {
				return v, nil
			}
			return "ActiveState=inactive\nSubState=dead\n", nil
		}
		return "", nil
	}
	return s, e
}

func (s *aptSys) started() string {
	for _, c := range s.ran {
		if c[0] == "systemd-run" {
			return strings.Join(c, " ")
		}
	}
	return ""
}

func TestAptRemoveMenarikOpensshDitolak(t *testing.T) {
	s, e := aptFake(t)
	// Menghapus htop "kebetulan" ikut menghapus openssh-server.
	s.sim = "Remv htop [3.4]\nRemv openssh-server [1:10.0]\n"
	r := e.Handle(context.Background(), Request{Action: AptRun, Target: "remove", Packages: []string{"htop"}})
	if r.OK || !strings.Contains(r.Error, "openssh-server") {
		t.Fatalf("openssh-server ikut terhapus tapi tidak ditolak: %+v", r)
	}
	if s.started() != "" {
		t.Fatalf("job dinyalakan padahal ditolak: %s", s.started())
	}
}

func TestAptRemoveEssentialDanRequiredDitolak(t *testing.T) {
	s, e := aptFake(t)
	s.installed["bash"] = "5.2"
	s.sim = "Remv bash [5.2]\nRemv libc6 [2.41]\n"
	p, err := e.aptPlan(context.Background(), "remove", []string{"bash"})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(p.Blocked, "; ")
	if !strings.Contains(got, "bash: paket Essential") || !strings.Contains(got, "libc6: Priority required") {
		t.Fatalf("pagar Essential/required: %q", got)
	}
}

func TestAptRemoveKernelBerjalanDanDockerDitolak(t *testing.T) {
	s, e := aptFake(t)
	s.installed["linux-image-6.12.43+deb13-amd64"] = "6.12.43"
	s.sim = "Remv linux-image-6.12.43+deb13-amd64 [6.12.43]\nRemv docker.io:amd64 [26.1]\n"
	p, _ := e.aptPlan(context.Background(), "remove", []string{"linux-image-6.12.43+deb13-amd64"})
	got := strings.Join(p.Blocked, "; ")
	if !strings.Contains(got, "kernel yang sedang berjalan") || !strings.Contains(got, "docker.io: Docker") {
		t.Fatalf("kernel/docker tidak dijaga: %q", got)
	}
}

func TestAptRemoveTidakTerpasangDitolak(t *testing.T) {
	_, e := aptFake(t)
	if _, err := e.aptPlan(context.Background(), "remove", []string{"jq"}); err == nil || !strings.Contains(err.Error(), "tidak terpasang") {
		t.Fatalf("hapus paket yang tidak terpasang: %v", err)
	}
}

func TestAptInstallHarusKandidat(t *testing.T) {
	s, e := aptFake(t)
	s.sim = "Inst jq (1.7 Debian:13.2/stable [amd64])\n"
	ctx := context.Background()
	if _, err := e.aptPlan(ctx, "install", []string{"tidakada"}); err == nil || !strings.Contains(err.Error(), "tidak ada di daftar") {
		t.Fatalf("paket tak dikenal: %v", err)
	}
	if _, err := e.aptPlan(ctx, "install", []string{"htop"}); err == nil || !strings.Contains(err.Error(), "sudah terpasang") {
		t.Fatalf("paket terpasang: %v", err)
	}
	r := e.Handle(ctx, Request{Action: AptRun, Target: "install", Packages: []string{"jq"}})
	if !r.OK {
		t.Fatalf("pasang jq ditolak: %s", r.Error)
	}
	got := s.started()
	for _, want := range []string{"--unit=issboard-job-apt", "-E DEBIAN_FRONTEND=noninteractive", " job apt install jq"} {
		if !strings.Contains(got, want) {
			t.Fatalf("systemd-run %q tidak memuat %q", got, want)
		}
	}
	// Simulasi memakai argumen yang sama dengan yang akan dijalankan.
	var sim string
	for _, c := range s.ran {
		if c[0] == "env" && c[2] == "apt-get" {
			sim = strings.Join(c, " ")
		}
	}
	if !strings.HasSuffix(sim, "-s -o Debug::NoLocking=1 install jq") {
		t.Fatalf("simulasi: %q", sim)
	}
}

func TestAptNamaPaketDisaring(t *testing.T) {
	for _, c := range []struct{ op, p string }{
		{"install", "-o"}, {"install", "--allow-remove-essential"}, {"install", "vim-"}, {"remove", "vim+"},
		{"install", "Vim"}, {"install", "a b"}, {"install", "x/backports"}, {"install", "x=1.0"}, {"install", "lib*"},
	} {
		if ValidPkgName(c.op, c.p) == nil {
			t.Errorf("%s %q lolos", c.op, c.p)
		}
	}
	for _, p := range []string{"g++", "libstdc++6", "python3.13", "libc6:i386"} {
		if err := ValidPkgName("install", p); err != nil {
			t.Errorf("%q ditolak: %v", p, err)
		}
	}
	if ValidatePkgs("upgrade", []string{"x"}) == nil {
		t.Error("upgrade dengan nama paket lolos")
	}
	if ValidatePkgs("install", []string{"jq", "jq"}) == nil {
		t.Error("nama ganda lolos")
	}
}

func TestAptSibukDitolak(t *testing.T) {
	s, e := aptFake(t)
	s.active["issboard-clean-apt.service"] = "ActiveState=active\nSubState=running\n"
	r := e.Handle(context.Background(), Request{Action: AptRun, Target: "update"})
	if r.OK || !strings.Contains(r.Error, "Pembersih APT") {
		t.Fatalf("Pembersih jalan tapi update tetap dinyalakan: %+v", r)
	}
	// unattended-upgrades.service "active/running" sepanjang hidup mesin: bukan sibuk.
	s.active = map[string]string{"unattended-upgrades.service": "ActiveState=active\nSubState=running\n"}
	if r := e.Handle(context.Background(), Request{Action: AptRun, Target: "update"}); !r.OK {
		t.Fatalf("unattended-upgrades yang menunggu dianggap sibuk: %s", r.Error)
	}
	// Sebaliknya: job apt jalan → Pembersih menolak.
	s.active = map[string]string{"issboard-job-apt.service": "ActiveState=activating\nSubState=start\n"}
	if r := e.Handle(context.Background(), Request{Action: AptAutoremove}); r.OK {
		t.Fatal("Pembersih jalan bersamaan dengan job apt")
	}
}

func TestAptKomponenDanModeDisaring(t *testing.T) {
	s, e := aptFake(t)
	ctx := context.Background()
	for _, r := range []Request{
		{Action: AptRun, Target: "component", Name: "https://evil.example/debian"},
		{Action: AptRun, Target: "component", Name: "backports"},
		{Action: AptRun, Target: "unattended", Name: "kadang"},
		{Action: AptRun, Target: "rm -rf"},
	} {
		if e.Handle(ctx, r).OK {
			t.Errorf("lolos: %+v", r)
		}
	}
	if s.started() != "" {
		t.Fatalf("job dinyalakan: %s", s.started())
	}
	if r := e.Handle(ctx, Request{Action: AptRun, Target: "component", Name: "non-free"}); !r.OK ||
		!strings.HasSuffix(s.started(), "job apt component non-free") {
		t.Fatalf("non-free: %+v %s", r, s.started())
	}
}

func TestUnattendedConf(t *testing.T) {
	deb := map[string]string{"ID": "debian"}
	c, err := unattendedConf(deb, "security")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c, "#clear Unattended-Upgrade::Origins-Pattern;") || !strings.Contains(c, "label=Debian-Security") ||
		strings.Contains(c, "label=Debian\"") || !strings.Contains(c, "mode=security") {
		t.Fatalf("debian security:\n%s", c)
	}
	c, _ = unattendedConf(deb, "all")
	if !strings.Contains(c, "codename=${distro_codename},label=Debian\"") {
		t.Fatalf("debian all:\n%s", c)
	}
	c, _ = unattendedConf(map[string]string{"ID": "ubuntu", "ID_LIKE": "debian"}, "security")
	if !strings.Contains(c, "origin=Ubuntu,archive=${distro_codename}-security") || strings.Contains(c, "Debian") {
		t.Fatalf("ubuntu:\n%s", c)
	}
	if _, err := unattendedConf(map[string]string{"ID": "fedora"}, "all"); err == nil {
		t.Fatal("distro asing diterima")
	}
}

func TestSourceComponentsDanTambah(t *testing.T) {
	legacy := "# deb http://x/debian bookworm main\ndeb [signed-by=/usr/share/keyrings/debian-archive-keyring.gpg] http://deb.debian.org/debian bookworm main contrib\n"
	got := sourceComponents(legacy, false)
	if len(got) != 1 || strings.Join(got[0], " ") != "main contrib" {
		t.Fatalf("legacy: %v", got)
	}
	out, ok := addComponent(legacy, false, "non-free")
	if !ok || !strings.Contains(out, "main contrib non-free\n") || strings.Contains(out, "bookworm main non-free") {
		t.Fatalf("tambah non-free:\n%s", out)
	}
}

func TestAptStatus(t *testing.T) {
	s, e := aptFake(t)
	s.sim = simUpgrade
	_ = os.WriteFile(filepath.Join(AptRoot, "run/reboot-required"), nil, 0o644)
	_ = os.MkdirAll(filepath.Join(AptRoot, "run"), 0o755)
	_ = os.WriteFile(filepath.Join(AptRoot, "run/reboot-required"), []byte("*** System restart required ***\n"), 0o644)
	_ = os.WriteFile(filepath.Join(AptRoot, "run/reboot-required.pkgs"), []byte("linux-image-6.12.48+deb13-amd64\nlinux-image-6.12.48+deb13-amd64\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(AptRoot, "var/lib/apt/lists"), 0o755)
	_ = os.WriteFile(filepath.Join(AptRoot, "var/lib/apt/lists/deb.debian.org_debian_dists_trixie_InRelease"), nil, 0o644)

	r := e.Handle(context.Background(), Request{Action: AptStatus})
	if !r.OK {
		t.Fatal(r.Error)
	}
	var st AptState
	if err := json.Unmarshal([]byte(r.Output), &st); err != nil {
		t.Fatal(err)
	}
	if !st.Debian || len(st.Upgradable) != 3 || st.Security != 2 || len(st.New) != 1 || len(st.Kept) != 2 {
		t.Fatalf("status: %+v", st)
	}
	if !st.Reboot || len(st.RebootPkgs) != 1 || st.Updated == nil {
		t.Fatalf("reboot/updated: %+v", st)
	}
	on := map[string]bool{}
	for _, c := range st.Components {
		on[c.Name] = c.On
	}
	if !on["contrib"] || on["non-free"] || len(st.Components) != 3 {
		t.Fatalf("komponen: %+v", st.Components)
	}
}

func TestParseSearchUrutan(t *testing.T) {
	out := "libjq1 - lightweight JSON processor - shared library\njq - lightweight and flexible command-line JSON processor\njo - JSON output from a shell\ngojq - jq clone\n"
	h := parseSearch(out, "jq")
	var names []string
	for _, x := range h {
		names = append(names, x.Name)
	}
	if strings.Join(names, ",") != "jq,gojq,libjq1,jo" {
		t.Fatalf("urutan: %v", names)
	}
	for _, q := range []string{"-o", "x", "JQ", "jq;rm", "jq -o"} {
		if ValidSearch(q) == nil {
			t.Errorf("kata kunci %q lolos", q)
		}
	}
}

// ---------- fase 12: upgrade pilihan, info katalog, progres ----------

func TestAptUpgradeSome(t *testing.T) {
	s, e := aptFake(t)
	ctx := context.Background()
	if _, err := e.aptPlan(ctx, "upgrade-some", []string{"jq"}); err == nil || !strings.Contains(err.Error(), "tidak terpasang") {
		t.Fatalf("upgrade-some paket yang belum terpasang harus ditolak: %v", err)
	}
	if err := ValidatePkgs("upgrade-some", nil); err == nil {
		t.Fatal("upgrade-some tanpa paket diterima")
	}
	if err := ValidatePkgs("upgrade-some", []string{"htop-"}); err == nil {
		t.Fatal("akhiran '-' (= hapus bagi apt) diterima")
	}
	many := make([]string, AptMaxPkgs+5)
	for i := range many {
		many[i] = "p" + strings.Repeat("x", i+1)
	}
	if err := ValidatePkgs("upgrade-some", many); err != nil {
		t.Fatalf("upgrade-some dibatasi seperti install: %v", err)
	}
	s.sim = "Inst htop [3.4] (3.5 Debian:13.2/stable [amd64])\n"
	r := e.Handle(ctx, Request{Action: AptRun, Target: "upgrade-some", Packages: []string{"htop"}})
	if !r.OK || !strings.Contains(s.started(), " job apt upgrade-some htop") {
		t.Fatalf("upgrade-some: %+v / %s", r, s.started())
	}
	if got := strings.Join(aptArgs("upgrade-some", []string{"htop"}), " "); got != "install --only-upgrade htop" {
		t.Fatalf("argumen: %q", got)
	}
}

func TestAptInfo(t *testing.T) {
	_, e := aptFake(t)
	r := e.Handle(context.Background(), Request{Action: AptInfo, Packages: []string{"htop", "jq", "tidakada"}})
	if !r.OK {
		t.Fatal(r.Error)
	}
	var out struct{ Pkgs map[string]AptVer }
	if err := json.Unmarshal([]byte(r.Output), &out); err != nil {
		t.Fatal(err)
	}
	if out.Pkgs["htop"] != (AptVer{"3.4", "3.4"}) || out.Pkgs["jq"] != (AptVer{"", "1.7"}) || out.Pkgs["tidakada"] != (AptVer{}) {
		t.Fatalf("info: %+v", out.Pkgs)
	}
	if r := e.Handle(context.Background(), Request{Action: AptInfo, Packages: []string{"-o=evil"}}); r.OK {
		t.Fatal("nama paket tidak sah diterima")
	}
}

func TestParseStatusLine(t *testing.T) {
	p, ok := parseStatusLine("pmstatus:openssl:37.5:Unpacking openssl (amd64)")
	if !ok || p.Phase != "install" || p.Pkg != "openssl" || p.Percent != 37.5 {
		t.Fatalf("pmstatus: %+v", p)
	}
	p, ok = parseStatusLine("dlstatus:2:50.0:Retrieving file 2 of 4")
	if !ok || p.Phase != "download" || p.Percent != 50 {
		t.Fatalf("dlstatus: %+v", p)
	}
	for _, l := range []string{"", "pmerror:x:10:boom", "pmstatus:x:abc:y", "Reading package lists..."} {
		if _, ok := parseStatusLine(l); ok {
			t.Fatalf("baris %q dibaca sebagai progres", l)
		}
	}
}
