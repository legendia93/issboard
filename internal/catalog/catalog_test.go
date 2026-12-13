package catalog

import (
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
