package ops

import (
	"strings"
	"testing"
)

func TestParseStatic6(t *testing.T) {
	for _, c := range []struct{ a, g string }{
		{"2001:db8::10/64", ""},
		{"2001:db8::10/64", "fe80::1"},
		{"2001:db8::10/64", "2001:db8::1"},
		{"2001:db8:0:1::10/56", ""},
	} {
		if _, err := ParseStatic6(c.a, c.g); err != nil {
			t.Errorf("%s via %s: %v", c.a, c.g, err)
		}
	}
	for _, c := range []struct{ a, g string }{
		{"192.168.1.10/24", ""},
		{"2001:db8::10", ""},
		{"2001:db8::10/32", ""},
		{"fe80::10/64", ""},
		{"2001:db8::10/64", "2001:db9::1"},
		{"2001:db8::10/64", "2001:db8::10"},
		{"2001:db8::10/64", "fe80::1%eth0"},
		{"2001:db8::10/64", "10.0.0.1"},
	} {
		if _, err := ParseStatic6(c.a, c.g); err == nil {
			t.Errorf("lolos: %s via %s", c.a, c.g)
		}
	}
}

func TestNetWantArgsBolakBalik(t *testing.T) {
	w, err := ParseNetWant(map[string]string{"mode": "static", "address": "192.168.1.10/24", "gateway": "192.168.1.1",
		"dns": "1.1.1.1, 2606:4700::1111", "mode6": "static", "address6": "2001:db8::10/64", "gateway6": "fe80::1"})
	if err != nil {
		t.Fatal(err)
	}
	a := w.Args()
	if strings.Join(a, " ") != "static 192.168.1.10/24 192.168.1.1 1.1.1.1,2606:4700::1111 static 2001:db8::10/64 fe80::1" {
		t.Fatalf("args: %v", a)
	}
	w2, err := NetWantFromArgs(a)
	if err != nil || strings.Join(w2.Args(), " ") != strings.Join(a, " ") {
		t.Fatalf("bolak-balik: %v %v", w2.Args(), err)
	}
	d, _ := ParseNetWant(map[string]string{"mode": "dhcp"})
	if strings.Join(d.Args(), " ") != "dhcp - - - - - -" {
		t.Fatalf("dhcp: %v", d.Args())
	}
	for _, p := range []map[string]string{
		{"mode": "dhcp", "mode6": "off"},
		{"mode": "dhcp", "mode6": "static", "address6": "x"},
		{"mode": "manual"},
	} {
		if _, err := ParseNetWant(p); err == nil {
			t.Errorf("lolos: %v", p)
		}
	}
}

func TestRewriteIfupdown6(t *testing.T) {
	src := "auto lo\niface lo inet loopback\n\nauto eth0\niface eth0 inet dhcp\n\niface eth0 inet6 auto\n\tprivext 2\n"
	s6, _ := ParseStatic6("2001:db8::10/64", "fe80::1")
	got := RewriteIfupdown6(src, "eth0", "static", &s6)
	want := "auto lo\niface lo inet loopback\n\nauto eth0\niface eth0 inet dhcp\n\niface eth0 inet6 static\n\taddress 2001:db8::10/64\n\tgateway fe80::1\n"
	if got != want {
		t.Fatalf("static:\n%s", got)
	}
	// Belum ada blok inet6 → ditambahkan; inet tidak tersentuh.
	got = RewriteIfupdown6("auto eth0\niface eth0 inet dhcp\n", "eth0", "auto", nil)
	if got != "auto eth0\niface eth0 inet dhcp\n\niface eth0 inet6 auto\n" {
		t.Fatalf("tambah:\n%q", got)
	}
}

func TestSplitNMTerse(t *testing.T) {
	f := SplitNMTerse(`eth0:3b1c-77:/etc/NetworkManager/system-connections/Kabel\: rumah.nmconnection`)
	if len(f) != 3 || f[2] != "/etc/NetworkManager/system-connections/Kabel: rumah.nmconnection" {
		t.Fatalf("%q", f)
	}
}

