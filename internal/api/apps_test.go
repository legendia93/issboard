package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/legendia93/issboard/internal/config"
)

func getApps(t *testing.T, h http.Handler, cookie string) appsResponse {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	if cookie != "" {
		r.Header.Set("Cookie", cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var out appsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("HTTP %d: %v", w.Code, err)
	}
	return out
}

// Tanpa sesi: hanya vonis + jumlah. Rincian bisnis & tautan master setelah login.
func TestAppsRedaksi(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = true
	h := srv(cfg)

	pub := getApps(t, h, "")
	if !pub.Configured || pub.Authenticated || len(pub.Apps) == 0 {
		t.Fatalf("demo publik: %+v", pub)
	}
	for _, a := range pub.Apps {
		if a.MasterURL != "" {
			t.Errorf("%s: tautan master bocor tanpa login", a.ID)
		}
		for _, td := range a.Todo {
			if td.Items != nil || td.URL != "" || td.Count == 0 {
				t.Errorf("%s/%s: rincian bocor atau jumlah hilang: %+v", a.ID, td.ID, td)
			}
		}
	}

	ck, _, _ := login(t, h, "demo", "demo")
	in := getApps(t, h, ck)
	if !in.Authenticated || in.Apps[0].MasterURL == "" || in.Apps[0].Todo[0].Items == nil {
		t.Errorf("setelah login rincian harus ada: %+v", in.Apps[0])
	}
}

func TestAppsBerkas(t *testing.T) {
	cfg := config.Default()
	cfg.AuthFile = filepath.Join(t.TempDir(), "auth")
	cfg.AppsFile = filepath.Join(t.TempDir(), "tidak-ada")
	if out := getApps(t, srv(cfg), ""); out.Configured || out.Error != "" || out.Apps == nil {
		t.Errorf("tanpa berkas = tidak diatur, apps [] bukan null: %+v", out)
	}

	cfg.AppsFile = filepath.Join(t.TempDir(), "apps.conf")
	os.WriteFile(cfg.AppsFile, []byte("rusak\n"), 0o600)
	if out := getApps(t, srv(cfg), ""); !out.Configured || out.Error == "" {
		t.Errorf("berkas rusak harus terlihat: %+v", out)
	}
}
