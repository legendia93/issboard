package catalog

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/legendia93/issboard/internal/ops"
)

// Katalog dikurasi tangan: tiap entri harus lolos pagar yang sama dengan
// paket dari kotak cari, dan merujuk kategori yang ada.
func TestKatalogSah(t *testing.T) {
	cats := map[string]bool{}
	for _, c := range Categories {
		cats[c.ID] = true
	}
	ids, pkgs := map[string]bool{}, map[string]bool{}
	for _, x := range Tools {
		if err := ops.ValidPkgName("install", x.Pkg); err != nil {
			t.Errorf("%s: %v", x.ID, err)
		}
		if !cats[x.Cat] {
			t.Errorf("%s: kategori %q tidak ada", x.ID, x.Cat)
		}
		if ids[x.ID] || pkgs[x.Pkg] {
			t.Errorf("%s: id atau paket dobel", x.ID)
		}
		ids[x.ID], pkgs[x.Pkg] = true, true
		if x.Desc.ID == "" || x.Desc.EN == "" || x.More.ID == "" || x.More.EN == "" {
			t.Errorf("%s: deskripsi dua bahasa belum lengkap", x.ID)
		}
		if x.Repo != "" && ops.VendorRepoByID(x.Repo) == nil {
			t.Errorf("%s: repo %q tidak ada di ops.VendorRepos", x.ID, x.Repo)
		}
		switch x.Hint {
		case "", "zfs", "disks", "backup":
		default:
			t.Errorf("%s: hint %q tidak dikenal halaman", x.ID, x.Hint)
		}
	}
	if len(Pkgs()) > ops.AptMaxInfo {
		t.Errorf("katalog melebihi batas apt.info (%d)", ops.AptMaxInfo)
	}
}

