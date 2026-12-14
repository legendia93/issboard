package ops

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Compose Immich di iss: versi di .env, Postgres pendamping dengan versi
// lebih baru dari katalog — yang terakhir tidak boleh tersentuh.
const immichCompose = `name: immich
services:
  immich-server:
    image: ghcr.io/immich-app/immich-server:${IMMICH_VERSION}
  immich-machine-learning:
    image: ghcr.io/immich-app/immich-machine-learning:${IMMICH_VERSION:-release}
  redis:
    image: valkey/valkey:9.1.0
  database:
    image: ghcr.io/immich-app/postgres:18-vectorchord0.5.3
`

var immichWant = map[string]string{
	"ghcr.io/immich-app/immich-server":           "v3.4.2",
	"ghcr.io/immich-app/immich-machine-learning": "v3.4.2",
}

func TestPlanImagesEnv(t *testing.T) {
	env := ParseEnvFile("# komentar\nIMMICH_VERSION=v2.7.5\nDB_PASSWORD='rahasia'\n")
	p, err := PlanImages(immichCompose, env, immichWant)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Changed || p.To != "v3.4.2" || strings.Join(p.From, ",") != "v2.7.5" {
		t.Fatalf("rencana: %+v", p)
	}
	if len(p.LineEdits) != 0 || p.EnvEdits["IMMICH_VERSION"] != "v3.4.2" || len(p.EnvEdits) != 1 {
		t.Fatalf("yang diubah harus hanya IMMICH_VERSION: %+v %+v", p.EnvEdits, p.LineEdits)
	}
	for _, l := range p.Lines {
		if l.Repo == "ghcr.io/immich-app/postgres" && (l.Own || l.Cur != "18-vectorchord0.5.3") {
			t.Fatalf("postgres: %+v", l)
		}
	}
	got := ApplyEnv("# komentar\nIMMICH_VERSION=v2.7.5\nDB_PASSWORD='rahasia'\n", p.EnvEdits)
	if got != "# komentar\nIMMICH_VERSION=v3.4.2\nDB_PASSWORD='rahasia'\n" {
		t.Fatalf("env: %q", got)
	}
	// Variabel belum ada di .env: ditambahkan di akhir.
	if got := ApplyEnv("A=1", map[string]string{"IMMICH_VERSION": "v3.4.2"}); got != "A=1\nIMMICH_VERSION=v3.4.2\n" {
		t.Fatalf("env tambah: %q", got)
	}
	// Sudah versi tujuan: tidak ada yang berubah.
	p, _ = PlanImages(immichCompose, map[string]string{"IMMICH_VERSION": "v3.4.2"}, immichWant)
	if p.Changed {
		t.Fatal("sudah v3.4.2 tetap dianggap berubah")
	}
}

func TestPlanImagesLiteral(t *testing.T) {
	c := "services:\n  app:\n    image: \"docker.io/vaultwarden/server:1.36.0@sha256:abc\" # dipin\n  db:\n    image: postgres:16\n"
	p, err := PlanImages(c, nil, map[string]string{"vaultwarden/server": "1.37.5"})
	if err != nil {
		t.Fatal(err)
	}
	if p.LineEdits[3] != "docker.io/vaultwarden/server:1.37.5" {
		t.Fatalf("baris: %+v", p.LineEdits)
	}
	got := ApplyLines(c, p.LineEdits)
	if !strings.Contains(got, "    image: \"docker.io/vaultwarden/server:1.37.5\" # dipin\n") || !strings.Contains(got, "image: postgres:16") {
		t.Fatalf("compose: %q", got)
	}
	if _, err := PlanImages(c, nil, map[string]string{"ghcr.io/immich-app/immich-server": "v3"}); err == nil {
		t.Fatal("app yang tidak ada di compose lolos")
	}
	if _, err := parseWant(map[string]string{"img:x/y": "v1;rm -rf"}); err == nil {
		t.Fatal("tag aneh lolos")
	}
}