func TestNMModifyArgs(t *testing.T) {
	w, _ := ParseNetWant(map[string]string{"mode": "static", "address": "192.168.1.10/24", "gateway": "192.168.1.1",
		"dns": "1.1.1.1 2606:4700::1111", "mode6": "auto"})
	got := strings.Join(NMModifyArgs("u-1", w), "|")
	want := "connection|modify|u-1|ipv4.method|manual|ipv4.addresses|192.168.1.10/24|ipv4.gateway|192.168.1.1|ipv4.dns|1.1.1.1" +
		"|ipv6.method|auto|ipv6.addresses||ipv6.gateway||ipv6.dns|2606:4700::1111"
	if got != want {
		t.Fatalf("\n%s\n%s", got, want)
	}
	d, _ := ParseNetWant(map[string]string{"mode": "dhcp"})
	if got := strings.Join(NMModifyArgs("u-1", d), "|"); got != "connection|modify|u-1|ipv4.method|auto|ipv4.addresses||ipv4.gateway||ipv4.dns|" {
		t.Fatalf("dhcp: %s", got)
	}
}

func TestNetplanSets(t *testing.T) {
	cur := NetplanList("- 192.168.1.50/24\n- \"2001:db8::5/64\"\n")
	routes, ok := NetplanRoutes("- to: default\n  via: 192.168.1.1\n- to: \"::/0\"\n  via: fe80::1\n")
	if !ok || len(cur) != 2 || len(routes) != 2 {
		t.Fatalf("parse: %v %v %v", cur, routes, ok)
	}
	// IPv4 statis, IPv6 dibiarkan: alamat & rute v6 lama tetap.
	w, _ := ParseNetWant(map[string]string{"mode": "static", "address": "192.168.1.10/24", "gateway": "192.168.1.1", "dns": "9.9.9.9"})
	sets, err := NetplanSets("ethernets", "eth0", w, cur, routes)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(sets, "\n")
	for _, want := range []string{
		"ethernets.eth0.dhcp4=false",
		`ethernets.eth0.addresses=["192.168.1.10/24", "2001:db8::5/64"]`,
		`ethernets.eth0.routes=[{to: "default", via: "192.168.1.1"}, {to: "::/0", via: "fe80::1"}]`,
		"ethernets.eth0.gateway4=null",
		`ethernets.eth0.nameservers.addresses=["9.9.9.9"]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("tidak ada %q di:\n%s", want, got)
		}
	}
	if strings.Contains(got, "gateway6") || strings.Contains(got, "192.168.1.50") {
		t.Errorf("v6 dibiarkan tapi tersentuh / alamat lama tersisa:\n%s", got)
	}
	// DHCP + IPv6 otomatis: semua alamat & rute statis dibuang.
	d, _ := ParseNetWant(map[string]string{"mode": "dhcp", "mode6": "auto"})
	sets, _ = NetplanSets("ethernets", "eth0", d, cur, routes)
	got = strings.Join(sets, "\n")
	for _, want := range []string{"dhcp4=true", "accept-ra=true", "addresses=null", "routes=null", "gateway6=null", "nameservers=null"} {
		if !strings.Contains(got, want) {
			t.Errorf("tidak ada %q di:\n%s", want, got)
		}
	}
	// Rute tambahan / kunci lanjutan → ditolak.
	if _, err := NetplanSets("ethernets", "eth0", d, nil, []NetplanRoute{{To: "10.8.0.0/24", Via: "192.168.1.2"}}); err == nil {
		t.Error("rute tambahan lolos")
	}
	if _, ok := NetplanRoutes("- to: default\n  via: 192.168.1.1\n  metric: 100\n"); ok {
		t.Error("metric lolos")
	}
	if _, err := NetplanSets("vlans", "eth0.10", d, nil, nil); err == nil {
		t.Error("nama bertitik lolos")
	}
}