func TestAppTemplat(t *testing.T) {
	cats := map[string]bool{}
	for _, c := range AppCategories {
		cats[c.ID] = true
	}
	ids := map[string]bool{}
	for _, a := range Apps {
		if ids[a.ID] {
			t.Errorf("%s: id dobel", a.ID)
		}
		ids[a.ID] = true
		if err := ops.ValidStackName(a.ID); err != nil {
			t.Errorf("%s: id bukan nama stack sah: %v", a.ID, err)
		}
		if !cats[a.Cat] {
			t.Errorf("%s: kategori %q tidak ada", a.ID, a.Cat)
		}
		if a.Desc.ID == "" || a.Desc.EN == "" || a.More.ID == "" || a.Login.ID == "" || a.Login.EN == "" || a.Release == "" || a.Source == "" {
			t.Errorf("%s: teks/tautan belum lengkap", a.ID)
		}
		c, err := a.Compose()
		if err != nil {
			t.Fatalf("%s: %v", a.ID, err)
		}
		if strings.Contains(c, "{{") || strings.Contains(c, ":latest") || strings.Contains(c, ":release") || strings.Contains(c, ":stable") {
			t.Errorf("%s: compose memuat placeholder atau tag tak dipin", a.ID)
		}
		if !strings.Contains(c, "x-issboard-catalog: "+a.ID+"@"+a.Version) {
			t.Errorf("%s: penanda katalog hilang", a.ID)
		}
		if strings.Contains(c, "container_name") {
			t.Errorf("%s: container_name membuat dua pemasangan bentrok", a.ID)
		}
		// Socket Docker = root di host: hanya bila dinyatakan (DockerSock),
		// supaya formulirnya memperingatkan.
		if strings.Contains(c, "docker.sock") != a.DockerSock {
			t.Errorf("%s: docker.sock di compose ≠ DockerSock %v", a.ID, a.DockerSock)
		}
		if len(a.Services) == 0 {
			t.Errorf("%s: daftar container kosong", a.ID)
		}
		webs, envs := 0, map[string]bool{}
		for _, p := range a.Ports {
			if p.Web {
				webs++
			}
			if p.Proto != "tcp" && p.Proto != "udp" && p.Proto != "tcp+udp" {
				t.Errorf("%s: proto %q", a.ID, p.Proto)
			}
			if p.Env != "" {
				envs[p.Env] = true
				if !strings.Contains(c, "${"+p.Env+"}:") {
					t.Errorf("%s: port %s tidak dipakai compose", a.ID, p.Env)
				}
			} else if !a.HostNet && !strings.Contains(c, fmt.Sprintf("'%d:", p.Port)) {
				t.Errorf("%s: port tetap %d tidak ada di compose", a.ID, p.Port)
			}
		}
		// Tepat satu port web — kecuali app tanpa port sama sekali (tunnel).
		if webs > 1 || (webs == 0 && len(a.Ports) > 0) {
			t.Errorf("%s: harus tepat satu port web, ada %d", a.ID, webs)
		}
		for _, s := range a.Subs {
			sb, err := ops.ParseStackSub(s)
			if err != nil {
				t.Errorf("%s: %v", a.ID, err)
			}
			want := "./" + sb.Name + ":"
			if sb.Name == a.DBSub() {
				// Database bisa dipisah ke <akar>/db/<nama>: lewat DB_DIR.
				want = "${DB_DIR:-./" + sb.Name + "}:"
			}
			if !strings.Contains(c, want) {
				t.Errorf("%s: folder data %s tidak dipakai compose sebagai %s", a.ID, sb.Name, want)
			}
		}
		if a.DBSub() != ops.StackDBSub(a.Subs) {
			t.Errorf("%s: DBSub katalog %q ≠ helper %q", a.ID, a.DBSub(), ops.StackDBSub(a.Subs))
		}
		if a.DBSub() != "" {
			env, err := a.Env(EnvInput{Host: "h", DBDir: "/tank/prod/db/x"})
			if err != nil || !strings.Contains(env, "DB_DIR=/tank/prod/db/x\n") {
				t.Errorf("%s: DB_DIR tidak terisi: %v", a.ID, err)
			}
			env, _ = a.Env(EnvInput{Host: "h"})
			if !strings.Contains(env, "DB_DIR=./"+a.DBSub()+"\n") {
				t.Errorf("%s: DB_DIR bawaan bukan ./%s", a.ID, a.DBSub())
			}
		}
		in := EnvInput{Host: "192.168.1.5", TZ: "Asia/Jakarta", Values: sampleInputs(a)}
		for _, x := range a.Inputs {
			if !strings.Contains(c, "${"+x.Env) {
				t.Errorf("%s: isian %s tidak dipakai compose", a.ID, x.Env)
			}
			if _, err := a.Env(EnvInput{Host: "h"}); err == nil {
				t.Errorf("%s: isian %s kosong diterima", a.ID, x.Env)
			}
		}
		e1, err := a.Env(in)
		if err != nil {
			t.Fatalf("%s: %v", a.ID, err)
		}
		e2, _ := a.Env(in)
		if strings.Contains(e1, "{{") {
			t.Errorf("%s: .env belum terisi: %q", a.ID, e1)
		}
		for env := range envs {
			if !strings.Contains(e1, env+"=") {
				t.Errorf("%s: %s tidak ada di .env", a.ID, env)
			}
		}
		if strings.Contains(e1, "PASSWORD=") && e1 == e2 {
			t.Errorf("%s: rahasia tidak acak", a.ID)
		}
		if a.NeedsHost {
			if _, err := a.Env(EnvInput{}); err == nil {
				t.Errorf("%s: alamat host kosong diterima", a.ID)
			}
		}
	}
}

// ISSBOARD_COMPOSE_CHECK=1 go test ./internal/catalog -run Compose: tiap
// templat dirender lalu diperiksa `docker compose config` sungguhan.
func TestComposeConfigDocker(t *testing.T) {
	if os.Getenv("ISSBOARD_COMPOSE_CHECK") == "" {
		t.Skip("set ISSBOARD_COMPOSE_CHECK=1 (butuh docker compose)")
	}
	for _, a := range Apps {
		dir := t.TempDir()
		c, _ := a.Compose()
		e, _ := a.Env(EnvInput{Host: "192.168.1.5", TZ: "Asia/Jakarta", Values: sampleInputs(a)})
		_ = os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte(c), 0o644)
		_ = os.WriteFile(filepath.Join(dir, ".env"), []byte(e), 0o600)
		out, err := exec.Command("docker", "compose", "--project-directory", dir, "-p", "uji-"+a.ID, "config", "-q").CombinedOutput()
		if err != nil {
			t.Errorf("%s: %v\n%s", a.ID, err, out)
		}
	}
}

