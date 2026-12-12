package ops

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidStackName(t *testing.T) {
	for _, n := range []string{"web", "nextcloud-2", "a_b", "0x"} {
		if err := ValidStackName(n); err != nil {
			t.Errorf("%q ditolak: %v", n, err)
		}
	}
	for _, n := range []string{"", "Web", "../x", "a/b", "-x", "stacks", "a b", strings.Repeat("a", 49)} {
		if ValidStackName(n) == nil {
			t.Errorf("%q lolos", n)
		}
	}
}

// Kunci sintetis: paket format lama, tag 6, panjang 2 byte (0x99), versi 4.
func TestArmoredFingerprint(t *testing.T) {
	body := append([]byte{4, 0x65, 0x00, 0x00, 0x00, 1, 0x00, 0x08, 0xff}, make([]byte, 300)...)
	pkt := append([]byte{0x99, byte(len(body) >> 8), byte(len(body))}, body...)
	pkt = append(pkt, 0xb4, 0x03, 'a', 'b', 'c') // paket user id sesudahnya — diabaikan
	b64 := base64.StdEncoding.EncodeToString(pkt)
	var lines []string
	for len(b64) > 64 {
		lines, b64 = append(lines, b64[:64]), b64[64:]
	}
	lines = append(lines, b64)
	armored := "-----BEGIN PGP PUBLIC KEY BLOCK-----\nComment: uji\n\n" + strings.Join(lines, "\n") + "\n=abcd\n-----END PGP PUBLIC KEY BLOCK-----\n"

	h := sha1.New()
	h.Write([]byte{0x99, byte(len(body) >> 8), byte(len(body))})
	h.Write(body)
	want := strings.ToUpper(hex.EncodeToString(h.Sum(nil)))
	got, err := armoredFingerprint([]byte(armored))
	if err != nil || got != want {
		t.Fatalf("sidik jari %q (%v), mau %q", got, err, want)
	}
	if _, err := armoredFingerprint([]byte("<html>bukan kunci</html>")); err == nil {
		t.Fatal("halaman HTML dianggap kunci")
	}
}

func TestMergeDaemonJSON(t *testing.T) {
	b, ch := mergeDaemonJSON(map[string]any{}, "/kolam/docker")
	if !ch || !strings.Contains(string(b), `"log-driver": "local"`) || !strings.Contains(string(b), `"max-size": "20m"`) ||
		!strings.Contains(string(b), `"data-root": "/kolam/docker"`) {
		t.Fatalf("baru:\n%s", b)
	}
	// Milik orang lain tidak ditimpa.
	dj := map[string]any{"log-driver": "json-file", "data-root": "/data/docker", "dns": []any{"1.1.1.1"}}
	b, ch = mergeDaemonJSON(dj, "/kolam/docker")
	if ch || strings.Contains(string(b), "local") || !strings.Contains(string(b), "/data/docker") || !strings.Contains(string(b), "1.1.1.1") {
		t.Fatalf("milik orang lain berubah (%t):\n%s", ch, b)
	}
}

