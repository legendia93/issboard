package ops

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const debianInterfaces = `# This file describes the network interfaces available on your system
source /etc/network/interfaces.d/*

# The loopback network interface
auto lo
iface lo inet loopback

# The primary network interface
allow-hotplug enp1s0
iface enp1s0 inet dhcp
# This is an autoconfigured IPv6 interface
iface enp1s0 inet6 auto

auto enp2s0
iface enp2s0 inet static
	address 10.0.0.2/24
`

func TestRewriteIfupdown(t *testing.T) {
	s, err := ParseStatic("192.168.1.10/24", "192.168.1.1", []string{"1.1.1.1", "9.9.9.9"})
	if err != nil {
		t.Fatal(err)
	}
	out := RewriteIfupdown(debianInterfaces, "enp1s0", &s)
	for _, want := range []string{
		"allow-hotplug enp1s0\niface enp1s0 inet static\n\taddress 192.168.1.10/24\n\tgateway 192.168.1.1\n\tdns-nameservers 1.1.1.1 9.9.9.9\n# This is an autoconfigured IPv6 interface\niface enp1s0 inet6 auto",
		"auto enp2s0\niface enp2s0 inet static\n\taddress 10.0.0.2/24",
		"source /etc/network/interfaces.d/*",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("tidak memuat %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "inet dhcp") || strings.Count(out, "iface enp1s0 inet ") != 1 {
		t.Fatalf("blok lama tertinggal:\n%s", out)
	}
	if IfupdownMethod(out, "enp1s0") != "static" {
		t.Fatal("metode tidak terbaca")
	}
	// Kembali ke DHCP: opsi static ikut hilang, enp2s0 tetap.
	back := RewriteIfupdown(out, "enp1s0", nil)
	if strings.Contains(back, "192.168.1.10") || !strings.Contains(back, "iface enp1s0 inet dhcp") || !strings.Contains(back, "10.0.0.2/24") {
		t.Fatalf("kembali ke dhcp:\n%s", back)
	}
	// Antarmuka yang belum ada stanza-nya: ditambahkan di akhir dengan auto.
	add := RewriteIfupdown(debianInterfaces, "enp3s0", nil)
	if !strings.HasSuffix(add, "\nauto enp3s0\niface enp3s0 inet dhcp\n") {
		t.Fatalf("tambah:\n%s", add)
	}
}

func TestParseStatic(t *testing.T) {
	for _, c := range [][3]string{
		{"192.168.1.10", "192.168.1.1", "tanpa prefix"},
		{"192.168.1.0/24", "192.168.1.1", "alamat jaringan"},
		{"192.168.1.10/24", "10.0.0.1", "gateway di luar jaringan"},
		{"192.168.1.10/24", "192.168.1.10", "gateway = diri sendiri"},
		{"192.168.1.10/31", "192.168.1.11", "prefix aneh"},
		{"fe80::1/64", "fe80::2", "ipv6"},
	} {
		if _, err := ParseStatic(c[0], c[1], nil); err == nil {
			t.Errorf("%s lolos", c[2])
		}
	}
	if _, err := ParseStatic("192.168.1.10/24", "192.168.1.1", []string{"1.1.1.1", "x"}); err == nil {
		t.Error("DNS rusak lolos")
	}
}

func edKey(comment string) string {
	blob := append([]byte{0, 0, 0, 11}, []byte("ssh-ed25519")...)
	blob = append(blob, 0, 0, 0, 32)
	blob = append(blob, make([]byte, 32)...)
	k := "ssh-ed25519 " + base64.StdEncoding.EncodeToString(blob)
	if comment != "" {
		k += " " + comment
	}
	return k
}

func TestParseSSHKey(t *testing.T) {
	if k, err := ParseSSHKey("  " + edKey("saya@hp") + "  \n"); err != nil || k != edKey("saya@hp") {
		t.Fatalf("kunci sah: %q %v", k, err)
	}
	for _, bad := range []string{
		`command="rm -rf /" ` + edKey(""),
		`from="*" ` + edKey(""),
		"ssh-dss AAAAB3NzaC1kc3MAAACBAP",
		"ssh-rsa " + strings.Fields(edKey(""))[1], // blob ed25519 dengan jenis rsa
		"ssh-ed25519 !!!bukanbase64",
		edKey("komentar\x00nul"),
		"",
	} {
		if _, err := ParseSSHKey(bad); err == nil {
			t.Errorf("lolos: %q", bad)
		}
	}
	ks := parseAuthorizedKeys("# komentar\n" + edKey("a") + "\nno-pty " + edKey("b") + "\n")
	if len(ks) != 2 || ks[0].Options || !ks[1].Options || !strings.HasPrefix(ks[0].Fingerprint, "SHA256:") || ks[1].Comment != "b" {
		t.Fatalf("authorized_keys: %+v", ks)
	}
}

func TestSSHGuard(t *testing.T) {
	key := []SSHKey{{Fingerprint: "SHA256:x"}}
	rootOnly := []SSHUser{{Name: "root", Sudo: true}, {Name: "budi", Sudo: true}}
	if sshGuard(rootOnly, false, "prohibit-password") == nil {
		t.Error("sandi mati tanpa kunci apa pun diterima")
	}
	withRootKey := []SSHUser{{Name: "root", Sudo: true, Keys: key}, {Name: "budi"}}
	if err := sshGuard(withRootKey, false, "prohibit-password"); err != nil {
		t.Errorf("kunci root + prohibit-password: %v", err)
	}
	if sshGuard(withRootKey, false, "no") == nil {
		t.Error("satu-satunya kunci milik root, lalu root dilarang — diterima")
	}
	ok := []SSHUser{{Name: "root"}, {Name: "budi", Sudo: true, Keys: key}}
	if err := sshGuard(ok, false, "no"); err != nil {
		t.Errorf("budi sudo berkunci: %v", err)
	}
	notSudo := []SSHUser{{Name: "root"}, {Name: "budi", Keys: key}}
	if sshGuard(notSudo, true, "no") == nil {
		t.Error("root dilarang tanpa pengguna sudo — diterima")
	}
}

func TestFirewallRenderParse(t *testing.T) {
	must := []FwPort{{"tcp", 22}, {"tcp", 9955}}
	c := FwConfig{Enabled: true, Tailnet: true, Ports: []FwPort{{"tcp", 443}, {"udp", 51820}, {"tcp", 22}}}
	out := RenderFirewall(c, must)
	for _, want := range []string{"table inet issboard\ndelete table inet issboard\n", "policy drop;", "ct state established,related accept",
		`iifname "tailscale0" accept`, "tcp dport { 22, 443, 9955 } accept", "udp dport { 51820 } accept", "ipv6-icmp"} {
		if !strings.Contains(out, want) {
			t.Fatalf("tidak memuat %q:\n%s", want, out)
		}
	}
	// Tanpa port tambahan pun, SSH dan issboard tetap terbuka.
	if !strings.Contains(RenderFirewall(FwConfig{Enabled: true}, must), "tcp dport { 22, 9955 } accept") {
		t.Fatal("port wajib hilang")
	}
	back := ParseFirewall(out)
	if !back.Enabled || !back.Tailnet || len(back.Ports) != 4 {
		t.Fatalf("baca balik: %+v", back)
	}
	off := RenderFirewall(FwConfig{Enabled: false, Ports: c.Ports}, must)
	if strings.Contains(off, "chain") || ParseFirewall(off).Enabled {
		t.Fatalf("mati:\n%s", off)
	}
	for _, bad := range []string{"tcp:0", "tcp:70000", "icmp:1", "tcp:22;drop", "22"} {
		if _, err := ParseFwPort(bad); err == nil {
			t.Errorf("port %q lolos", bad)
		}
	}
}

func TestNftIncludeDanListen(t *testing.T) {
	src := "#!/usr/sbin/nft -f\n\nflush ruleset\n\ntable inet filter {\n}\n"
	out, ch := AddNftInclude(src)
	if !ch || !strings.HasSuffix(out, NftInclude+"\n") {
		t.Fatalf("include:\n%s", out)
	}
	if _, ch := AddNftInclude(out); ch {
		t.Fatal("include ganda")
	}
	ps := ListenPorts("Listen=127.0.0.1:9955 (Stream) 100.97.1.2:9955 (Stream) [::1]:9956 (Stream)\n")
	if len(ps) != 2 || ps[0] != (FwPort{"tcp", 9955}) || ps[1] != (FwPort{"tcp", 9956}) {
		t.Fatalf("listen: %v", ps)
	}
}

func TestRewriteHosts(t *testing.T) {
	src := "127.0.0.1\tlocalhost\n127.0.1.1\tlama.rumah.lan lama\n\n::1 localhost ip6-localhost\n"
	out, _ := RewriteHosts(src, "lama", "baru")
	if !strings.Contains(out, "127.0.1.1\tbaru.rumah.lan baru\n") || strings.Contains(out, "lama") {
		t.Fatalf("hosts:\n%s", out)
	}
	out, _ = RewriteHosts("127.0.0.1 localhost\n", "lama", "baru")
	if out != "127.0.0.1 localhost\n127.0.1.1\tbaru\n" {
		t.Fatalf("tambah:\n%q", out)
	}
}

func TestSSHEffective(t *testing.T) {
	m := SSHEffective("port 22\nport 2222\npermitrootlogin without-password\npasswordauthentication no\n")
	if m["port"] != "22 2222" || m["passwordauthentication"] != "no" {
		t.Fatalf("%v", m)
	}
	if !sshdIncludesDropins("# x\nInclude /etc/ssh/sshd_config.d/*.conf\nPort 22\n") || sshdIncludesDropins("Port 22\n") {
		t.Fatal("deteksi Include")
	}
}

// Checkpoint: salin → ubah → pulihkan mengembalikan isi DAN menghapus berkas
// yang sebelumnya tidak ada. Pertahankan mematikan timer dulu, baru membuang.
func TestCheckpointRestoreDanKeep(t *testing.T) {
	dir := t.TempDir()
	CheckpointDir = filepath.Join(dir, "ck")
	t.Cleanup(func() { CheckpointDir = "/etc/issboard/checkpoint" })
	a, b := filepath.Join(dir, "interfaces"), filepath.Join(dir, "baru.conf")
	_ = os.WriteFile(a, []byte("lama\n"), 0o644)

	c := &Checkpoint{Kind: "x", What: "uji"}
	if err := beginCheckpoint(c, []string{a, b}, false); err != nil {
		t.Fatal(err)
	}
	if err := beginCheckpoint(&Checkpoint{What: "kedua"}, []string{a}, false); err == nil {
		t.Fatal("checkpoint kedua diterima selagi yang pertama menunggu")
	}
	_ = os.WriteFile(a, []byte("baru\n"), 0o644)
	_ = os.WriteFile(b, []byte("x\n"), 0o644)
	got, _ := ReadCheckpoint()
	if got == nil || got.What != "uji" || got.Deadline.Sub(got.Created).Seconds() != RevertSeconds {
		t.Fatalf("manifest: %+v", got)
	}
	if err := restoreFiles(got); err != nil {
		t.Fatal(err)
	}
	if v, _ := os.ReadFile(a); string(v) != "lama\n" {
		t.Fatalf("tidak pulih: %q", v)
	}
	if _, err := os.Stat(b); !os.IsNotExist(err) {
		t.Fatal("berkas baru tidak dihapus saat pulih")
	}

	f, e := newFake()
	r := e.Handle(context.Background(), Request{Action: SysKeep})
	if !r.OK || !strings.Contains(f.last(), "systemctl stop issboard-revert.timer") {
		t.Fatalf("keep: %+v · %s", r, f.last())
	}
	if c, _ := ReadCheckpoint(); c != nil {
		t.Fatal("checkpoint tertinggal setelah dipertahankan")
	}
	if r := e.Handle(context.Background(), Request{Action: SysKeep}); r.OK {
		t.Fatal("keep tanpa checkpoint berhasil")
	}
}

func TestSysAksiDisaring(t *testing.T) {
	_, e := newFake()
	ctx := context.Background()
	for _, r := range []Request{
		{Action: SysIdentity, Target: "hostname", Name: "-bad"},
		{Action: SysIdentity, Target: "timezone", Name: "../../etc/passwd"},
		{Action: SysIdentity, Target: "kernel", Name: "x"},
		{Action: SysNet, Target: "eth0; reboot", Props: map[string]string{"mode": "dhcp"}},
		{Action: SysSSH, Props: map[string]string{"password": "mungkin", "root_login": "no"}},
		{Action: SysFirewall, Props: map[string]string{"enabled": "yes"}, Ports: []string{"tcp:22 accept; drop"}},
		{Action: SysKeyAdd, Target: "root", Name: `command="x" ` + edKey("")},
		{Action: SysKeyDel, Target: "root", Name: "bukan-sidik-jari"},
	} {
		if e.Handle(ctx, r).OK {
			t.Errorf("lolos: %+v", r)
		}
	}
}
