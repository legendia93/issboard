package catalog

import (
	"strings"
	"testing"

	"github.com/legendia93/issboard/internal/ops"
)

// Katalog dikurasi tangan: tiap entri harus lolos pagar yang sama dengan
// paket dari kotak cari, dan merujuk kategori yang ada.
func TestKatalogSah(t *testing.T) {
	cats := map[string]bool{}
	for _, c := range Categories {
		cats[c.ID] = true
	}
	ids, pkgs := map[string]bool{}, map[string]bool{}
	for _, x := range Tools {
		if err := ops.ValidPkgName("install", x.Pkg); err != nil {
			t.Errorf("%s: %v", x.ID, err)
		}
		if !cats[x.Cat] {
			t.Errorf("%s: kategori %q tidak ada", x.ID, x.Cat)
		}
		if ids[x.ID] || pkgs[x.Pkg] {
			t.Errorf("%s: id atau paket dobel", x.ID)
		}
		ids[x.ID], pkgs[x.Pkg] = true, true
		if x.Desc.ID == "" || x.Desc.EN == "" || x.More.ID == "" || x.More.EN == "" {
			t.Errorf("%s: deskripsi dua bahasa belum lengkap", x.ID)
		}
		switch x.Hint {
		case "", "zfs", "disks", "backup":
		default:
			t.Errorf("%s: hint %q tidak dikenal halaman", x.ID, x.Hint)
		}
	}
	if len(Pkgs()) > ops.AptMaxInfo {
		t.Errorf("katalog melebihi batas apt.info (%d)", ops.AptMaxInfo)
	}
}

func TestAppTemplat(t *testing.T) {
	cats := map[string]bool{}
	for _, c := range AppCategories {
		cats[c.ID] = true
	}
	for _, a := range Apps {
		if err := ops.ValidStackName(a.ID); err != nil {
			t.Errorf("%s: id bukan nama stack sah: %v", a.ID, err)
		}
		if !cats[a.Cat] {
			t.Errorf("%s: kategori %q tidak ada", a.ID, a.Cat)
		}
		c, err := a.Compose()
		if err != nil {
			t.Fatalf("%s: %v", a.ID, err)
		}
		if strings.Contains(c, "{{") || strings.Contains(c, ":latest") || strings.Contains(c, ":release") {
			t.Errorf("%s: compose memuat placeholder atau tag tak dipin", a.ID)
		}
		if !strings.Contains(c, "x-issboard-catalog: "+a.ID+"@"+a.Version) {
			t.Errorf("%s: penanda katalog hilang", a.ID)
		}
		if strings.Contains(c, "container_name") {
			t.Errorf("%s: container_name membuat dua pemasangan bentrok", a.ID)
		}
		for _, s := range a.Subs {
			sb, err := ops.ParseStackSub(s)
			if err != nil {
				t.Errorf("%s: %v", a.ID, err)
			}
			if !strings.Contains(c, "./"+sb.Name+":") {
				t.Errorf("%s: folder data %s tidak dipakai compose", a.ID, sb.Name)
			}
		}
		e1, err := a.Env(12345)
		if err != nil {
			t.Fatal(err)
		}
		e2, _ := a.Env(12345)
		if strings.Contains(e1, "{{") || !strings.Contains(e1, "APP_PORT=12345") {
			t.Errorf("%s: .env belum terisi: %q", a.ID, e1)
		}
		if strings.Contains(e1, "PASSWORD=") && e1 == e2 {
			t.Errorf("%s: rahasia tidak acak", a.ID)
		}
	}
}

func TestSecret(t *testing.T) {
	s, err := Secret(40)
	if err != nil || len(s) != 40 {
		t.Fatalf("%q %v", s, err)
	}
	for _, c := range s {
		if !strings.ContainsRune(alnum, c) {
			t.Fatalf("karakter di luar A-Za-z0-9: %q", s)
		}
	}
}
