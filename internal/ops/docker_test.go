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

// Proyek compose di luar akar stack: hanya folder yang disebut Docker yang
// bisa diambil alih; sesudahnya tampil sebagai stack (Extra, tanpa -p).
func TestStackAdopt(t *testing.T) {
	f, e, root := stackFake(t)
	e.SettingsFile = "/etc/issboard/settings.conf"
	ctx := context.Background()
	prod := filepath.Join(root, "prod", "Panoto")
	_ = os.MkdirAll(prod, 0o755)
	_ = os.WriteFile(filepath.Join(prod, "docker-compose.yml"), []byte("services: {}\n"), 0o644)
	lain := filepath.Join(root, "lain")
	_ = os.MkdirAll(lain, 0o755)
	_ = os.WriteFile(filepath.Join(lain, "compose.yaml"), []byte("services: {}\n"), 0o644)
	base := e.Run
	e.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "docker" && args[0] == "ps" {
			return "panoto\t" + prod + "\trunning\npanoto\t" + prod + "\texited\n", nil
		}
		return base(ctx, name, args...)
	}

	for _, r := range []Request{
		{Action: StackAdopt, Target: lain, Name: "on"},              // tidak disebut Docker
		{Action: StackAdopt, Target: "relatif/x", Name: "on"},       // bukan absolut
		{Action: StackAdopt, Target: prod + "/../lain", Name: "on"}, // tidak rapi
		{Action: StackAdopt, Target: prod, Name: "off"},             // belum dikelola
		{Action: SettingsSet, Props: map[string]string{"compose_dirs": lain}},
	} {
		if res := e.Handle(ctx, r); res.OK {
			t.Errorf("lolos: %+v", r)
		}
	}
	if r := e.Handle(ctx, Request{Action: StackAdopt, Target: prod, Name: "on"}); !r.OK {
		t.Fatal(r.Error)
	}
	if !strings.Contains(f.files[e.SettingsFile], "compose_dirs: "+prod) {
		t.Fatalf("settings: %q", f.files[e.SettingsFile])
	}
	r := e.Handle(ctx, Request{Action: StackList})
	var res StackListResult
	_ = json.Unmarshal([]byte(r.Output), &res)
	var got *Stack
	for i := range res.Stacks {
		if res.Stacks[i].Name == "panoto" {
			got = &res.Stacks[i]
		}
	}
	if got == nil || !got.Extra || got.Dir != prod || got.File != "docker-compose.yml" || got.Running != 1 || got.Total != 2 {
		t.Fatalf("stack diambil alih: %+v", got)
	}
	if len(res.External) != 0 {
		t.Fatalf("masih di luar: %+v", res.External)
	}
	if a := stackArgs(*got); contains(a, "-p") {
		t.Fatalf("proyek diambil alih tidak boleh memakai -p: %v", a)
	}
	if e.Handle(ctx, Request{Action: StackAdopt, Target: prod, Name: "on"}).OK {
		t.Fatal("dua kali diambil alih")
	}
	if r := e.Handle(ctx, Request{Action: StackAdopt, Target: prod, Name: "off"}); !r.OK || strings.Contains(f.files[e.SettingsFile], "compose_dirs") {
		t.Fatalf("lepas: %v %q", r.Error, f.files[e.SettingsFile])
	}
}

func TestBoundLogs(t *testing.T) {
	cases := []struct {
		in      map[string]any
		changed bool
		want    string
	}{
		{map[string]any{}, true, `"log-driver": "local"`},
		{map[string]any{"log-driver": "json-file"}, true, `"max-size": "20m"`},
		{map[string]any{"log-driver": "json-file", "log-opts": map[string]any{"max-size": "5m"}}, false, `"5m"`},
		{map[string]any{"log-driver": "journald"}, false, `journald`},
		{map[string]any{"log-driver": "json-file", "log-opts": map[string]any{"labels": "x"}}, true, `"labels": "x"`},
	}
	for _, c := range cases {
		b, ch := boundLogs(c.in)
		if ch != c.changed || !strings.Contains(string(b), c.want) {
			t.Errorf("%v → %t %s", c.in, ch, b)
		}
		if c.in["log-driver"] == "json-file" && strings.Contains(string(b), "local") {
			t.Errorf("driver json-file diganti: %s", b)
		}
	}
	if logBounded("", nil) || logBounded("json-file", map[string]any{}) || !logBounded("journald", nil) || !logBounded("json-file", map[string]any{"max-size": "1m"}) {
		t.Fatal("logBounded")
	}
}