// Rencana lengkap dari helper: dataset yang di-snapshot hanya milik stack
// ini; akar stack dan dataset yang dipakai bersama dilewati; nilai rahasia
// tidak pernah ikut.
func TestStackImagePlan(t *testing.T) {
	_, e, root := stackFake(t)
	e.SettingsFile = "/etc/issboard/settings.conf"
	StackUpdateDir = filepath.Join(root, "upd")
	sys := systemDirs
	systemDirs = []string{"/etc"} // TempDir ada di /tmp
	t.Cleanup(func() { StackUpdateDir, systemDirs = "/etc/issboard/stack-updates", sys })
	self := filepath.Join(root, "self")
	dir := filepath.Join(self, "immich")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "compose.yml"), []byte(immichCompose), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("IMMICH_VERSION=v2.7.5\nDB_PASSWORD=rahasia\nDB_VECTOR_EXTENSION=vectorchord\n"), 0o600)
	f := e.Run
	e.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		switch {
		case name == "zfs" && args[0] == "list" && args[3] == "name,mountpoint":
			out, _ := f(ctx, name, args...)
			return out + "kolam/self\t" + self + "\nkolam/self/immich\t" + dir + "\nkolam/arsip\t/kolam/arsip\nkolam/self/db\t" + self + "/db\nkolam/self/db/immich\t" + self + "/db/immich\nkolam/media\t/kolam/media\n", nil
		case name == "docker" && args[0] == "ps" && args[1] == "-aq":
			return "a1\nb2\n", nil
		case name == "docker" && args[0] == "inspect":
			return "immich|" + dir + "/data=true;" + self + "/db/immich=true;/etc/localtime=false;/kolam/media/foto=true;/kolam/arsip=false;\njellyfin|/kolam/media/film=false;\n", nil
		}
		return f(ctx, name, args...)
	}
	if r := e.Handle(context.Background(), Request{Action: StackRootSet, Target: "kolam/self", Name: "on"}); !r.OK {
		t.Fatal(r.Error)
	}
	props := map[string]string{"keys": "DB_VECTOR_EXTENSION,DB_PASSWORD"}
	for k, v := range immichWant {
		props["img:"+k] = v
	}
	r := e.Handle(context.Background(), Request{Action: StackImagePlan, Target: "immich", Props: props})
	if !r.OK {
		t.Fatal(r.Error)
	}
	var p ImagePlan
	_ = json.Unmarshal([]byte(r.Output), &p)
	if strings.Join(p.Snapshots, ",") != "kolam/self/db/immich,kolam/self/immich" {
		t.Fatalf("snapshot: %v (lewati %+v)", p.Snapshots, p.Skipped)
	}
	if len(p.Skipped) != 1 || p.Skipped[0].Dataset != "kolam/media" || !strings.Contains(p.Skipped[0].Why, "jellyfin") || strings.Join(p.Skipped[0].Paths, ",") != "/kolam/media/foto" {
		t.Fatalf("dilewati: %+v", p.Skipped)
	}
	if p.Env["DB_VECTOR_EXTENSION"] != "vectorchord" || p.Env["IMMICH_VERSION"] != "v2.7.5" || strings.Contains(r.Output, "rahasia") {
		t.Fatalf("env: %v · %s", p.Env, r.Output)
	}
	if !contains(p.EnvKeys, "DB_PASSWORD") {
		t.Fatalf("nama variabel: %v", p.EnvKeys)
	}
	if res := e.Handle(context.Background(), Request{Action: StackImageRollback, Target: "immich"}); res.OK {
		t.Fatal("rollback tanpa catatan lolos")
	}
}

func TestGoneSnaps(t *testing.T) {
	ada := map[string]bool{"tank/a@issboard-update-20261201-101010": true}
	gone := goneSnaps([]string{"tank/a@issboard-update-20261201-101010", "tank/b@issboard-update-20261201-101010"},
		func(s string) bool { return ada[s] })
	if len(gone) != 1 || gone[0] != "tank/b@issboard-update-20261201-101010" {
		t.Fatalf("gone: %v", gone)
	}
	if goneSnaps(nil, func(string) bool { return false }) != nil {
		t.Error("tanpa snapshot = tidak ada yang hilang")
	}
}
