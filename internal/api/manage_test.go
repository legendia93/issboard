package api

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/config"
)

// Semua endpoint bermutasi. Menambah endpoint baru TANPA menambahkannya di
// sini berarti ia tidak ikut dikunci — jadi daftar ini sengaja ditulis tangan.
var mutasi = []struct{ path, body string }{
	{"/api/v1/containers/web/stop", ""},
	{"/api/v1/containers/web/start", ""},
	{"/api/v1/containers/web/restart", ""},
	{"/api/v1/containers/web/remove", ""},
	{"/api/v1/pools/kolam/scrub/start", ""},
	{"/api/v1/pools/kolam/scrub/stop", ""},
	{"/api/v1/smart/short", `{"device":"/dev/sda"}`},
	{"/api/v1/smart/refresh", ""},
	{"/api/v1/arc", `{"max_bytes":0}`},
	{"/api/v1/snapshots", `{"dataset":"pool-cepat/app","tag":"uji"}`},
	{"/api/v1/snapshots/destroy", `{"snapshot":"pool-cepat/app@issboard_x"}`},
	{"/api/v1/datasets", `{"parent":"pool-cepat","name":"baru","props":{"compression":"zstd"}}`},
	{"/api/v1/datasets/props", `{"dataset":"pool-cepat/app","prop":"atime","value":"off"}`},
	{"/api/v1/datasets/destroy", `{"dataset":"pool-cepat/media"}`},
	{"/api/v1/folders/destroy", `{"dataset":"pool-cepat/app","name":"app-lama"}`},
	{"/api/v1/sanoid/run", ""},
	{"/api/v1/settings/notify", `{"values":{"ISSBOARD_TELEGRAM_CHAT_ID":"-100123"}}`},
	{"/api/v1/settings/notify/test", ""},
	{"/api/v1/settings/app", `{"values":{"alert_repeat":"6h"}}`},
	{"/api/v1/cleaner/host/apt-clean", ""},
	{"/api/v1/cleaner/host/autoremove", ""},
	{"/api/v1/cleaner/host/purge", ""},
	{"/api/v1/cleaner/host/journal", `{"bytes":209715200}`},
	{"/api/v1/cleaner/images", `{"ids":["sha256:a2` + pad + `"]}`},
	{"/api/v1/cleaner/volume", `{"name":"lama_cache"}`},
	{"/api/v1/cleaner/prune/images", ""},
	{"/api/v1/cleaner/prune/containers", ""},
	{"/api/v1/cleaner/prune/build", ""},
	{"/api/v1/reboot/schedule", `{"at":0}`},
	{"/api/v1/reboot/cancel", ""},
	{"/api/v1/backup/save", backupBody},
	{"/api/v1/backup/dbenv", `{"status_path":"/srv/backup/status.json"}`},
	{"/api/v1/backup/timer", `{"on":true}`},
	{"/api/v1/backup/init", ""},
	{"/api/v1/backup/run", ""},
	{"/api/v1/backup/uji", ""},
}

const backupBody = `{"r2":{"account":"0123456789abcdef0123456789abcdef","bucket":"backup-pg","key_id":"KUNCIRAHASIAR2X","secret":"SECRETRAHASIAR2XXXXXXXXXX"},"password":"SANDIRAHASIA-123","stacks":[{"name":"app","container":"app-db","user":"auto"}]}`

// Kunci terpenting fase 7: tanpa sesi harus 401, bukan 200 yang diam-diam
// bekerja. Diuji di mode demo DAN mode sungguhan tanpa berkas kredensial.
func TestMutasiTanpaSesi401(t *testing.T) {
	demo := config.Default()
	demo.Demo = true
	nyata := config.Default()
	nyata.AuthFile = filepath.Join(t.TempDir(), "tidak-ada")

	for nama, cfg := range map[string]config.Config{"demo": demo, "tanpa-kredensial": nyata} {
		h := srv(cfg)
		for _, m := range mutasi {
			if w := post(h, m.path, m.body, nil); w.Code != http.StatusUnauthorized {
				t.Errorf("%s %s: HTTP %d, harus 401", nama, m.path, w.Code)
			}
		}
	}
}

// GET ke endpoint aksi tidak boleh menjalankan apa pun: prefetch browser dan
// crawler memakai GET.
func TestAksiBukanGET(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = true
	h := srv(cfg)
	for _, m := range mutasi {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, m.path, nil))
		if w.Code == http.StatusOK && strings.Contains(w.Body.String(), `"ok": true`) {
			t.Errorf("GET %s menjalankan aksi", m.path)
		}
	}
}

