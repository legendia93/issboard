package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/config"
	"github.com/legendia93/issboard/internal/ops"
)

// Keadaan iss 14 Desember 2026, disederhanakan.
func TestClassifyFolder(t *testing.T) {
	cs := []collector.Container{
		{Name: "aksflow-app", Project: "aksflow", WorkDir: "/t/prod/aksflow", Mounts: []string{"/t/prod/aksflow/uploads", "/t/prod/monitoring/targets"}},
		{Name: "aksflow-db", Project: "aksflow", WorkDir: "/t/prod/aksflow", Mounts: []string{"/t/prod/db/aksflow"}},
		{Name: "vm", Project: "monitoring", WorkDir: "/t/prod/monitoring", Mounts: []string{"/t/prod/monitoring/vmdata", "/t/prod/monitoring/targets"}},
		{Name: "immich_postgres", Project: "immich", WorkDir: "/t/self/immich", Mounts: []string{"/t/self/db/immich"}},
		{Name: "lepas", Mounts: []string{"/t/prod/lepas/data"}},
	}
	ds := map[string]bool{"t/prod/ngiri": true}
	for _, c := range []struct {
		ds, mp, name string
		compose      bool
		want         string
	}{
		{"t/prod/aksflow", "/t/prod/aksflow", "uploads", false, ops.FolderApp},
		{"t/prod/monitoring", "/t/prod/monitoring", "vmdata", false, ops.FolderApp},
		{"t/prod/monitoring", "/t/prod/monitoring", "targets", false, ops.FolderShared}, // aksflow ikut menulis
		{"t/self/db", "/t/self/db", "immich", false, ops.FolderShared},                  // DB menumpang di dataset bersama
		{"t/prod/db/aksflow", "/t/prod/db/aksflow", "18", false, ops.FolderInner},
		{"t/prod", "/t/prod", "ngiri.issboard-lama-20261213-162155", false, ops.FolderOld},
		{"t/prod", "/t/prod", "appbaru", true, ops.FolderShared}, // app sebagai folder
		{"t/prod/aksflow", "/t/prod/aksflow", "kosong", false, ops.FolderUnused},
		{"t/prod/lepas", "/t/prod/lepas", "data", false, ops.FolderShared}, // container tanpa proyek, tanpa pemilik
	} {
		f := ops.Folder{Name: c.name, Compose: c.compose}
		classifyFolder(&f, c.ds, c.mp, cs, ds)
		if f.Kind != c.want {
			t.Errorf("%s/%s: %s, mau %s (proyek %v)", c.ds, c.name, f.Kind, c.want, f.Projects)
		}
		if c.want == ops.FolderOld && !f.Converted {
			t.Errorf("%s: dataset pengganti tidak dikenali", c.name)
		}
	}
	for n, want := range map[string]string{"data.issboard-lama-20261213-231939": "data", "a.b.issboard-lama-20261213-231939": "a.b", "data.issboard-lama-2026": "", "data": ""} {
		if b, _ := ops.LeftoverBase(n); b != want {
			t.Errorf("LeftoverBase(%s) = %q", n, b)
		}
	}
}

func TestFolderDestroyOldDitolak(t *testing.T) {
	s := New(config.Config{Demo: true}, collector.NewCache(), nil)
	call := func(body string) error {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		_, err := s.actFolderDestroyOld(r, "t")
		return err
	}
	for body, want := range map[string]string{
		`{"items":[]}`: "1–32",
		`{"items":[{"dataset":"pool-cepat/app","name":"app-lama"}]}`:                                                                                                            "bukan sisa konversi",
		`{"items":[{"dataset":"pool-cepat/app","name":"x.issboard-lama-20261213-231939"}]}`:                                                                                     "tidak ada",
		`{"items":[{"dataset":"pool-cepat/app","name":"unggahan.issboard-lama-20261213-231939"},{"dataset":"pool-cepat/app","name":"unggahan.issboard-lama-20261213-231939"}]}`: "dua kali",
	} {
		if err := call(body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: galat %v, mau %q", body, err, want)
		}
	}
	if err := call(`{"items":[{"dataset":"pool-cepat/app","name":"unggahan.issboard-lama-20261213-231939"},{"dataset":"pool-cepat/basis-data","name":"galeri.issboard-lama-20261213-163755"}]}`); err != nil {
		t.Fatal(err)
	}
}

func TestFolderConvertManyDitolak(t *testing.T) {
	s := New(config.Config{Demo: true}, collector.NewCache(), nil)
	call := func(body string) error {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		_, err := s.actFolderConvertMany(r, "t")
		return err
	}
	for body, want := range map[string]string{
		`{"items":[]}`: "1–16",
		`{"items":[{"dataset":"pool-cepat/basis-data","name":"18"}]}`:                                               "data container",
		`{"items":[{"dataset":"pool-cepat/app","name":"unggahan.issboard-lama-20261213-231939"}]}`:                  "sisa konversi",
		`{"items":[{"dataset":"pool-cepat/app","name":"tidak-ada"}]}`:                                               "tidak ada",
		`{"items":[{"dataset":"pool-cepat/app","name":"app-baru"},{"dataset":"pool-cepat/app","name":"app-baru"}]}`: "dua kali",
	} {
		if err := call(body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: galat %v, mau %q", body, err, want)
		}
	}
	if err := call(`{"items":[{"dataset":"pool-cepat/app","name":"app-baru"},{"dataset":"pool-cepat/app/unggahan","name":"foto"}]}`); err != nil {
		t.Fatal(err)
	}
}