// Akar stack pilihan (mis. tank-main/prod): didaftarkan lewat stack.root,
// stack di dalamnya ikut terbaca, dan <akar>/db jadi tempat database.
func TestStackRootCustom(t *testing.T) {
	f, e, root := stackFake(t)
	e.SettingsFile = "/etc/issboard/settings.conf"
	ctx := context.Background()
	prod := filepath.Join(root, "prod")
	_ = os.RemoveAll(filepath.Join(root, "kolam-stacks", "db")) // stack "db" di akar lain
	for _, p := range []string{"panoto/compose.yml", "db/compose.yaml", "isi/README"} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(prod, p)), 0o755)
		_ = os.WriteFile(filepath.Join(prod, p), []byte("services: {}\n"), 0o644)
	}
	base := e.Run
	e.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "zfs" && args[0] == "list" && args[3] == "name,mountpoint" {
			out, _ := base(ctx, name, args...)
			return out + "kolam/prod\t" + prod + "\nkolam/prod/db\t" + prod + "/db\n", nil
		}
		return base(ctx, name, args...)
	}

	for _, r := range []Request{
		{Action: StackRootSet, Target: "kolam", Name: "on"},          // pool itu sendiri
		{Action: StackRootSet, Target: "kolam/stacks", Name: "on"},   // sudah akar
		{Action: StackRootSet, Target: "kolam/tidakada", Name: "on"}, // tidak ter-mount
		{Action: StackRootSet, Target: "kolam/../x", Name: "on"},
		{Action: StackRootSet, Target: "kolam/prod", Name: "off"}, // belum terdaftar
		{Action: SettingsSet, Props: map[string]string{"stack_datasets": "kolam/prod"}},
		{Action: StackSave, Target: "baru", Name: "kolam/prod", Compose: "services: {}\n"}, // belum terdaftar
	} {
		if res := e.Handle(ctx, r); res.OK {
			t.Errorf("lolos: %+v", r)
		}
	}
	if r := e.Handle(ctx, Request{Action: StackRootSet, Target: "kolam/prod", Name: "on"}); !r.OK {
		t.Fatal(r.Error)
	}
	if !strings.Contains(f.files[e.SettingsFile], "stack_datasets: kolam/prod") {
		t.Fatalf("settings: %q", f.files[e.SettingsFile])
	}

	var res StackListResult
	_ = json.Unmarshal([]byte(e.Handle(ctx, Request{Action: StackList}).Output), &res)
	var got *Stack
	for i := range res.Stacks {
		if res.Stacks[i].Name == "panoto" {
			got = &res.Stacks[i]
		}
		if res.Stacks[i].Root == "kolam/prod" && res.Stacks[i].Name == "db" {
			t.Fatal("dataset db terbaca sebagai stack")
		}
	}
	if got == nil || got.Root != "kolam/prod" || got.Pool != "kolam" || got.Extra {
		t.Fatalf("stack di akar pilihan: %+v", got)
	}
	var custom *StackRoot
	for i := range res.Roots {
		if res.Roots[i].Custom {
			custom = &res.Roots[i]
		}
	}
	if custom == nil || custom.Dataset != "kolam/prod" || custom.DBDir != prod+"/db" {
		t.Fatalf("akar: %+v", res.Roots)
	}
	if !contains(res.Candidates, "kolam/data") || contains(res.Candidates, "kolam/prod") || contains(res.Candidates, "kolam/stacks") {
		t.Fatalf("kandidat: %v", res.Candidates)
	}

	for _, r := range []Request{
		{Action: StackSave, Target: "db", Name: "kolam/prod", Compose: "services: {}\n"},  // nama dataset DB
		{Action: StackSave, Target: "isi", Name: "kolam/prod", Compose: "services: {}\n"}, // folder berisi
	} {
		if res := e.Handle(ctx, r); res.OK {
			t.Errorf("lolos: %+v", r)
		}
	}
	if r := e.Handle(ctx, Request{Action: StackSave, Target: "foto", Name: "kolam/prod", Compose: "services: {}\n", Subs: []string{"library:1M", "postgres:16K"}}); !r.OK {
		t.Fatal(r.Error)
	}
	if !strings.HasSuffix(f.last(), "stack-install foto kolam/prod library:1M,postgres:16K") {
		t.Fatalf("stack-install: %s", f.last())
	}
	if r := e.Handle(ctx, Request{Action: StackRootSet, Target: "kolam/prod", Name: "off"}); !r.OK || strings.Contains(f.files[e.SettingsFile], "stack_datasets") {
		t.Fatalf("lepas: %v %q", r.Error, f.files[e.SettingsFile])
	}
}

func TestStackDBSub(t *testing.T) {
	for in, want := range map[string]string{
		"library:1M,postgres:16K": "postgres",
		"data,media:1M":           "",
		"a:16K,b:16K":             "",
		"":                        "",
	} {
		var l []string
		if in != "" {
			l = strings.Split(in, ",")
		}
		if got := StackDBSub(l); got != want {
			t.Errorf("%s: %q ≠ %q", in, got, want)
		}
	}
}
