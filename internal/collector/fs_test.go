package collector

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseMounts(t *testing.T) {
	src := `sysfs /sys sysfs rw 0 0
/dev/nvme0n1p2 / ext4 rw,relatime 0 0
/dev/nvme0n1p1 /boot/efi vfat rw 0 0
tmpfs /run tmpfs rw 0 0
/dev/nvme0n1p2 /var/lib/docker/plugins ext4 rw 0 0
kolam/data /kolam/data zfs rw 0 0
overlay /var/lib/docker/overlay2/x/merged overlay rw 0 0
/dev/sdb1 /mnt/data\040usb exfat rw 0 0
`
	got := ParseMounts(src)
	var mounts []string
	for _, m := range got {
		mounts = append(mounts, m.Mount)
	}
	if strings.Join(mounts, "|") != "/|/boot/efi|/mnt/data usb" {
		t.Fatalf("%v", mounts)
	}
}

func TestUsedPct(t *testing.T) {
	// df: 61G terpakai, 161G sisa (cadangan root tidak dihitung) → 28%
	if p := (Filesystem{Used: 61, Avail: 161}).UsedPct(); p != 28 {
		t.Fatalf("%d", p)
	}
	if p := (Filesystem{Used: 0, Avail: 0}).UsedPct(); p != 0 {
		t.Fatalf("%d", p)
	}
}

func TestMeasureDirs(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "besar", "dalam"), 0o755)
	os.MkdirAll(filepath.Join(root, "kecil"), 0o755)
	big := make([]byte, 256<<10)
	for i := range big {
		big[i] = byte(i) // bukan nol, supaya tidak jadi sparse
	}
	os.WriteFile(filepath.Join(root, "besar", "dalam", "a.bin"), big, 0o644)
	os.WriteFile(filepath.Join(root, "kecil", "b.txt"), []byte("x"), 0o644)
	// hardlink dihitung sekali
	os.Link(filepath.Join(root, "besar", "dalam", "a.bin"), filepath.Join(root, "kecil", "a-link.bin"))
	os.Symlink("/etc", filepath.Join(root, "tautan"))

	r := MeasureDirs([]string{root, filepath.Join(root, "tidak-ada")}, time.Minute)
	d := r.Dirs[0]
	if d.Error != "" || d.Files != 3 { // a.bin (+link sekali), b.txt, tautan
		t.Fatalf("%+v", d)
	}
	if d.Top[0].Name != "besar" || !d.Top[0].Dir || d.Top[0].Size < 256<<10 {
		t.Fatalf("top: %+v", d.Top)
	}
	for _, c := range d.Top {
		if c.Name == "kecil" && c.Size >= 256<<10 {
			t.Fatalf("hardlink dihitung dua kali: %+v", d.Top)
		}
	}
	if d.Size < 256<<10 || d.Size > 2<<20 {
		t.Fatalf("ukuran aneh: %d", d.Size)
	}
	if r.Dirs[1].Error == "" {
		t.Fatal("folder yang tidak ada harus error")
	}
	// round-trip cache
	p := filepath.Join(t.TempDir(), "dirs.json")
	if err := WriteDirCache(p, r); err != nil {
		t.Fatal(err)
	}
	back, err := ReadDirCache(p)
	if err != nil || !back.Present || len(back.Dirs) != 2 {
		t.Fatalf("%v %+v", err, back)
	}
	if r0, err := ReadDirCache(filepath.Join(t.TempDir(), "x.json")); err != nil || r0.Present {
		t.Fatal("cache yang belum ada bukan error")
	}
}
