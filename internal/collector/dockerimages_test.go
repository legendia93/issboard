package collector

import "testing"

func TestParseImages(t *testing.T) {
	ib := []byte(`[
	 {"Id":"sha256:a","RepoTags":["postgres:18-alpine"],"Size":300,"SharedSize":100,"Created":1},
	 {"Id":"sha256:b","RepoTags":["<none>:<none>"],"Size":50,"SharedSize":-1,"Created":2},
	 {"Id":"sha256:c","RepoTags":["local/app:v2","local/app:latest"],"Size":900,"SharedSize":0,"Created":3}]`)
	cb := []byte(`[{"Names":["/db"],"ImageID":"sha256:a"},{"Names":["/db2"],"ImageID":"sha256:a"}]`)
	got, err := parseImages(ib, cb, []string{"restic/*"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].ID != "sha256:c" || got[0].Kind != "rollback" || got[0].Tags[0] != "local/app:latest" {
		t.Fatalf("%+v", got)
	}
	if got[1].Kind != "used" || len(got[1].UsedBy) != 2 || got[1].Shared != 100 {
		t.Fatalf("%+v", got[1])
	}
	if got[2].Kind != "dangling" || len(got[2].Tags) != 0 || got[2].Shared != -1 {
		t.Fatalf("%+v", got[2])
	}
}
