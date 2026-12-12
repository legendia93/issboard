package collector

import (
	"os"
	"path/filepath"
	"testing"
)

// sysfs & by-id palsu: sda (HDD, pool memakai partisi by-id), sdb (SSD, pool
// memakai nama kernel), loop0 & zd0 yang harus diabaikan.
func TestCollectDisks(t *testing.T) {
	root := t.TempDir()
	w := func(p, v string) {
		t.Helper()
		full := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(v+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ln := func(target, p string) {
		t.Helper()
		full := filepath.Join(root, p)
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.Symlink(target, full); err != nil {
			t.Fatal(err)
		}
	}
	w("sys/block/sda/size", "15628053168")
	w("sys/block/sda/queue/rotational", "1")
	w("sys/block/sda/device/model", "WDC WD80EFAX")
	w("sys/block/sda/sda1/partition", "1")
	w("sys/block/sdb/size", "3907029168")
	w("sys/block/sdb/queue/rotational", "0")
	w("sys/block/loop0/size", "100")
	w("sys/block/zd0/size", "100")
	ln("../../block/sda", "sys/class/block/sda")
	ln("../../block/sda/sda1", "sys/class/block/sda1")
	ln("../../block/sdb", "sys/class/block/sdb")
	ln("../../sda", "dev/disk/by-id/wwn-0x5000c500aaaa")
	ln("../../sda", "dev/disk/by-id/ata-WDC_WD80EFAX_SERI1")
	ln("../../sda1", "dev/disk/by-id/ata-WDC_WD80EFAX_SERI1-part1")
	ln("../../sdb", "dev/disk/by-id/ata-SSD_SERI2")
	// sdc: disk sistem (partisi ter-mount di /), sdd: dipegang LVM, sde: bebas.
	for _, n := range []string{"sdc", "sdd", "sde"} {
		w("sys/block/"+n+"/size", "1000")
		ln("../../block/"+n, "sys/class/block/"+n)
	}
	w("sys/block/sdc/sdc2/partition", "2")
	ln("../../block/sdc/sdc2", "sys/class/block/sdc2")
	w("sys/block/sdd/sdd1/partition", "1")
	w("sys/block/sdd/sdd1/holders/dm-0", "")
	ln("../../block/sdd/sdd1", "sys/class/block/sdd1")
	w("proc/mounts", "/dev/sdc2 / ext4 rw 0 0\nkolam/data /kolam/data zfs rw 0 0")
	w("proc/swaps", "Filename Type Size Used Priority")

	pools := []Pool{
		{Name: "kolam", Devices: []string{"ata-WDC_WD80EFAX_SERI1-part1"}},
		{Name: "cepat", Devices: []string{"sdb"}},
	}
	ds, err := CollectDisks(root, pools)
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 5 {
		t.Fatalf("loop & zvol harus diabaikan, dapat %+v", ds)
	}
	a, b := ds[0], ds[1]
	if a.Name != "sda" || !a.Rotational || a.SizeBytes != 15628053168*512 || a.Model != "WDC WD80EFAX" {
		t.Errorf("sda salah: %+v", a)
	}
	// Nama bermodel+seri di depan wwn; partisi tidak masuk daftar disk utuh.
	if len(a.IDs) != 2 || a.IDs[0] != "ata-WDC_WD80EFAX_SERI1" || a.IDs[1] != "wwn-0x5000c500aaaa" {
		t.Errorf("urutan/isi by-id sda salah: %v", a.IDs)
	}
	if a.Pool != "kolam" || a.PoolName != "ata-WDC_WD80EFAX_SERI1-part1" {
		t.Errorf("partisi by-id harus dipetakan ke disknya: %+v", a)
	}
	if b.Pool != "cepat" || b.PoolName != "sdb" || b.Rotational {
		t.Errorf("sdb salah: %+v", b)
	}
	if ds[2].InUse != "ter-mount di /" || ds[3].InUse == "" || ds[4].InUse != "" || a.InUse != "" {
		t.Errorf("penanda dipakai salah: sdc=%q sdd=%q sde=%q sda=%q", ds[2].InUse, ds[3].InUse, ds[4].InUse, a.InUse)
	}
}
