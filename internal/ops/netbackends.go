package ops

// Jaringan di luar ifupdown (NetworkManager, netplan) dan IPv6. Bagian murni
// (merakit argumen/blok) di sini supaya bisa diuji; penerapannya di job "net"
// memakai checkpoint yang sama: berkas dicadangkan, timer pemulih 2 menit.
//
// ⚠️ Jalur NetworkManager dan netplan belum pernah dicoba di mesin sungguhan.

import (
	"fmt"
	"net/netip"
	"strings"
)

// Static6: IPv6 statis. Gateway boleh kosong (rute dari RA) dan boleh
// link-local (fe80::1 — bentuk yang paling umum dari router rumahan).
type Static6 struct {
	Prefix  netip.Prefix
	Gateway netip.Addr
}

// ParseStatic6: alamat global dengan prefix 48–128.
func ParseStatic6(address, gateway string) (Static6, error) {
	var s Static6
	p, err := netip.ParsePrefix(strings.TrimSpace(address))
	if err != nil || !p.Addr().Is6() || p.Addr().Is4In6() {
		return s, fmt.Errorf("alamat %q bukan IPv6 dengan prefix, mis. 2001:db8::10/64", address)
	}
	if p.Bits() < 48 {
		return s, fmt.Errorf("prefix /%d terlalu lebar untuk satu server (48–128)", p.Bits())
	}
	a := p.Addr()
	if a.IsLinkLocalUnicast() || a.IsLoopback() || a.IsMulticast() || a.IsUnspecified() {
		return s, fmt.Errorf("%s bukan alamat yang bisa dipasang statis", a)
	}
	s.Prefix = p
	if g := strings.TrimSpace(gateway); g != "" {
		ga, err := netip.ParseAddr(g)
		if err != nil || !ga.Is6() || ga.Zone() != "" {
			return s, fmt.Errorf("gateway IPv6 %q tidak sah", gateway)
		}
		if ga == a || (!ga.IsLinkLocalUnicast() && !p.Masked().Contains(ga)) {
			return s, fmt.Errorf("gateway IPv6 %s harus link-local (fe80::…) atau di jaringan %s", ga, p.Masked())
		}
		s.Gateway = ga
	}
	return s, nil
}

// NetWant: yang diminta untuk satu antarmuka. Mode4: dhcp | static.
// Mode6: "" (biarkan) | auto (SLAAC/RA) | static.
type NetWant struct {
	Mode4 string
	S4    *StaticAddr
	Mode6 string
	S6    *Static6
}

func ValidMode6(m string) bool { return m == "" || m == "auto" || m == "static" }

// ---------- ifupdown inet6 ----------

func ifupdownBlock6(iface, mode string, s *Static6) string {
	if mode == "auto" || s == nil {
		return "iface " + iface + " inet6 auto\n"
	}
	b := "iface " + iface + " inet6 static\n\taddress " + s.Prefix.String() + "\n"
	if s.Gateway.IsValid() {
		b += "\tgateway " + s.Gateway.String() + "\n"
	}
	return b
}

// RewriteIfupdown6: seperti RewriteIfupdown, untuk blok inet6.
func RewriteIfupdown6(src, iface, mode string, s *Static6) string {
	return rewriteFam(src, iface, "inet6", ifupdownBlock6(iface, mode, s))
}

// ---------- NetworkManager ----------

