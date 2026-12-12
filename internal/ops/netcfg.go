package ops

// Fase 10D — bagian murni teks dari jaringan, SSH, dan firewall: membaca dan
// menulis /etc/network/interfaces, drop-in sshd, aturan nftables. Tidak ada
// yang menyentuh sistem di sini, supaya semuanya bisa dikunci test.

import (
	"encoding/base64"
	"fmt"
	"net/netip"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ---------- validasi ----------

var ifaceRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@-]{0,14}$`)

func ValidIface(n string) error {
	if !ifaceRe.MatchString(n) || n == "lo" {
		return fmt.Errorf("nama antarmuka tidak sah: %q", n)
	}
	return nil
}

var hostnameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func ValidHostname(n string) error {
	if !hostnameRe.MatchString(n) || n == "localhost" {
		return fmt.Errorf("nama host %q tidak sah: huruf kecil, angka, '-', maks 63, tidak diawali/diakhiri '-'", n)
	}
	return nil
}

var tzRe = regexp.MustCompile(`^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+){0,2}$`)

// ValidTimezone: bentuknya saja; keberadaannya dicocokkan dengan
// `timedatectl list-timezones` oleh helper.
func ValidTimezone(z string) error {
	if !tzRe.MatchString(z) || strings.Contains(z, "..") {
		return fmt.Errorf("zona waktu tidak sah: %q", z)
	}
	return nil
}

// StaticAddr: IPv4 statis untuk satu antarmuka.
type StaticAddr struct {
	Prefix  netip.Prefix
	Gateway netip.Addr
	DNS     []netip.Addr
}

// ParseStatic memeriksa alamat/prefix, gateway (harus di dalam jaringan
// yang sama, dan bukan alamat itu sendiri), dan 0–3 DNS.
func ParseStatic(address, gateway string, dns []string) (StaticAddr, error) {
	var s StaticAddr
	p, err := netip.ParsePrefix(strings.TrimSpace(address))
	if err != nil || !p.Addr().Is4() {
		return s, fmt.Errorf("alamat %q bukan IPv4 dengan prefix, mis. 192.168.1.10/24", address)
	}
	if p.Bits() < 8 || p.Bits() > 30 {
		return s, fmt.Errorf("prefix /%d tidak masuk akal untuk server (8–30)", p.Bits())
	}
	if p.Addr() == p.Masked().Addr() {
		return s, fmt.Errorf("%s adalah alamat jaringan, bukan alamat host", p.Addr())
	}
	s.Prefix = p
	g, err := netip.ParseAddr(strings.TrimSpace(gateway))
	if err != nil || !g.Is4() {
		return s, fmt.Errorf("gateway %q bukan alamat IPv4", gateway)
	}
	if !p.Masked().Contains(g) || g == p.Addr() {
		return s, fmt.Errorf("gateway %s harus di jaringan %s dan bukan alamat server sendiri", g, p.Masked())
	}
	s.Gateway = g
	if len(dns) > 3 {
		return s, fmt.Errorf("paling banyak 3 DNS")
	}
	for _, d := range dns {
		if d = strings.TrimSpace(d); d == "" {
			continue
		}
		a, err := netip.ParseAddr(d)
		if err != nil {
			return s, fmt.Errorf("DNS %q bukan alamat IP", d)
		}
		s.DNS = append(s.DNS, a)
	}
	return s, nil
}

// ---------- ifupdown ----------

var stanzaWords = map[string]bool{"auto": true, "iface": true, "mapping": true, "source": true,
	"source-directory": true, "rename": true}

func isStanza(t string) bool {
	w := strings.Fields(t)
	return len(w) > 0 && (stanzaWords[w[0]] || strings.HasPrefix(w[0], "allow-"))
}

// IfupdownMethod: metode IPv4 antarmuka itu di berkas interfaces ("dhcp",
// "static", "manual", …) atau "" bila tidak ada stanza-nya.
func IfupdownMethod(src, iface string) string {
	for _, l := range strings.Split(src, "\n") {
		w := strings.Fields(strings.TrimSpace(l))
		if len(w) >= 4 && w[0] == "iface" && w[1] == iface && w[2] == "inet" {
			return w[3]
		}
	}
	return ""
}

// IfupdownStanza: isi blok `iface <x> inet …` (untuk ditampilkan).
func ifupdownBlock(iface string, s *StaticAddr) string {
	if s == nil {
		return "iface " + iface + " inet dhcp\n"
	}
	b := "iface " + iface + " inet static\n\taddress " + s.Prefix.String() + "\n\tgateway " + s.Gateway.String() + "\n"
	if len(s.DNS) > 0 {
		var ds []string
		for _, d := range s.DNS {
			ds = append(ds, d.String())
		}
		b += "\tdns-nameservers " + strings.Join(ds, " ") + "\n"
	}
	return b
}

// RewriteIfupdown mengganti blok IPv4 antarmuka itu (iface X inet …)
// di tempatnya; blok inet6 dan antarmuka lain tidak disentuh. Bila belum ada
// stanza sama sekali, ditambahkan "auto X" + blok baru di akhir.
func RewriteIfupdown(src, iface string, s *StaticAddr) string {
	return rewriteFam(src, iface, "inet", ifupdownBlock(iface, s))
}

// rewriteFam: ganti blok `iface <x> <fam> …` dengan block, atau tambahkan.
func rewriteFam(src, iface, fam, block string) string {
	lines := strings.Split(strings.TrimRight(src, "\n"), "\n")
	var out []string
	inBlock, replaced, hasAuto := false, false, false
	for _, l := range lines {
		t := strings.TrimSpace(l)
		w := strings.Fields(t)
		if inBlock {
			if t == "" || strings.HasPrefix(t, "#") || !isStanza(t) {
				switch {
				case t == "":
					inBlock = false
					out = append(out, l)
				case strings.HasPrefix(t, "#"):
					out = append(out, l) // komentar tetap
				}
				continue // opsi blok lama dibuang
			}
			inBlock = false
		}
		if len(w) >= 2 && (w[0] == "auto" || strings.HasPrefix(w[0], "allow-")) && contains(w[1:], iface) {
			hasAuto = true
		}
		if len(w) >= 3 && w[0] == "iface" && w[1] == iface && w[2] == fam {
			out = append(out, strings.Split(strings.TrimRight(block, "\n"), "\n")...)
			inBlock, replaced = true, true
			continue
		}
		out = append(out, l)
	}
	res := strings.Join(out, "\n") + "\n"
	if !replaced {
		if !hasAuto {
			res += "\nauto " + iface + "\n"
		} else {
			res += "\n"
		}
		res += block
	}
	return res
}

// ---------- resolv.conf ----------

// RewriteResolv: nameserver diganti, baris lain (search, options) tetap.
func RewriteResolv(src string, dns []netip.Addr) string {
	var out []string
	for _, l := range strings.Split(strings.TrimRight(src, "\n"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "nameserver") || l == "" {
			continue
		}
		out = append(out, l)
	}
	for _, d := range dns {
		out = append(out, "nameserver "+d.String())
	}
	return strings.Join(out, "\n") + "\n"
}

func ResolvNameservers(src string) []string {
	var ns []string
	for _, l := range strings.Split(src, "\n") {
		w := strings.Fields(l)
		if len(w) >= 2 && w[0] == "nameserver" {
			ns = append(ns, w[1])
		}
	}
	return ns
}

// ---------- SSH ----------

// sshKeyTypes: jenis kunci publik yang diterima. DSA sengaja tidak.
var sshKeyTypes = map[string]bool{"ssh-ed25519": true, "ssh-rsa": true, "ecdsa-sha2-nistp256": true,
	"ecdsa-sha2-nistp384": true, "ecdsa-sha2-nistp521": true, "sk-ssh-ed25519@openssh.com": true,
	"sk-ecdsa-sha2-nistp256@openssh.com": true}

var sshCommentRe = regexp.MustCompile(`^[\x20-\x7e]{0,100}$`)

// ParseSSHKey: satu baris authorized_keys TANPA opsi (command=, from=, …) —
// opsi bisa membuat kunci menjalankan apa saja, dan halaman tidak butuh itu.
// Mengembalikan baris yang sudah dirapikan.
func ParseSSHKey(line string) (string, error) {
	w := strings.Fields(strings.TrimSpace(line))
	if len(w) < 2 {
		return "", fmt.Errorf("kunci publik harus berbentuk \"ssh-ed25519 AAAA… komentar\"")
	}
	if !sshKeyTypes[w[0]] {
		return "", fmt.Errorf("jenis kunci %q tidak diterima (pakai ssh-ed25519, ecdsa, atau ssh-rsa); opsi seperti command= tidak didukung", w[0])
	}
	blob, err := base64.StdEncoding.DecodeString(w[1])
	if err != nil || len(blob) < 20 {
		return "", fmt.Errorf("isi kunci bukan base64 yang sah")
	}
	// Blob diawali nama jenisnya sendiri (string ssh: panjang 4 byte + isi).
	if n := int(blob[0])<<24 | int(blob[1])<<16 | int(blob[2])<<8 | int(blob[3]); n+4 > len(blob) || string(blob[4:4+n]) != w[0] {
		return "", fmt.Errorf("isi kunci tidak cocok dengan jenisnya (%s)", w[0])
	}
	comment := strings.Join(w[2:], " ")
	if !sshCommentRe.MatchString(comment) {
		return "", fmt.Errorf("komentar kunci memuat karakter yang tidak diterima")
	}
	out := w[0] + " " + w[1]
	if comment != "" {
		out += " " + comment
	}
	return out, nil
}

var rootLoginModes = map[string]bool{"yes": true, "prohibit-password": true, "no": true}

func ValidRootLogin(m string) bool { return rootLoginModes[m] }

// SSHDropin: isi /etc/ssh/sshd_config.d/00-issboard.conf. sshd memakai
// nilai PERTAMA yang ditemuinya, dan Include ada di awal sshd_config Debian —
// jadi drop-in berawalan 00 menang atas berkas utama.
func SSHDropin(password bool, rootLogin string) string {
	pw := "no"
	if password {
		pw = "yes"
	}
	return "# Ditulis issboard (SSH). Hapus berkas ini untuk kembali ke sshd_config.\n" +
		"PasswordAuthentication " + pw + "\n" +
		"KbdInteractiveAuthentication " + pw + "\n" +
		"PermitRootLogin " + rootLogin + "\n"
}

// SSHEffective: kunci yang dipakai dari `sshd -T` (huruf kecil).
func SSHEffective(out string) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), " ")
		if !ok {
			continue
		}
		if k == "port" && m[k] != "" {
			m[k] += " " + v
			continue
		}
		if _, seen := m[k]; !seen {
			m[k] = v
		}
	}
	return m
}

// ---------- firewall ----------

// FwPort: "tcp:443" / "udp:51820".
type FwPort struct {
	Proto string `json:"proto"`
	Port  int    `json:"port"`
}

func (p FwPort) String() string { return p.Proto + ":" + strconv.Itoa(p.Port) }

func ParseFwPort(s string) (FwPort, error) {
	proto, port, ok := strings.Cut(strings.TrimSpace(s), ":")
	n, err := strconv.Atoi(port)
	if !ok || (proto != "tcp" && proto != "udp") || err != nil || n < 1 || n > 65535 {
		return FwPort{}, fmt.Errorf("port %q tidak sah: tcp:<1–65535> atau udp:<1–65535>", s)
	}
	return FwPort{proto, n}, nil
}

// FwConfig: yang diatur halaman. Port wajib (SSH, issboard) ditambahkan
// helper sendiri saat merender, bukan diterima dari sini.
type FwConfig struct {
	Enabled bool     `json:"enabled"`
	Tailnet bool     `json:"tailnet"`
	Ports   []FwPort `json:"ports"`
}

const fwHeader = "# Ditulis issboard (Firewall) — ubah dari halaman kelola, bukan di sini.\n"

// RenderFirewall: tabel `inet issboard` saja — tabel lain (Docker, milik
// orang lain) tidak pernah disentuh. "table … / delete table …" di awal
// membuat berkas ini bisa dimuat ulang berkali-kali.
func RenderFirewall(c FwConfig, must []FwPort) string {
	var b strings.Builder
	b.WriteString(fwHeader)
	b.WriteString("table inet issboard\ndelete table inet issboard\n")
	if !c.Enabled {
		return b.String()
	}
	tcp, udp := map[int]bool{}, map[int]bool{}
	for _, p := range append(append([]FwPort{}, must...), c.Ports...) {
		if p.Proto == "tcp" {
			tcp[p.Port] = true
		} else {
			udp[p.Port] = true
		}
	}
	set := func(m map[int]bool) string {
		var ns []int
		for n := range m {
			ns = append(ns, n)
		}
		sort.Ints(ns)
		var s []string
		for _, n := range ns {
			s = append(s, strconv.Itoa(n))
		}
		return strings.Join(s, ", ")
	}
	b.WriteString("table inet issboard {\n\tchain input {\n\t\ttype filter hook input priority filter; policy drop;\n")
	b.WriteString("\t\tct state established,related accept\n\t\tct state invalid drop\n\t\tiif \"lo\" accept\n")
	b.WriteString("\t\tmeta l4proto { icmp, ipv6-icmp } accept\n")
	// Balasan DHCPv6 datang ke multicast/link-local, tidak selalu dikenali
	// conntrack. (DHCPv4 memakai raw socket, tidak lewat sini.)
	b.WriteString("\t\tip6 saddr fe80::/10 udp dport 546 accept\n")
	if c.Tailnet {
		b.WriteString("\t\tiifname \"tailscale0\" accept\n")
	}
	if len(tcp) > 0 {
		b.WriteString("\t\ttcp dport { " + set(tcp) + " } accept\n")
	}
	if len(udp) > 0 {
		b.WriteString("\t\tudp dport { " + set(udp) + " } accept\n")
	}
	b.WriteString("\t}\n}\n")
	return b.String()
}

// ParseFirewall membaca kembali berkas milik issboard (untuk ditampilkan dan
// untuk mengisi form). Port wajib ikut terbaca; halaman memisahkannya.
func ParseFirewall(src string) FwConfig {
	var c FwConfig
	for _, l := range strings.Split(src, "\n") {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "chain input"):
			c.Enabled = true
		case t == `iifname "tailscale0" accept`:
			c.Tailnet = true
		case strings.HasPrefix(t, "tcp dport {") || strings.HasPrefix(t, "udp dport {"):
			proto := t[:3]
			in := t[strings.Index(t, "{")+1 : strings.Index(t, "}")]
			for _, n := range strings.Split(in, ",") {
				if v, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
					c.Ports = append(c.Ports, FwPort{proto, v})
				}
			}
		}
	}
	return c
}

// NftInclude: baris yang membuat /etc/nftables.conf memuat aturan issboard
// saat boot.
const NftInclude = `include "/etc/issboard/firewall.nft"`

// AddNftInclude menambahkan include di akhir nftables.conf bila belum ada.
func AddNftInclude(src string) (string, bool) {
	for _, l := range strings.Split(src, "\n") {
		if strings.TrimSpace(l) == NftInclude {
			return src, false
		}
	}
	if src != "" && !strings.HasSuffix(src, "\n") {
		src += "\n"
	}
	if src == "" {
		src = "#!/usr/sbin/nft -f\n\nflush ruleset\n"
	}
	return src + "\n# Firewall issboard (halaman kelola → Firewall)\n" + NftInclude + "\n", true
}

// ListenPorts: port dari `systemctl show <socket> -p Listen`
// ("Listen=127.0.0.1:9955 (Stream) 100.1.2.3:9955 (Stream)").
func ListenPorts(out string) []FwPort {
	var ps []FwPort
	re := regexp.MustCompile(`:(\d+) \((Stream|Datagram)\)`)
	for _, m := range re.FindAllStringSubmatch(out, -1) {
		n, _ := strconv.Atoi(m[1])
		proto := "tcp"
		if m[2] == "Datagram" {
			proto = "udp"
		}
		p := FwPort{proto, n}
		dup := false
		for _, x := range ps {
			dup = dup || x == p
		}
		if !dup {
			ps = append(ps, p)
		}
	}
	return ps
}