func TestAksiDenganSesiDemo(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = true
	h := srv(cfg)

	ck, csrf, code := login(t, h, "demo", "demo")
	if code != http.StatusOK {
		t.Fatalf("login demo gagal: %d", code)
	}
	// Sesi tanpa token CSRF: ditolak.
	if w := post(h, "/api/v1/containers/web/stop", "", map[string]string{"Cookie": ck}); w.Code != http.StatusForbidden {
		t.Errorf("tanpa CSRF: HTTP %d, harus 403", w.Code)
	}
	// Dari situs lain, walau membawa token: ditolak.
	if w := post(h, "/api/v1/containers/web/stop", "", map[string]string{
		"Cookie": ck, "X-CSRF-Token": csrf, "Origin": "https://jahat.example"}); w.Code != http.StatusForbidden {
		t.Errorf("origin asing: HTTP %d, harus 403", w.Code)
	}

	ok := map[string]string{"Cookie": ck, "X-CSRF-Token": csrf}
	for _, m := range mutasi {
		if w := post(h, m.path, m.body, ok); w.Code != http.StatusOK {
			t.Errorf("%s dengan sesi: HTTP %d %s", m.path, w.Code, w.Body.String())
		}
	}
	// Aksi yang tidak dikenal tetap 400 walau sudah masuk.
	if w := post(h, "/api/v1/containers/web/exec", "", ok); w.Code != http.StatusBadRequest {
		t.Errorf("aksi tak dikenal: HTTP %d, harus 400", w.Code)
	}
	for _, m := range []struct{ path, body string }{
		{"/api/v1/arc", `{"max_bytes":1}`},
		{"/api/v1/snapshots", `{"dataset":"pool-cepat/tidak-ada"}`},
		{"/api/v1/snapshots", `{"dataset":"pool-cepat/app","tag":"-r"}`},
		{"/api/v1/snapshots/destroy", `{"snapshot":"pool-cepat/app"}`},
		{"/api/v1/datasets", `{"parent":"pool-cepat","name":"../x"}`},
		{"/api/v1/datasets", `{"parent":"pool-cepat","name":"x","props":{"mountpoint":"/"}}`},
		{"/api/v1/datasets/props", `{"dataset":"pool-cepat/app","prop":"mountpoint","value":"/"}`},
		{"/api/v1/datasets/destroy", `{"dataset":"pool-cepat"}`},         // akar pool
		{"/api/v1/datasets/destroy", `{"dataset":"pool-cepat/app"}`},     // punya anak (unggahan)
		{"/api/v1/datasets/destroy", `{"dataset":"pool-cepat/tak-ada"}`}, // tidak ada
		{"/api/v1/folders/destroy", `{"dataset":"pool-cepat/app","name":"../etc"}`},
		{"/api/v1/folders/destroy", `{"dataset":"pool-cepat/app","name":"tak-ada"}`},
		{"/api/v1/folders/destroy", `{"dataset":"pool-cepat/tak-ada","name":"app-lama"}`},
		{"/api/v1/settings/notify", `{"values":{"ISSBOARD_TELEGRAM_CHAT_ID":"-1\nLD_PRELOAD=x"}}`},
		{"/api/v1/settings/notify", `{"values":{"PATH":"/tmp"}}`},
		{"/api/v1/settings/app", `{"values":{"history_file":"/tmp/x"}}`},
		{"/api/v1/settings/app", `{"values":{}}`},
		{"/api/v1/settings/app", `{"values":{"clean_keep":"alpine; rm -rf /"}}`},
		{"/api/v1/cleaner/host/exec", ""},
		{"/api/v1/cleaner/host/journal", `{"bytes":1024}`},                         // di bawah batas
		{"/api/v1/cleaner/images", `{"ids":["sha256:a1` + pad + `"]}`},             // dipakai toko-app-1
		{"/api/v1/cleaner/images", `{"ids":["sha256:c1` + pad + `"]}`},             // terkunci restic/*
		{"/api/v1/cleaner/images", `{"ids":["sha256:a2` + pad + `","sha256:zz"]}`}, // satu tak ada → semua batal
		{"/api/v1/cleaner/images", `{"ids":[]}`},
		{"/api/v1/cleaner/volume", `{"name":"toko_pgdata"}`}, // masih dirujuk
		{"/api/v1/cleaner/volume", `{"name":"tak-ada"}`},
		{"/api/v1/cleaner/prune/volumes", ""},             // prune volume massal sengaja tidak ada
		{"/api/v1/reboot/schedule", `{"at":1}`},           // masa lalu
		{"/api/v1/reboot/schedule", `{"at":99999999999}`}, // > 7 hari
	} {
		if w := post(h, m.path, m.body, ok); w.Code != http.StatusBadRequest {
			t.Errorf("%s %s: HTTP %d, harus 400", m.path, m.body, w.Code)
		}
	}
}

// Keadaan kredensial bukan untuk siapa pun yang bisa membuka dashboard baca.
func TestPengaturanButuhSesi(t *testing.T) {
	cfg := config.Default()
	cfg.Demo = true
	h := srv(cfg)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("tanpa sesi: HTTP %d, harus 401", w.Code)
	}

	ck, _, _ := login(t, h, "demo", "demo")
	r := httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil)
	r.Header.Set("Cookie", ck)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"alert_repeat"`) ||
		!strings.Contains(w.Body.String(), "ISSBOARD_TELEGRAM_TOKEN") {
		t.Errorf("dengan sesi: HTTP %d %s", w.Code, w.Body.String())
	}
}

func TestFolderUsers(t *testing.T) {
	cs := []collector.Container{
		{Name: "panoto", WorkDir: "/tank/prod/panoto"},
		{Name: "panoto-db", Mounts: []string{"/tank/prod/db/panoto"}},
		{Name: "lain", Mounts: []string{"/tank/prod/panoto-lama/data"}},
		{Name: "isi", Mounts: []string{"/tank/prod/ngiri/storage"}},
	}
	if got := folderUsers(cs, "/tank/prod/panoto"); len(got) != 1 || got[0] != "panoto" {
		t.Fatalf("panoto = %v", got) // panoto-lama bukan di dalam panoto
	}
	if got := folderUsers(cs, "/tank/prod/ngiri"); len(got) != 1 || got[0] != "isi" {
		t.Fatalf("ngiri = %v", got)
	}
	if got := folderUsers(cs, "/tank/prod/buwohan"); len(got) != 0 {
		t.Fatalf("buwohan = %v", got)
	}
}
