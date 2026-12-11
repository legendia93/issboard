package apps

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	list, err := parse(strings.NewReader("# komentar\n\nsatu http://127.0.0.1:1/api/ops/summary tok1\ndua  https://x.example/s  tok2\n"))
	if err != nil || len(list) != 2 || list[1].ID != "dua" || list[1].Token != "tok2" {
		t.Fatalf("parse: %v %+v", err, list)
	}
	for _, bad := range []string{
		"satu http://x tok extra",
		"Satu http://x tok",
		"satu ftp://x tok",
		"satu http://x a\nsatu http://y b",
	} {
		if _, err := parse(strings.NewReader(bad)); err == nil {
			t.Errorf("harus ditolak: %q", bad)
		}
	}
}

func TestLoadMissing(t *testing.T) {
	list, err := LoadFile(filepath.Join(t.TempDir(), "tidak-ada"))
	if err != nil || list != nil {
		t.Fatalf("berkas tidak ada harus kosong tanpa galat: %v %v", list, err)
	}
	p := filepath.Join(t.TempDir(), "apps.conf")
	os.WriteFile(p, []byte("a http://127.0.0.1:1/s t\n"), 0o600)
	if list, err := LoadFile(p); err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
}

func TestClean(t *testing.T) {
	c := clean("x", Card{
		Status:    "ok",
		MasterURL: "javascript:alert(1)",
		Checks:    []Check{{ID: "wa", Status: "aneh"}},
		Todo: []Todo{
			{ID: "kosong", Count: 0, Severity: "crit"},
			{ID: "a", Count: 9, Severity: "crit", URL: "https://m.example/t",
				Items: []Item{{Title: "1"}, {Title: "2"}, {Title: "3"}, {Title: "4"}, {Title: "5"}, {Title: "6", URL: "data:x"}}},
		},
	})
	if c.Name != "x" || c.MasterURL != "" {
		t.Errorf("nama/url: %+v", c)
	}
	if c.Checks[0].Status != "warn" {
		t.Errorf("status tak dikenal harus warn, dapat %q", c.Checks[0].Status)
	}
	if len(c.Todo) != 1 || len(c.Todo[0].Items) != MaxItems {
		t.Errorf("todo kosong dibuang, item dibatasi: %+v", c.Todo)
	}
	if c.Status != "crit" {
		t.Errorf("vonis kartu harus ikut todo terburuk, dapat %q", c.Status)
	}
	r := Redact([]Card{c})[0]
	if r.Todo[0].Items != nil || r.Todo[0].URL != "" || r.Todo[0].Count != 9 {
		t.Errorf("redact: %+v", r.Todo[0])
	}
	if c.Todo[0].Items == nil {
		t.Error("redact tidak boleh mengubah aslinya")
	}
}

func TestFetchAll(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer benar" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Write([]byte(`{"app":"a","name":"Aplikasi","version":"1.0","status":"ok","checks":[],"todo":[]}`))
	}))
	defer ok.Close()
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(Timeout + time.Second):
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, ok.URL, http.StatusFound)
	}))
	defer redirect.Close()

	start := time.Now()
	cs := FetchAll(context.Background(), []App{
		{ID: "a", URL: ok.URL, Token: "benar"},
		{ID: "b", URL: ok.URL, Token: "salah"},
		{ID: "c", URL: slow.URL, Token: "x"},
		{ID: "d", URL: "http://127.0.0.1:1/", Token: "x"},
		{ID: "e", URL: redirect.URL, Token: "benar"},
	})
	if time.Since(start) > Timeout+time.Second {
		t.Error("app lambat menahan semua: harus paralel dengan batas waktu")
	}
	if cs[0].Name != "Aplikasi" || cs[0].Status != "ok" || cs[0].Error != "" {
		t.Errorf("a: %+v", cs[0])
	}
	for i, want := range []string{"", "token ditolak", "2 detik", "tidak menjawab", "galat 302"} {
		if i == 0 {
			continue
		}
		if cs[i].Status != "crit" || !strings.Contains(cs[i].Error, want) {
			t.Errorf("%s: ingin crit %q, dapat %+v", cs[i].ID, want, cs[i])
		}
	}
}
