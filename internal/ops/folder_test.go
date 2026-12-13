package ops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/legendia93/issboard/internal/collector"
)

// folderExec: satu dataset "kolam/prod" ter-mount di mp; anak "kolam/prod/app"
// tercatat ber-mountpoint mp/app (tidak ter-mount sungguhan di test).
func folderExec(t *testing.T, mp string) (*[][]string, *Executor) {
	t.Helper()
	var ran [][]string
	e := &Executor{
		Now: func() time.Time { return time.Unix(1, 0) },
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			ran = append(ran, append([]string{name}, args...))
			switch {
			case name == "zfs" && args[0] == "list" && args[len(args)-1] == "filesystem,volume":
				return "kolam\nkolam/prod\nkolam/prod/app\n", nil
			case name == "zfs" && args[0] == "list" && args[len(args)-1] == "filesystem":
				return "/kolam\n" + mp + "\n" + mp + "/app\nnone\n", nil
			case name == "zfs" && args[0] == "get":
				return mp + "\nyes\n", nil
			case name == "du":
				return "59768832\t" + args[len(args)-1] + "\n", nil
			}
			return "", nil
		},
	}
	return &ran, e
}

func mkTree(t *testing.T) string {
	t.Helper()
	mp := t.TempDir()
	for _, d := range []string{"lama", "app", "Arsip Foto & Video", ".zfs"} {
		if err := os.Mkdir(filepath.Join(mp, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(mp, "lama", "compose.yml"), []byte("services: {}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(mp, "berkas.txt"), nil, 0o644)
	_ = os.Symlink("/etc", filepath.Join(mp, "tautan"))
	return mp
}

func TestListFolders(t *testing.T) {
	mp := mkTree(t)
	fs, err := ListFolders(mp, []string{mp, mp + "/app"})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range fs {
		names = append(names, f.Name)
	}
	// app = mountpoint dataset, .zfs, berkas, dan symlink tidak ikut.
	if got := strings.Join(names, "|"); got != "Arsip Foto & Video|lama" {
		t.Fatalf("folder = %q", got)
	}
	if !fs[1].Compose || fs[0].Compose {
		t.Fatalf("compose salah: %+v", fs)
	}
}

func TestValidFolderName(t *testing.T) {
	for _, bad := range []string{"", ".", "..", ".zfs", "a/b", "../etc", "x\x00"} {
		if ValidFolderName(bad) == nil {
			t.Errorf("%q seharusnya ditolak", bad)
		}
	}
	for _, ok := range []string{"buwohan", "Arsip Foto & Video", ".cache"} {
		if err := ValidFolderName(ok); err != nil {
			t.Errorf("%q ditolak: %v", ok, err)
		}
	}
}

func TestDestroyFolder(t *testing.T) {
	mp := mkTree(t)
	ran, e := folderExec(t, mp)
	out, err := e.destroyFolder(context.Background(), "kolam/prod", "lama")
	if err != nil {
		t.Fatal(err)
	}
	last := strings.Join((*ran)[len(*ran)-1], " ")
	want := "rm -rf --one-file-system -- " + filepath.Join(mp, "lama")
	if !strings.HasPrefix(last, "systemd-run ") || !strings.HasSuffix(last, want) {
		t.Fatalf("perintah = %q", last)
	}
	if !strings.Contains(out, "dihapus") {
		t.Fatalf("keluaran = %q", out)
	}
}

func TestDestroyFolderPagar(t *testing.T) {
	mp := mkTree(t)
	cases := map[string]struct{ ds, name string }{
		"dataset tak dikenal":  {"kolam/lain", "lama"},
		"keluar dari mp":       {"kolam/prod", "../etc"},
		"mountpoint dataset":   {"kolam/prod", "app"},
		"symlink":              {"kolam/prod", "tautan"},
		"berkas, bukan folder": {"kolam/prod", "berkas.txt"},
		"tidak ada":            {"kolam/prod", "hilang"},
	}
	for name, c := range cases {
		ran, e := folderExec(t, mp)
		if _, err := e.destroyFolder(context.Background(), c.ds, c.name); err == nil {
			t.Errorf("%s: seharusnya ditolak", name)
		}
		for _, r := range *ran {
			if r[0] == "systemd-run" || r[0] == "rm" {
				t.Errorf("%s: menjalankan %v", name, r)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(mp, "lama")); err != nil {
		t.Fatal("folder ikut hilang")
	}
}

func TestFolderSize(t *testing.T) {
	mp := mkTree(t)
	_, e := folderExec(t, mp)
	out, err := e.folderSize(context.Background(), "kolam/prod", "lama")
	if err != nil || out != "59768832" {
		t.Fatalf("size = %q, %v", out, err)
	}
}

func TestConvertUsers(t *testing.T) {
	cs := []collector.Container{
		{ID: "1", Name: "panoto-db", Project: "panoto", Mounts: []string{"/tank/prod/db/panoto"}},
		{ID: "2", Name: "panoto", Project: "panoto", WorkDir: "/tank/prod/panoto"},
		{ID: "3", Name: "ngiri-db", Project: "ngiri", Mounts: []string{"/tank/prod/db/ngiri"}},
		{ID: "4", Name: "lepas", Mounts: []string{"/tank/prod/db/panoto/x"}},
	}
	var got []string
	for _, c := range convertUsers(cs, "/tank/prod/db/panoto") {
		got = append(got, c.Name)
	}
	// DB panoto + app panoto (proyek sama) + container lepas yang me-mount di dalamnya.
	if strings.Join(got, ",") != "lepas,panoto,panoto-db" {
		t.Fatalf("users = %v", got)
	}
}

func TestTreeSum(t *testing.T) {
	mp := mkTree(t)
	_ = os.WriteFile(filepath.Join(mp, "lama", "data.bin"), make([]byte, 1000), 0o644)
	n, size, err := treeSum(filepath.Join(mp, "lama"))
	if err != nil || n != 2 || size != 1000+13 {
		t.Fatalf("treeSum = %d %d %v", n, size, err)
	}
}

func TestConvertCheck(t *testing.T) {
	mp := mkTree(t)
	_, e := folderExec(t, mp)
	if _, child, err := e.convertCheck(context.Background(), "kolam/prod", "lama"); err != nil || child != "kolam/prod/lama" {
		t.Fatalf("lama: %q %v", child, err)
	}
	// Spasi dan & bukan nama dataset; app sudah dataset.
	for _, n := range []string{"Arsip Foto & Video", "app"} {
		if _, _, err := e.convertCheck(context.Background(), "kolam/prod", n); err == nil {
			t.Errorf("%q seharusnya ditolak", n)
		}
	}
}

func TestIsDBImage(t *testing.T) {
	for img, want := range map[string]bool{
		"postgres:16-alpine": true, "docker.io/library/postgres@sha256:ab": true,
		"ghcr.io/immich-app/postgres:14-vectorchord": true, "redis:7": true, "mariadb:11": true,
		"ghcr.io/x/panoto:v1": false, "nginx:alpine": false, "local/postgres-backup-ui:1": true,
	} {
		if isDBImage(img) != want {
			t.Errorf("%s: %v", img, !want)
		}
	}
}

func TestConvertItems(t *testing.T) {
	for in, want := range map[string][2]string{
		"tank/prod/aksflow/uploads": {"tank/prod/aksflow", "uploads"},
		"tank/data":                 {"tank", "data"},
	} {
		ds, n, err := splitItem(in)
		if err != nil || ds != want[0] || n != want[1] {
			t.Errorf("%s → %s %s %v", in, ds, n, err)
		}
	}
	for _, bad := range []string{"", "data", "/data", "tank/"} {
		if _, _, err := splitItem(bad); err == nil {
			t.Errorf("%q diterima", bad)
		}
	}
	e := &Executor{}
	many := make([]string, ConvertMax+1)
	for i := range many {
		many[i] = fmt.Sprintf("tank/x%d", i)
	}
	for _, items := range [][]string{nil, many, {"tank/a", "tank/a"}} {
		if _, err := e.startConvertMany(context.Background(), items); err == nil {
			t.Errorf("%v diterima", items)
		}
	}
	cs := []collector.Container{{Name: "a", Project: "aksflow"}, {Name: "b", Project: "monitoring"}, {Name: "c"}, {Name: "d", Project: "aksflow"}}
	if k := groupKey(cs); k != "aksflow, c, monitoring" {
		t.Errorf("groupKey = %q", k)
	}
	if groupKey(nil) != "" {
		t.Error("tanpa pemakai")
	}
}
