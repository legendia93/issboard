package collector

// Disk fisik beserta nama by-id-nya, untuk panduan ZFS dan (fase 10B) menu
// disk. Dibaca dari /dev/disk/by-id dan /sys/block saja: tanpa root, tanpa
// smartctl, dan tanpa I/O ke disknya — disk yang tidur tetap tidur.

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Disk struct {
	Name       string `json:"name"` // sda, nvme0n1
	SizeBytes  int64  `json:"size_bytes"`
	Rotational bool   `json:"rotational"`
	Removable  bool   `json:"removable,omitempty"`
	Model      string `json:"model,omitempty"`
	// IDs: nama di /dev/disk/by-id untuk disk utuh (bukan partisi), yang
	// memuat model + nomor seri lebih dulu (ata-, nvme-, scsi-, usb-), lalu
	// wwn-/eui. Yang pertama adalah yang dianjurkan untuk zpool create.
	IDs []string `json:"ids"`
	// Pool: anggota pool mana disk ini, kalau ada.
	Pool string `json:"pool,omitempty"`
	// PoolName: nama yang dipakai pool itu untuk disk ini, persis seperti di
	// `zpool status` — supaya terlihat apakah pool memakai by-id atau sdX.
	PoolName string `json:"pool_name,omitempty"`
	// InUse: disk (atau salah satu partisinya) sedang dipakai di luar ZFS —
	// ter-mount, swap, atau dipegang device-mapper (LVM/LUKS). Disk sistem
	// selalu masuk sini. Kosong = tidak terlihat dipakai.
	InUse string `json:"in_use,omitempty"`
	// Parts: jumlah partisi. Disk berpartisi harus dikosongkan dulu sebelum
	// masuk pool baru (zpool create menolaknya tanpa -f, dan -f tidak dipakai).
	Parts int `json:"parts,omitempty"`
}

// Perangkat blok yang bukan disk fisik: loop, ram, zvol (zd), device-mapper,
// md, optik, zram.
var notDisk = regexp.MustCompile(`^(loop|ram|zd|dm-|md|sr|zram|nbd)`)

// KernelDiskName: nama yang bisa berubah urutan antar boot (sdX, nvmeXnY,
// vdX), dengan atau tanpa nomor partisi. Inilah yang tidak boleh dipakai
// sebagai anggota pool.
var KernelDiskName = regexp.MustCompile(`^(sd[a-z]+|vd[a-z]+|hd[a-z]+|xvd[a-z]+|nvme\d+n\d+)(p?\d+)?$`)

func idRank(id string) int {
	for i, p := range []string{"ata-", "nvme-", "scsi-", "usb-"} {
		if strings.HasPrefix(id, p) {
			// nvme-eui.* dan nvme-*_1 (namespace) di belakang nama bermodel.
			if p == "nvme-" && (strings.HasPrefix(id, "nvme-eui.") || strings.HasPrefix(id, "nvme-nvme.") || strings.HasSuffix(id, "_1")) {
				return 5
			}
			return i
		}
	}
	return 6
}

// parentDisk: sda1 → sda, nvme0n1p3 → nvme0n1, sda → sda. Lewat sysfs, bukan
// tebakan dari nama: /sys/class/block/<part> adalah anak dari disknya.
func parentDisk(sysClassBlock, name string) string {
	if _, err := os.Stat(filepath.Join(sysClassBlock, name, "partition")); err != nil {
		return name
	}
	real, err := filepath.EvalSymlinks(filepath.Join(sysClassBlock, name))
	if err != nil {
		return name
	}
	return filepath.Base(filepath.Dir(real))
}

func readTrim(p string) string {
	b, _ := os.ReadFile(p)
	return strings.TrimSpace(string(b))
}

// markInUse: /proc/mounts, /proc/swaps, dan holders di sysfs. Semuanya
// dibaca tanpa root.
func markInUse(root, sysBlock string, disks map[string]*Disk) {
	sysClass := filepath.Join(root, "sys/class/block")
	set := func(dev, why string) {
		if d, ok := disks[parentDisk(sysClass, dev)]; ok && d.InUse == "" {
			d.InUse = why
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "proc/mounts")); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 && strings.HasPrefix(f[0], "/dev/") {
				set(strings.TrimPrefix(f[0], "/dev/"), "ter-mount di "+f[1])
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "proc/swaps")); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Fields(line)
			if len(f) >= 1 && strings.HasPrefix(f[0], "/dev/") {
				set(strings.TrimPrefix(f[0], "/dev/"), "swap")
			}
		}
	}
	// holders: disk/partisi yang dipegang dm (LVM, LUKS) atau md (RAID).
	for name, d := range disks {
		dirs := []string{filepath.Join(sysBlock, name)}
		if subs, err := os.ReadDir(filepath.Join(sysBlock, name)); err == nil {
			for _, e := range subs {
				if strings.HasPrefix(e.Name(), name) {
					dirs = append(dirs, filepath.Join(sysBlock, name, e.Name()))
				}
			}
		}
		for _, dir := range dirs {
			if hs, err := os.ReadDir(filepath.Join(dir, "holders")); err == nil && len(hs) > 0 && d.InUse == "" {
				d.InUse = "dipakai " + hs[0].Name() + " (LVM/LUKS/RAID)"
			}
		}
	}
}

