package collector

import (
	"strings"
	"testing"
)

func TestKeepMatch(t *testing.T) {
	keep := []string{"restic/*", "rclone/*", "alpine", "postgres:*"}
	for tag, want := range map[string]string{
		"restic/restic:0.18.1":       "restic/*",
		"rclone/rclone:latest":       "rclone/*",
		"alpine:3.20":                "alpine",
		"postgres:15-alpine":         "postgres:*",
		"local/panoto:v0.87":         "",
		"alpinelinux/build:1":        "",
		"localhost:5000/alpine:3":    "",
		"prom/snmp-exporter:v0.26.0": "",
	} {
		if got := KeepMatch(keep, tag); got != want {
			t.Errorf("%s: %q, harus %q", tag, got, want)
		}
	}
}

const dfJSON = `{
 "Images":[
  {"Id":"sha256:aa","RepoTags":["local/panoto:v0.88"],"Size":400,"Created":1},
  {"Id":"sha256:bb","RepoTags":["local/panoto:v0.87"],"Size":390,"Created":1},
  {"Id":"sha256:cc","RepoTags":["restic/restic:0.18.1"],"Size":40,"Created":1},
  {"Id":"sha256:dd","RepoTags":["<none>:<none>"],"Size":10,"Created":1},
  {"Id":"sha256:ee","RepoTags":["victoriametrics/victoria-metrics:v1"],"Size":20,"Created":1},
  {"Id":"sha256:ff","RepoTags":["alpine:3"],"Size":8,"Created":1}
 ],
 "Containers":[
  {"Names":["/panoto-app-1"],"Image":"local/panoto:v0.88","ImageID":"sha256:aa","State":"running","Status":"Up"},
  {"Names":["/sekali"],"Image":"alpine:3","ImageID":"sha256:ff","State":"exited","Status":"Exited (0)","SizeRw":5}
 ],
 "Volumes":[
  {"Name":"36f83f9c0123456789abcdef0123456789abcdef0123456789abcdef01234567","UsageData":{"Size":100,"RefCount":0}},
  {"Name":"pgdata","UsageData":{"Size":1000,"RefCount":1}}
 ],
 "BuildCache":[{"Size":30,"InUse":false},{"Size":7,"InUse":true}]
}`

func TestParseDF(t *testing.T) {
	d, err := parseDF(strings.NewReader(dfJSON), []string{"restic/*"})
	if err != nil {
		t.Fatal(err)
	}
	kind := map[string]string{}
	for _, im := range d.Images {
		kind[im.ID] = im.Kind
	}
	for id, want := range map[string]string{
		"sha256:aa": "used", "sha256:bb": "rollback", "sha256:cc": "locked",
		"sha256:dd": "dangling", "sha256:ee": "other",
		// container berhenti tetap "memakai" image-nya
		"sha256:ff": "used",
	} {
		if kind[id] != want {
			t.Errorf("%s: %q, harus %q", id, kind[id], want)
		}
	}
	if len(d.Stopped) != 1 || d.Stopped[0].Name != "sekali" {
		t.Errorf("container berhenti: %+v", d.Stopped)
	}
	if !d.Volumes[0].Anonymous || d.Volumes[0].Refs != 0 || d.Volumes[1].Refs != 1 {
		t.Errorf("volume: %+v", d.Volumes)
	}
	if d.BuildCache != 37 || d.BuildReclaim != 30 {
		t.Errorf("build cache %d/%d", d.BuildCache, d.BuildReclaim)
	}
}
