package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/legendia93/issboard/internal/catalog"
	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/config"
)

func TestParseListen(t *testing.T) {
	in := `  sl  local_address rem_address   st tx_queue rx_queue
   0: 00000000:08FB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0
   1: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0
   2: 0100007F:C350 0100007F:1F90 01 00000000:00000000 00:00000000 00000000     0
`
	used := map[int]bool{}
	parseListen(bufio.NewScanner(strings.NewReader(in)), "0A", used)
	if !used[2299] || !used[8080] || used[50000] || len(used) != 2 {
		t.Fatalf("port LISTEN salah baca: %v", used)
	}
}

func TestAppInstallDitolak(t *testing.T) {
	s := New(config.Config{Demo: true}, collector.NewCache(), nil)
	call := func(body string) error {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		_, err := s.actAppInstall(r, "t")
		return err
	}
	for body, want := range map[string]string{
		`{"app":"wordpress","name":"wp"}`:                          "tidak dikenal",
		`{"app":"immich","name":"Foto Saya"}`:                      "tidak sah",
		`{"app":"immich","name":"foto","ports":{"APP_PORT":80}}`:   "1024",
		`{"app":"immich","name":"foto","ports":{"DB_PORT":5432}}`:  "tidak dikenal",
		`{"app":"forgejo","name":"git","ports":{"SSH_PORT":3000}}`: "dua kali",
		`{"app":"nextcloud","name":"awan","host":"x;rm -rf"}`:      "host tidak sah",
		`{"app":"vaultwarden","name":"vault"}`:                     "sudah ada",
		`{"app":"immich","name":"foto","pool":"lain"}`:             "tidak tersedia",
		`{"app":"immich","name":"foto","where":"kolam/media"}`:     "bukan akar stack",
		`{"app":"immich","name":"db","where":"kolam/prod"}`:        "nama db",
		`{"app":"immich","name":"foto","where":"kolam/../x"}`:      "bukan nama dataset",
	} {
		if err := call(body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: galat %v, mau %q", body, err, want)
		}
	}
	if err := call(`{"app":"nextcloud","name":"awan","pool":"kolam","host":"192.168.1.5","ports":{"APP_PORT":8443}}`); err != nil {
		t.Fatalf("pemasangan sah ditolak: %v", err)
	}
	if err := call(`{"app":"immich","name":"foto","where":"kolam/prod"}`); err != nil {
		t.Fatalf("pemasangan ke akar pilihan ditolak: %v", err)
	}
}

func TestAppUpdate(t *testing.T) {
	s := New(config.Config{Demo: true}, collector.NewCache(), nil)
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"vault"}`))
	if out, err := s.actAppUpdate(r, "t"); err != nil || !strings.Contains(out, "1.36.0 → 1.37.5") {
		t.Fatalf("perbarui vault: %q %v", out, err)
	}
	r = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"app-a"}`))
	if _, err := s.actAppUpdate(r, "t"); err == nil || !strings.Contains(err.Error(), "bukan") && !strings.Contains(err.Error(), "tidak dibuat") {
		t.Fatalf("stack biasa diperbarui dari katalog: %v", err)
	}
}

// App yang dipasang di luar katalog dikenali dari image-nya; alat yang
// dipakai lewat Docker (restic) ditandai.
func TestCatalogManual(t *testing.T) {
	s := New(config.Config{Demo: true}, collector.NewCache(), nil)
	w := httptest.NewRecorder()
	s.handleCatalog(w, httptest.NewRequest(http.MethodGet, "/", nil))
	var resp catalogResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	for _, a := range resp.Apps {
		if a.ID == "immich" {
			if len(a.Installed) != 1 || !a.Installed[0].Manual || a.Installed[0].Version != "v2.7.5" || a.Installed[0].Total != 2 {
				t.Fatalf("immich manual: %+v", a.Installed)
			}
		}
	}
	for _, x := range resp.Tools {
		if x.ID == "restic" && x.Docker != "restic/restic:0.18.1" {
			t.Fatalf("restic lewat Docker: %+v", x)
		}
	}
}

func TestSplitImage(t *testing.T) {
	for in, want := range map[string][2]string{
		"ghcr.io/immich-app/immich-server:v2.7.5":   {"ghcr.io/immich-app/immich-server", "v2.7.5"},
		"docker.io/library/nextcloud:35-apache":     {"nextcloud", "35-apache"},
		"localhost:5000/x/y":                        {"localhost:5000/x/y", ""},
		"vaultwarden/server:1.37.5@sha256:abcdef01": {"vaultwarden/server", "1.37.5"},
	} {
		r, tg := catalog.SplitImage(in)
		if r != want[0] || tg != want[1] {
			t.Errorf("%s → %s %s", in, r, tg)
		}
	}
}
