package ops

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCatalogMark(t *testing.T) {
	root := t.TempDir()
	w := func(name, body string) {
		d := filepath.Join(root, name)
		_ = os.MkdirAll(d, 0o755)
		if err := os.WriteFile(filepath.Join(d, "compose.yaml"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w("foto", "# komentar\nx-issboard-catalog: immich@v3.4.2\nservices: {}\n")
	w("biasa", "services:\n  web:\n    image: nginx\n")
	w("palsu", "services:\n  x-issboard-catalog: immich@v1\n")
	got := map[string]string{}
	for _, s := range scanStacks([]StackRoot{{Dir: root}}) {
		got[s.Name] = s.Catalog
	}
	if got["foto"] != "immich@v3.4.2" || got["biasa"] != "" || got["palsu"] != "" {
		t.Fatalf("penanda katalog: %v", got)
	}
}

func TestParseStackSubs(t *testing.T) {
	ok, err := parseStackSubs([]string{"library:1M", "postgres:16K", "data"})
	if err != nil || len(ok) != 3 || ok[1].RecordSize != "16K" || ok[2].RecordSize != "" {
		t.Fatalf("%+v %v", ok, err)
	}
	own, err := parseStackSubs([]string{"config@1000", "data:1M@1000"})
	if err != nil || own[0].Owner != 1000 || own[0].RecordSize != "" || own[1].Owner != 1000 || own[1].RecordSize != "1M" || own[1].Name != "data" {
		t.Fatalf("%+v %v", own, err)
	}
	if StackDBSub([]string{"data@1000", "pg:16K@999"}) != "pg" {
		t.Error("DBSub dengan pemilik")
	}
	for _, bad := range [][]string{{"../etc"}, {"a/b"}, {"db:3K"}, {"Data"}, {"x", "x"}, {""}, {"x@0"}, {"x@65535"}, {"x@root"}, {"x@01000"}, {"x@-1"}, {"x@1000@1"}} {
		if _, err := parseStackSubs(bad); err == nil {
			t.Errorf("%v diterima", bad)
		}
	}
}