func stackFake(t *testing.T) (*fakeSys, *Executor, string) {
	t.Helper()
	f, e := newFake()
	root := t.TempDir()
	StackRootPlain = filepath.Join(root, "srv")
	StackStaging = filepath.Join(root, "staging")
	t.Cleanup(func() { StackRootPlain, StackStaging = "/srv/stacks", "/etc/issboard/stacks-staging" })
	mk := func(p, body string) {
		full := filepath.Join(root, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk("srv/web/compose.yaml", "services: {}\n")
	mk("srv/lama/docker-compose.yml", "services: {}\n")
	mk("srv/kosong/README", "bukan stack\n")
	mk("srv/Huruf Besar/compose.yaml", "services: {}\n")
	mk("kolam-stacks/db/compose.yaml", "services: {}\n")
	base := e.Run
	e.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		switch {
		case name == "zfs" && args[0] == "list" && args[3] == "name,mountpoint":
			f.ran = append(f.ran, append([]string{name}, args...))
			return "kolam\t/kolam\nkolam/stacks\t" + filepath.Join(root, "kolam-stacks") + "\nkolam/data\t/kolam/data\n", nil
		case name == "docker" && args[0] == "ps":
			f.ran = append(f.ran, append([]string{name}, args...))
			return "web\t" + filepath.Join(root, "srv/web") + "\trunning\nweb\t" + filepath.Join(root, "srv/web") + "\texited\n" +
				"panoto\t/tank/prod/panoto\trunning\n\tnon-compose\trunning\n", nil
		}
		return base(ctx, name, args...)
	}
	return f, e, root
}

func TestStackList(t *testing.T) {
	_, e, root := stackFake(t)
	r := e.Handle(context.Background(), Request{Action: StackList})
	if !r.OK {
		t.Fatal(r.Error)
	}
	var res StackListResult
	_ = json.Unmarshal([]byte(r.Output), &res)
	var names []string
	for _, s := range res.Stacks {
		names = append(names, s.Name+":"+s.Pool+":"+s.File)
	}
	if strings.Join(names, " ") != "db:kolam:compose.yaml lama::docker-compose.yml web::compose.yaml" {
		t.Fatalf("stack: %v", names)
	}
	if web := res.Stacks[2]; web.Running != 1 || web.Total != 2 || web.Dir != filepath.Join(root, "srv/web") {
		t.Fatalf("web: %+v", web)
	}
	if len(res.External) != 1 || res.External[0].Name != "panoto" || res.External[0].Dir != "/tank/prod/panoto" {
		t.Fatalf("luar: %+v", res.External)
	}
	if !res.Docker || strings.Join(res.Pools, ",") != "kolam,cadangan" {
		t.Fatalf("docker/pools: %+v", res)
	}
}

func TestStackOpHanyaStackDikenal(t *testing.T) {
	f, e, _ := stackFake(t)
	ctx := context.Background()
	for _, r := range []Request{
		{Action: StackOp, Target: "panoto", Name: "up"}, // di luar akar stack
		{Action: StackOp, Target: "../web", Name: "up"},
		{Action: StackOp, Target: "web", Name: "rm -rf"},
		{Action: StackGet, Target: "kosong"},
	} {
		if e.Handle(ctx, r).OK {
			t.Errorf("lolos: %+v", r)
		}
	}
	for _, m := range f.mutations() {
		if strings.Contains(m, "issboard-job-stack") {
			t.Fatalf("job dinyalakan: %s", m)
		}
	}
	if r := e.Handle(ctx, Request{Action: StackOp, Target: "web", Name: "pull"}); !r.OK || !strings.HasSuffix(f.last(), " job stack pull web") {
		t.Fatalf("pull web: %+v · %s", r, f.last())
	}
}

func TestStackSave(t *testing.T) {
	f, e, _ := stackFake(t)
	ctx := context.Background()
	if r := e.Handle(ctx, Request{Action: StackSave, Target: "Baru", Compose: "services: {}"}); r.OK {
		t.Fatal("nama tidak sah lolos")
	}
	if r := e.Handle(ctx, Request{Action: StackSave, Target: "baru", Compose: strings.Repeat("x", MaxCompose+1)}); r.OK {
		t.Fatal("compose kebesaran lolos")
	}
	if r := e.Handle(ctx, Request{Action: StackSave, Target: "baru", Name: "tidakada", Compose: "services: {}"}); r.OK {
		t.Fatal("pool tak dikenal lolos")
	}
	r := e.Handle(ctx, Request{Action: StackSave, Target: "baru", Name: "kolam", Compose: "services: {}\n", Env: "PASS=rahasia\n"})
	if !r.OK {
		t.Fatalf("simpan: %s", r.Error)
	}
	stage := filepath.Join(StackStaging, "baru")
	if f.perms[filepath.Join(stage, ".env")] != 0o600 || f.files[filepath.Join(stage, ".env")] != "PASS=rahasia\n" {
		t.Fatalf(".env staging: %v", f.perms)
	}
	var cfg, inst string
	for _, c := range f.ran {
		j := strings.Join(c, " ")
		if strings.Contains(j, " config -q") {
			cfg = j
		}
		if c[0] == "systemd-run" {
			inst = j
		}
	}
	if !strings.Contains(cfg, "--env-file "+filepath.Join(stage, ".env")) || !strings.Contains(cfg, "-p baru") {
		t.Fatalf("config: %q", cfg)
	}
	if !strings.HasSuffix(inst, "stack-install baru kolam") {
		t.Fatalf("stack-install: %q", inst)
	}
}

func TestStackSaveKeepEnv(t *testing.T) {
	f, e, root := stackFake(t)
	_ = os.WriteFile(filepath.Join(root, "srv/web/.env"), []byte("LAMA=1\n"), 0o600)
	if r := e.Handle(context.Background(), Request{Action: StackSave, Target: "web", Compose: "services: {}\n", KeepEnv: true}); !r.OK {
		t.Fatal(r.Error)
	}
	if got := f.files[filepath.Join(StackStaging, "web", ".env")]; got != "LAMA=1\n" {
		t.Fatalf(".env lama tidak dibawa: %q", got)
	}
}

func TestStackSaveComposeTidakSah(t *testing.T) {
	f, e, _ := stackFake(t)
	base := e.Run
	e.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		if strings.Contains(strings.Join(args, " "), "config -q") {
			return "yaml: line 2: mapping values are not allowed", errors.New("exit status 15")
		}
		return base(ctx, name, args...)
	}
	r := e.Handle(context.Background(), Request{Action: StackSave, Target: "web", Compose: "services:\n  x: y: z\n"})
	if r.OK || !strings.Contains(r.Error, "tidak sah") {
		t.Fatalf("compose rusak: %+v", r)
	}
	for _, c := range f.ran {
		if c[0] == "systemd-run" {
			t.Fatalf("tetap dipasang: %v", c)
		}
	}
	if _, err := os.Stat(filepath.Join(StackStaging, "web")); !os.IsNotExist(err) {
		t.Fatal("staging tertinggal")
	}
}

func TestDockerInstall(t *testing.T) {
	f, e := newFake()
	root := t.TempDir()
	AptRoot = root
	t.Cleanup(func() { AptRoot = "/" })
	_ = os.MkdirAll(filepath.Join(root, "etc"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "etc/os-release"), []byte("ID=debian\nVERSION_ID=\"13\"\n"), 0o644)
	ctx := context.Background()
	// Fake bawaan: semua perintah berhasil → docker --version berhasil = sudah terpasang.
	if r := e.Handle(ctx, Request{Action: DockerInstall, Name: "debian"}); r.OK || !strings.Contains(r.Error, "sudah terpasang") {
		t.Fatalf("docker sudah ada: %+v", r)
	}
	base := e.Run
	e.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "docker" {
			return "", errors.New("not found")
		}
		return base(ctx, name, args...)
	}
	if r := e.Handle(ctx, Request{Action: DockerInstall, Name: "get.docker.com"}); r.OK {
		t.Fatal("sumber asing lolos")
	}
	if r := e.Handle(ctx, Request{Action: DockerInstall, Name: "docker", Target: "tidakada"}); r.OK {
		t.Fatal("pool asing lolos")
	}
	r := e.Handle(ctx, Request{Action: DockerInstall, Name: "docker", Target: "kolam"})
	if !r.OK || !strings.HasSuffix(f.last(), " job docker-install docker kolam") {
		t.Fatalf("pasang: %+v · %s", r, f.last())
	}
}