func TestValidHost(t *testing.T) {
	for _, h := range []string{"192.168.1.5", "nas", "nas.rumah.lan", "[fd00::5]"} {
		if !ValidHost(h) {
			t.Errorf("%q ditolak", h)
		}
	}
	for _, h := range []string{"", "a b", "x;rm", "-x", "host:80", "a\nb"} {
		if ValidHost(h) {
			t.Errorf("%q diterima", h)
		}
	}
}

func TestSecret(t *testing.T) {
	s, err := Secret(40)
	if err != nil || len(s) != 40 {
		t.Fatalf("%q %v", s, err)
	}
	for _, c := range s {
		if !strings.ContainsRune(alnum, c) {
			t.Fatalf("karakter di luar A-Za-z0-9: %q", s)
		}
	}
}

// Logo: setiap app punya, dan SVG-nya tidak membawa skrip atau muatan luar.
func TestLogo(t *testing.T) {
	bad := regexp.MustCompile(`(?i)<script|\son[a-z]+\s*=|<foreignObject|<image|<iframe|<use[^>]+href\s*=\s*["']https?:|(xlink:)?href\s*=\s*["'](https?:|//|javascript:|data:)|url\(\s*["']?(https?:|//)|@import`)
	for _, a := range Apps {
		b, typ, ok := LogoOf(a.ID)
		if !ok || !a.Logo {
			t.Errorf("%s: tanpa logo", a.ID)
			continue
		}
		if len(b) > 32<<10 {
			t.Errorf("%s: logo %d KiB, terlalu besar", a.ID, len(b)>>10)
		}
		switch typ {
		case "image/svg+xml":
			if m := bad.Find(b); m != nil {
				t.Errorf("%s: logo memuat %q", a.ID, m)
			}
		case "image/png":
			if !bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
				t.Errorf("%s: logo.png bukan PNG", a.ID)
			}
		}
	}
}

func TestAppImages(t *testing.T) {
	for _, a := range Apps {
		if len(a.Images) == 0 {
			t.Errorf("%s: tanpa image sendiri", a.ID)
		}
	}
	if a, _ := FindApp("immich"); !contains(a.Images, "ghcr.io/immich-app/immich-server") {
		t.Fatalf("immich: %v", a.Images)
	}
}

func TestAppOwnTags(t *testing.T) {
	a, _ := FindApp("nextcloud")
	if a.Own["nextcloud"] != "35.0.4-apache" {
		t.Fatalf("nextcloud: %v", a.Own)
	}
	a, _ = FindApp("immich")
	if a.Own["ghcr.io/immich-app/immich-server"] != "v3.4.2" || a.Own["ghcr.io/immich-app/immich-machine-learning"] != "v3.4.2" || len(a.Own) != 2 {
		t.Fatalf("immich: %v", a.Own)
	}
	for v, want := range map[string]int{"v3.4.2": 3, "35.0.4-apache": 35, "2026.11.0": 2026, "latest": -1} {
		if MajorOf(v) != want {
			t.Errorf("MajorOf(%s) = %d", v, MajorOf(v))
		}
	}
}

// sampleInputs: nilai contoh yang sah untuk tiap isian app.
func sampleInputs(a App) map[string]string {
	v := map[string]string{}
	for _, x := range a.Inputs {
		v[x.Env] = "eyJhIjoiMTIzNDU2Nzg5MCIsInQiOiJhYmNkZWYiLCJzIjoienp6enp6enp6In0="
	}
	return v
}

func TestInputCheck(t *testing.T) {
	a, ok := FindApp("cloudflared")
	if !ok || len(a.Inputs) != 1 {
		t.Fatal("cloudflared tanpa isian token")
	}
	x := a.Inputs[0]
	if err := x.Check(sampleInputs(a)[x.Env]); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"", "eyJ abc", "eyJabc\nFOO=1", "pendek", "eyJ$(reboot)xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx", "'eyJxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx'"} {
		if x.Check(v) == nil {
			t.Errorf("%q diterima", v)
		}
	}
	env, err := a.Env(EnvInput{Values: sampleInputs(a)})
	if err != nil || !strings.Contains(env, "TUNNEL_TOKEN=eyJ") {
		t.Fatalf("%v %q", err, env)
	}
}
