package apps

import (
	"strings"
	"testing"

	"github.com/legendia93/issboard/internal/health"
)

func TestFindingsHanyaYangPerluDitindak(t *testing.T) {
	fs := Findings(Demo())
	got := map[string]health.Finding{}
	for _, f := range fs {
		got[f.Key] = f
	}
	want := map[string]health.Level{
		"app.todo.langganan.invoices-claimed": health.Warn,
		"app.check.pesan.wa":                  health.Crit,
		"app.down.galeri":                     health.Crit,
	}
	if len(got) != len(want) {
		t.Fatalf("temuan: %v", got)
	}
	for k, lv := range want {
		if got[k].Level != lv {
			t.Errorf("%s: dapat %q, mau %q", k, got[k].Level, lv)
		}
		if !strings.HasPrefix(k, HoldPrefix) {
			t.Errorf("%s tanpa awalan tahan", k)
		}
	}
	d := got["app.todo.langganan.invoices-claimed"].Detail
	if !strings.Contains(d, "2 menunggu — Usaha Contoh A, Usaha Contoh B") || !strings.Contains(d, "https://langganan.example/master/tagihan") {
		t.Errorf("rincian todo: %q", d)
	}
}

func TestFindingsVonisTanpaPenjelasan(t *testing.T) {
	fs := Findings([]Card{{ID: "x", Name: "X", Status: "crit"}})
	if len(fs) != 1 || fs[0].Key != "app.status.x" || fs[0].Level != health.Crit {
		t.Fatalf("vonis crit tanpa cek harus jadi temuan: %+v", fs)
	}
	// Vonis yang sudah dijelaskan cek tidak digandakan.
	fs = Findings([]Card{{ID: "x", Name: "X", Status: "warn", Checks: []Check{{ID: "a", Label: "A", Status: "warn"}}}})
	if len(fs) != 1 || fs[0].Key != "app.check.x.a" {
		t.Fatalf("tidak boleh dobel: %+v", fs)
	}
}