// SplitNMTerse: satu baris `nmcli -t` → kolom; "\:" dan "\\" di-unescape.
func SplitNMTerse(line string) []string {
	var out []string
	var cur strings.Builder
	esc := false
	for _, r := range line {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\':
			esc = true
		case r == ':':
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	return append(out, cur.String())
}

// NMKeyfileDir: hanya koneksi yang berkasnya di sini yang diubah — profil
// buatan netplan (/run/…) diatur lewat netplan.
const NMKeyfileDir = "/etc/NetworkManager/system-connections/"

// NMModifyArgs: argumen `nmcli connection modify <uuid> …`.
func NMModifyArgs(uuid string, w NetWant) []string {
	a := []string{"connection", "modify", uuid}
	var d4, d6 []string
	if w.S4 != nil {
		for _, d := range w.S4.DNS {
			if d.Is4() {
				d4 = append(d4, d.String())
			} else {
				d6 = append(d6, d.String())
			}
		}
	}
	if w.Mode4 == "static" && w.S4 != nil {
		a = append(a, "ipv4.method", "manual", "ipv4.addresses", w.S4.Prefix.String(),
			"ipv4.gateway", w.S4.Gateway.String(), "ipv4.dns", strings.Join(d4, ","))
	} else {
		a = append(a, "ipv4.method", "auto", "ipv4.addresses", "", "ipv4.gateway", "", "ipv4.dns", "")
	}
	switch w.Mode6 {
	case "auto":
		a = append(a, "ipv6.method", "auto", "ipv6.addresses", "", "ipv6.gateway", "")
	case "static":
		gw := ""
		if w.S6.Gateway.IsValid() {
			gw = w.S6.Gateway.String()
		}
		a = append(a, "ipv6.method", "manual", "ipv6.addresses", w.S6.Prefix.String(), "ipv6.gateway", gw)
	}
	if w.Mode6 != "" || len(d6) > 0 {
		a = append(a, "ipv6.dns", strings.Join(d6, ","))
	}
	return a
}

// ---------- netplan ----------

// NetplanSections: tempat antarmuka bisa didefinisikan. wifis sengaja tidak.
var NetplanSections = []string{"ethernets", "bonds", "bridges", "vlans"}

// NetplanList: keluaran `netplan get <kunci-daftar>` (YAML blok "- x") →
// nilai. "null"/kosong → nil.
func NetplanList(out string) []string {
	var v []string
	for _, l := range strings.Split(out, "\n") {
		t := strings.TrimSpace(l)
		if s, ok := strings.CutPrefix(t, "- "); ok {
			v = append(v, strings.Trim(strings.TrimSpace(s), `"'`))
		}
	}
	return v
}

// NetplanRoute: satu rute dari `netplan get <p>.routes`.
type NetplanRoute struct{ To, Via string }

// NetplanRoutes: hanya kunci to/via yang dikenali; ada kunci lain (metric,
// table, on-link, …) = ok false — rute rumit tidak disentuh.
func NetplanRoutes(out string) (rs []NetplanRoute, ok bool) {
	for _, l := range strings.Split(out, "\n") {
		t := strings.TrimSpace(l)
		if t == "" || t == "null" {
			continue
		}
		if s, isNew := strings.CutPrefix(t, "- "); isNew {
			rs = append(rs, NetplanRoute{})
			t = s
		}
		if len(rs) == 0 {
			return nil, false
		}
		k, v, found := strings.Cut(t, ":")
		if !found {
			return nil, false
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch strings.TrimSpace(k) {
		case "to":
			rs[len(rs)-1].To = v
		case "via":
			rs[len(rs)-1].Via = v
		default:
			return nil, false
		}
	}
	return rs, true
}

func isDefault4(to string) bool { return to == "default" || to == "0.0.0.0/0" }
func isDefault6(to string) bool { return to == "::/0" }

// isV6Route: rute "default" mengikuti keluarga alamat via-nya.
func isV6Route(r NetplanRoute) bool {
	if isDefault6(r.To) || strings.Contains(r.To, ":") {
		return true
	}
	return r.To == "default" && strings.Contains(r.Via, ":")
}

// NetplanSets: argumen `netplan set` (masing-masing "kunci=nilai") untuk
// <bagian>.<iface>. curAddrs/curRoutes: nilai sekarang, supaya keluarga yang
// tidak diubah (IPv6 "biarkan") tetap utuh.
func NetplanSets(section, iface string, w NetWant, curAddrs []string, curRoutes []NetplanRoute) ([]string, error) {
	if strings.ContainsAny(iface, ".") {
		return nil, fmt.Errorf("nama antarmuka bertitik tidak bisa diubah lewat netplan set")
	}
	p := section + "." + iface + "."
	var addrs []string
	var routes []NetplanRoute
	for _, a := range curAddrs {
		is6 := strings.Contains(a, ":")
		if is6 && w.Mode6 == "" {
			addrs = append(addrs, a)
		}
	}
	for _, r := range curRoutes {
		v6 := isV6Route(r)
		switch {
		case !v6 && isDefault4(r.To), v6 && isDefault6(r.To) || v6 && r.To == "default":
			if v6 && w.Mode6 == "" {
				routes = append(routes, r)
			}
		default:
			return nil, fmt.Errorf("%s punya rute tambahan (%s) — ubah di berkas netplan langsung", iface, r.To)
		}
	}
	sets := []string{}
	if w.Mode4 == "static" && w.S4 != nil {
		sets = append(sets, p+"dhcp4=false")
		addrs = append([]string{w.S4.Prefix.String()}, addrs...)
		routes = append([]NetplanRoute{{To: "default", Via: w.S4.Gateway.String()}}, routes...)
	} else {
		sets = append(sets, p+"dhcp4=true")
	}
	switch w.Mode6 {
	case "auto":
		sets = append(sets, p+"accept-ra=true")
	case "static":
		addrs = append(addrs, w.S6.Prefix.String())
		if w.S6.Gateway.IsValid() {
			routes = append(routes, NetplanRoute{To: "::/0", Via: w.S6.Gateway.String()})
		}
	}
	quote := func(v []string) string {
		var q []string
		for _, x := range v {
			q = append(q, `"`+x+`"`)
		}
		return "[" + strings.Join(q, ", ") + "]"
	}
	if len(addrs) > 0 {
		sets = append(sets, p+"addresses="+quote(addrs))
	} else {
		sets = append(sets, p+"addresses=null")
	}
	if len(routes) > 0 {
		var rs []string
		for _, r := range routes {
			rs = append(rs, `{to: "`+r.To+`", via: "`+r.Via+`"}`)
		}
		sets = append(sets, p+"routes=["+strings.Join(rs, ", ")+"]")
	} else {
		sets = append(sets, p+"routes=null")
	}
	sets = append(sets, p+"gateway4=null")
	if w.Mode6 != "" {
		sets = append(sets, p+"gateway6=null")
	}
	var dns []string
	if w.Mode4 == "static" && w.S4 != nil {
		for _, d := range w.S4.DNS {
			dns = append(dns, d.String())
		}
	}
	if len(dns) > 0 {
		sets = append(sets, p+"nameservers.addresses="+quote(dns))
	} else if w.Mode4 != "static" {
		sets = append(sets, p+"nameservers=null")
	}
	return sets, nil
}

// ParseNetWant: dari permintaan halaman (mode, address, gateway, dns,
// mode6, address6, gateway6).
func ParseNetWant(p map[string]string) (NetWant, error) {
	w := NetWant{Mode4: p["mode"], Mode6: p["mode6"]}
	switch w.Mode4 {
	case "dhcp":
	case "static":
		dns := strings.Fields(strings.ReplaceAll(p["dns"], ",", " "))
		s, err := ParseStatic(p["address"], p["gateway"], dns)
		if err != nil {
			return w, err
		}
		w.S4 = &s
	default:
		return w, fmt.Errorf("mode harus dhcp atau static")
	}
	if !ValidMode6(w.Mode6) {
		return w, fmt.Errorf("mode IPv6 harus kosong, auto, atau static")
	}
	if w.Mode6 == "static" {
		s, err := ParseStatic6(p["address6"], p["gateway6"])
		if err != nil {
			return w, err
		}
		w.S6 = &s
	}
	return w, nil
}

// netWantArgs: jumlah argumen job dari Args.
const netWantArgs = 7

// Args: bentuk argumen job — mode4 prefix gw dns mode6 prefix6 gw6, "-" = kosong.
func (w NetWant) Args() []string {
	a := []string{w.Mode4, "-", "-", "-", "-", "-", "-"}
	if w.S4 != nil {
		a[1], a[2] = w.S4.Prefix.String(), w.S4.Gateway.String()
		var ds []string
		for _, d := range w.S4.DNS {
			ds = append(ds, d.String())
		}
		if len(ds) > 0 {
			a[3] = strings.Join(ds, ",")
		}
	}
	if w.Mode6 != "" {
		a[4] = w.Mode6
	}
	if w.S6 != nil {
		a[5] = w.S6.Prefix.String()
		if w.S6.Gateway.IsValid() {
			a[6] = w.S6.Gateway.String()
		}
	}
	return a
}

// NetWantFromArgs: kebalikan Args — diperiksa ulang sepenuhnya di job.
func NetWantFromArgs(a []string) (NetWant, error) {
	if len(a) != netWantArgs {
		return NetWant{}, fmt.Errorf("argumen jaringan tidak sah: %v", a)
	}
	un := func(s string) string {
		if s == "-" {
			return ""
		}
		return s
	}
	return ParseNetWant(map[string]string{
		"mode": a[0], "address": un(a[1]), "gateway": un(a[2]), "dns": un(a[3]),
		"mode6": un(a[4]), "address6": un(a[5]), "gateway6": un(a[6]),
	})
}
