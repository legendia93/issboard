package ops

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// sysfs & by-id palsu:
//
//	sda, sdb  HDD bebas (by-id ata-HDD_A / ata-HDD_B)
//	sde       SSD bebas (ata-SSD_E), punya satu partisi lama
//	sdc       disk sistem (partisi ter-mount di /)
//	sdd       anggota pool "kolam" (ata-HDD_D)
func fakeDisks(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	w := func(p, v string) {
		full := filepath.Join(root, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(v+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ln := func(target, p string) {
		full := filepath.Join(root, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.Symlink(target, full); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []struct{ name, id, rot string }{
		{"sda", "ata-HDD_A", "1"}, {"sdb", "ata-HDD_B", "1"}, {"sdc", "ata-SYS_C", "0"},
		{"sdd", "ata-HDD_D", "1"}, {"sde", "ata-SSD_E", "0"},
	} {
		w("sys/block/"+d.name+"/size", "1000000")
		w("sys/block/"+d.name+"/queue/rotational", d.rot)
		ln("../../block/"+d.name, "sys/class/block/"+d.name)
		ln("../../"+d.name, "dev/disk/by-id/"+d.id)
	}
	w("sys/block/sdc/sdc1/partition", "1")
	ln("../../block/sdc/sdc1", "sys/class/block/sdc1")
	w("sys/block/sde/sde1/partition", "1")
	ln("../../block/sde/sde1", "sys/class/block/sde1")
	w("proc/mounts", "/dev/sdc1 / ext4 rw 0 0")
	return root
}

func zfsFake(t *testing.T) (*fakeSys, *Executor) {
	f, e := newFake()
	DiskRoot = fakeDisks(t)
	t.Cleanup(func() { DiskRoot = "/" })
	base := e.Run
	e.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "zpool" && len(args) > 0 && args[0] == "status" {
			f.ran = append(f.ran, append([]string{name}, args...))
			if args[len(args)-1] == "kolam" {
				return "  pool: kolam\n state: ONLINE\nconfig:\n\n\tNAME STATE READ WRITE CKSUM\n\tkolam ONLINE 0 0 0\n\t  ata-HDD_D ONLINE 0 0 0\n\nerrors: No known data errors\n", nil
			}
			return "", nil
		}
		return base(ctx, name, args...)
	}
	return f, e
}

func TestPoolCreateHanyaDiskBebas(t *testing.T) {
	f, e := zfsFake(t)
	r := e.Handle(context.Background(), Request{Action: PoolCreate, Target: "data", Layout: "mirror",
		Devices: []string{"ata-HDD_A", "ata-HDD_B"}})
	if !r.OK {
		t.Fatalf("mirror dua disk bebas ditolak: %s", r.Error)
	}
	got := f.last()
	for _, want := range []string{"systemd-run --pipe --wait", "zpool create -o ashift=12 -O compression=lz4",
		"-O mountpoint=/data data mirror /dev/disk/by-id/ata-HDD_A /dev/disk/by-id/ata-HDD_B"} {
		if !strings.Contains(got, want) {
			t.Errorf("perintah tidak memuat %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "autotrim") {
		t.Errorf("HDD tidak boleh diberi autotrim: %s", got)
	}

	tolak := []Request{
		{Target: "data", Layout: "mirror", Devices: []string{"ata-HDD_A", "ata-SYS_C"}},  // disk sistem
		{Target: "data", Layout: "mirror", Devices: []string{"ata-HDD_A", "ata-HDD_D"}},  // anggota pool
		{Target: "data", Layout: "mirror", Devices: []string{"ata-HDD_A"}},               // kurang disk
		{Target: "data", Layout: "raidz1", Devices: []string{"ata-HDD_A", "ata-HDD_B"}},  // raidz1 butuh 3
		{Target: "data", Layout: "mirror", Devices: []string{"ata-HDD_A", "ata-HDD_A"}},  // dobel
		{Target: "data", Layout: "mirror", Devices: []string{"ata-HDD_A", "../../sdc"}},  // bukan by-id
		{Target: "data", Layout: "mirror", Devices: []string{"ata-HDD_A", "-f"}},         // opsi
		{Target: "kolam", Layout: "mirror", Devices: []string{"ata-HDD_A", "ata-HDD_B"}}, // sudah ada
		{Target: "mirror", Layout: "stripe", Devices: []string{"ata-HDD_A"}},             // kata kunci
		{Target: "c0d1", Layout: "stripe", Devices: []string{"ata-HDD_A"}},
		{Target: "a b", Layout: "stripe", Devices: []string{"ata-HDD_A"}},
		{Target: "data", Layout: "draid", Devices: []string{"ata-HDD_A", "ata-HDD_B"}},
	}
	for _, q := range tolak {
		q.Action = PoolCreate
		n := len(f.ran)
		if r := e.Handle(context.Background(), q); r.OK {
			t.Errorf("seharusnya ditolak: %+v", q)
		}
		for _, c := range f.ran[n:] {
			if c[0] == "systemd-run" {
				t.Errorf("%+v sampai ke exec: %v", q, c)
			}
		}
	}
}

func TestPoolCreateSSDAutotrim(t *testing.T) {
	f, e := zfsFake(t)
	if r := e.Handle(context.Background(), Request{Action: PoolCreate, Target: "cepat", Layout: "stripe", Devices: []string{"ata-SSD_E"}}); !r.OK {
		t.Fatal(r.Error)
	}
	if !strings.Contains(f.last(), "-o autotrim=on") {
		t.Errorf("SSD semua → autotrim: %s", f.last())
	}
}

func TestWipeDiskPagar(t *testing.T) {
	f, e := zfsFake(t)
	if r := e.Handle(context.Background(), Request{Action: DiskWipe, Target: "sde"}); !r.OK {
		t.Fatalf("disk bebas ditolak: %s", r.Error)
	}
	var wiped []string
	for _, c := range f.ran {
		if c[0] == "systemd-run" && strings.Contains(strings.Join(c, " "), "wipefs -a") {
			wiped = append(wiped, c[len(c)-1])
		}
	}
	if strings.Join(wiped, " ") != "/dev/sde1 /dev/sde" {
		t.Errorf("urutan wipefs salah (partisi dulu, lalu disk): %v", wiped)
	}
	for _, d := range []string{"sdc", "sdd", "sdz", "sde1", "../sda", "-a"} {
		if r := e.Handle(context.Background(), Request{Action: DiskWipe, Target: d}); r.OK {
			t.Errorf("%s seharusnya ditolak", d)
		}
	}
}

func TestParseImportable(t *testing.T) {
	out := `   pool: lama
     id: 1234567890
  state: ONLINE
 action: The pool can be imported using its name or numeric identifier.
 config:

	lama        ONLINE
	  mirror-0  ONLINE
	    ata-X   ONLINE

   pool: rusak
     id: 99
  state: DEGRADED
`
	ps := parseImportable(out)
	if len(ps) != 2 || ps[0] != (ImportablePool{"lama", "1234567890", "ONLINE"}) || ps[1].Name != "rusak" || ps[1].State != "DEGRADED" {
		t.Fatalf("%+v", ps)
	}
}

func TestZvolResizeHanyaNaik(t *testing.T) {
	f, e := newFake()
	base := e.Run
	e.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "zfs" && args[0] == "list" && args[len(args)-1] == "volume" {
			return "kolam/vm/disk1\n", nil
		}
		if name == "zfs" && args[0] == "get" {
			return "10737418240\n16384\n", nil
		}
		return base(ctx, name, args...)
	}
	if r := e.Handle(context.Background(), Request{Action: ZvolResize, Target: "kolam/vm/disk1", Value: 5 << 30}); r.OK {
		t.Error("mengecilkan zvol harus ditolak")
	}
	if r := e.Handle(context.Background(), Request{Action: ZvolResize, Target: "kolam/vm/disk1", Value: 20<<30 + 1}); !r.OK {
		t.Fatal(r.Error)
	}
	// dibulatkan ke kelipatan volblocksize
	if f.last() != "zfs set volsize=21474852864 kolam/vm/disk1" {
		t.Errorf("%q", f.last())
	}
}

func TestZvolCreate(t *testing.T) {
	f, e := newFake()
	if r := e.Handle(context.Background(), Request{Action: ZvolCreate, Target: "kolam/data", Name: "vm1",
		Value: 50 << 30, Sparse: true, BlockSize: "16K"}); !r.OK {
		t.Fatal(r.Error)
	}
	if f.last() != "zfs create -s -V 53687091200 -o volblocksize=16K kolam/data/vm1" {
		t.Errorf("%q", f.last())
	}
	for _, q := range []Request{
		{Target: "kolam/tidak-ada", Name: "v", Value: 1 << 30, BlockSize: "16K"},
		{Target: "kolam/data", Name: "../x", Value: 1 << 30, BlockSize: "16K"},
		{Target: "kolam/data", Name: "v", Value: 1 << 30, BlockSize: "7K"},
		{Target: "kolam/data", Name: "v", Value: 100, BlockSize: "16K"},
	} {
		q.Action = ZvolCreate
		if r := e.Handle(context.Background(), q); r.OK {
			t.Errorf("seharusnya ditolak: %+v", q)
		}
	}
}

func TestJobStatus(t *testing.T) {
	cases := map[string]string{
		"LoadState=loaded\nActiveState=activating\nResult=success\nInvocationID=abc\n": "running",
		"LoadState=loaded\nActiveState=active\nResult=success\nInvocationID=abc\n":     "ok",
		"LoadState=loaded\nActiveState=failed\nResult=exit-code\nInvocationID=abc\n":   "failed",
		"LoadState=not-found\nActiveState=inactive\nResult=success\nInvocationID=\n":   "none",
	}
	for show, want := range cases {
		_, e := newFake()
		e.Run = func(_ context.Context, name string, args ...string) (string, error) {
			if name == "systemctl" {
				return show, nil
			}
			return "baris log\n", nil
		}
		out, err := e.jobStatus(context.Background(), "zfs-install")
		if err != nil {
			t.Fatal(err)
		}
		var j JobInfo
		_ = json.Unmarshal([]byte(out), &j)
		if j.State != want {
			t.Errorf("%q → %s, seharusnya %s", show, j.State, want)
		}
	}
	_, e := newFake()
	if _, err := e.jobStatus(context.Background(), "../../etc"); err == nil {
		t.Error("nama job sembarang harus ditolak")
	}
}

func TestAddContrib(t *testing.T) {
	d822 := "Types: deb\nURIs: http://deb.debian.org/debian\nSuites: trixie trixie-updates\nComponents: main non-free-firmware\n\n# Components: main\nTypes: deb\nComponents: main contrib\n"
	out, ok := addContrib(d822, true)
	if !ok || !strings.Contains(out, "Components: main non-free-firmware contrib\n") || strings.Contains(out, "main contrib contrib") || !strings.Contains(out, "# Components: main\n") {
		t.Errorf("deb822:\n%s", out)
	}
	if _, ok := addContrib("Components: main contrib\n", true); ok {
		t.Error("sudah ada contrib → tidak diubah")
	}
	legacy := "deb http://deb.debian.org/debian bookworm main\n# deb http://x y main\ndeb-src http://deb.debian.org/debian bookworm main non-free\n"
	out, ok = addContrib(legacy, false)
	if !ok || !strings.Contains(out, "bookworm main contrib\n") || !strings.Contains(out, "# deb http://x y main\n") || !strings.Contains(out, "main non-free contrib") {
		t.Errorf("lama:\n%s", out)
	}
}

func TestKernelFlavour(t *testing.T) {
	for in, want := range map[string]string{
		"6.12.121+deb13-amd64": "amd64",
		"6.1.0-28-cloud-amd64": "cloud-amd64",
		"6.12.43+deb13-arm64":  "arm64",
		"6.1.0-9-rt-amd64":     "rt-amd64",
		"6.8.0-49-generic":     "",
		"6.1.0-21-armmp-lpae":  "armmp-lpae",
	} {
		if got := kernelFlavour(in); got != want {
			t.Errorf("%s → %q, seharusnya %q", in, got, want)
		}
	}
}

var _ = time.Now