// CollectDisks: root biasanya "/" (test memakai folder palsu).
func CollectDisks(root string, pools []Pool) ([]Disk, error) {
	sysBlock := filepath.Join(root, "sys/block")
	sysClass := filepath.Join(root, "sys/class/block")
	byID := filepath.Join(root, "dev/disk/by-id")

	ents, err := os.ReadDir(sysBlock)
	if err != nil {
		return nil, err
	}
	disks := map[string]*Disk{}
	for _, e := range ents {
		n := e.Name()
		if notDisk.MatchString(n) {
			continue
		}
		sectors, _ := strconv.ParseInt(readTrim(filepath.Join(sysBlock, n, "size")), 10, 64)
		if sectors == 0 {
			continue // pembaca kartu kosong, slot tanpa media
		}
		parts, _ := filepath.Glob(filepath.Join(sysBlock, n, n+"*", "partition"))
		disks[n] = &Disk{
			Parts:      len(parts),
			Name:       n,
			SizeBytes:  sectors * 512, // /sys/block/*/size selalu dalam sektor 512 byte
			Rotational: readTrim(filepath.Join(sysBlock, n, "queue/rotational")) == "1",
			Removable:  readTrim(filepath.Join(sysBlock, n, "removable")) == "1",
			Model:      readTrim(filepath.Join(sysBlock, n, "device/model")),
		}
	}

	// by-id → disk utuh. Nama by-id partisi (…-part1) ikut dipetakan ke
	// disknya, karena pool bisa saja dibuat di atas partisi.
	idToDisk := map[string]string{}
	if ids, err := os.ReadDir(byID); err == nil {
		for _, e := range ids {
			t, err := os.Readlink(filepath.Join(byID, e.Name()))
			if err != nil {
				continue
			}
			dev := filepath.Base(t)
			parent := parentDisk(sysClass, dev)
			idToDisk[e.Name()] = parent
			if d, ok := disks[parent]; ok && dev == parent {
				d.IDs = append(d.IDs, e.Name())
			}
		}
	}

	markInUse(root, sysBlock, disks)

	for _, p := range pools {
		for _, dev := range p.Devices {
			name := dev
			if d, ok := idToDisk[dev]; ok {
				name = d
			} else {
				name = parentDisk(sysClass, strings.TrimPrefix(dev, "/dev/"))
			}
			if d, ok := disks[name]; ok {
				d.Pool, d.PoolName = p.Name, dev
			}
		}
	}

	out := make([]Disk, 0, len(disks))
	for _, d := range disks {
		sort.Slice(d.IDs, func(i, j int) bool {
			ri, rj := idRank(d.IDs[i]), idRank(d.IDs[j])
			if ri != rj {
				return ri < rj
			}
			return d.IDs[i] < d.IDs[j]
		})
		if d.IDs == nil {
			d.IDs = []string{}
		}
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// DemoDisks: cocok dengan pool di DemoSnapshot — pool-arsip masih memakai sdX.
func DemoDisks() []Disk {
	d := func(name, model string, size float64, rot bool, id, pool, poolName string) Disk {
		return Disk{Name: name, SizeBytes: int64(size), Rotational: rot, Model: model,
			IDs: []string{id}, Pool: pool, PoolName: poolName}
	}
	return []Disk{
		{Name: "nvme0n1", SizeBytes: 512e9, Model: "DEMO NVMe 512GB", IDs: []string{"nvme-DEMO_NVMe_512GB_D0000"}, InUse: "ter-mount di /"},
		d("sda", "DEMO SSD 2TB", 2e12, false, "ata-DEMO-DISK-A", "pool-cepat", "ata-DEMO-DISK-A"),
		d("sdb", "DEMO SSD 2TB", 2e12, false, "ata-DEMO-DISK-B", "pool-cepat", "ata-DEMO-DISK-B"),
		d("sdc", "DEMO HDD 10TB", 10e12, true, "ata-DEMO-DISK-C", "pool-arsip", "sdc"),
		d("sdd", "DEMO HDD 10TB", 10e12, true, "ata-DEMO-DISK-D", "pool-arsip", "sdd"),
		d("sde", "DEMO HDD 4TB", 4e12, true, "ata-DEMO-DISK-E", "pool-uji", "ata-DEMO-DISK-E"),
		d("sdf", "DEMO HDD 4TB", 4e12, true, "ata-DEMO-DISK-F", "pool-uji", "ata-DEMO-DISK-F"),
		d("sdg", "DEMO HDD 8TB", 8e12, true, "ata-DEMO-DISK-G", "", ""),
		d("sdh", "DEMO HDD 8TB", 8e12, true, "ata-DEMO-DISK-H", "", ""),
		// Disk bekas berpartisi: harus dikosongkan dulu sebelum masuk pool.
		{Name: "sdi", SizeBytes: 8e12, Rotational: true, Model: "DEMO HDD 8TB", IDs: []string{"ata-DEMO-DISK-I"}, Parts: 2},
	}
}
