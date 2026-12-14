package ops

// Fase 10B — ZFS dari nol: pasang ZFS, kosongkan disk, buat/impor/ekspor/
// hancurkan pool, pindah ke nama by-id, zvol.
//
// Semua yang me-mount, melepas, atau menulis ke disk berjalan lewat
// systemd-run di namespace host (lihat createDataset): helper punya mount
// namespace sendiri dan melihat /etc, /usr, /var hanya-baca.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/legendia93/issboard/internal/collector"
)

// ---------- job: pekerjaan yang makan menit ----------

// JobPrefix: nama unit sementara. Nama job adalah daftar tertutup.
const JobPrefix = "issboard-job-"

var jobNames = map[string]bool{"zfs-install": true, "backup-init": true, "backup-run": true, "backup-uji": true, AptJob: true,
	StackJob: true, DockerJob: true, NetJob: true, BaseJob: true, ConvertJob: true, RollbackJob: true}

func ValidJob(name string) bool { return jobNames[name] }

// startJob menyalakan `issboard-helper job <name>` sebagai unit oneshot
// sementara, TANPA menunggu. RemainAfterExit menahan unitnya setelah selesai
// supaya hasil (sukses/gagal) masih bisa dibaca halaman; sisa run lama
// dibersihkan dulu. Unit yang masih berjalan = tolak, bukan jalankan dua kali.
//
// args: hanya untuk job apt — dirakit aptRun dari nilai yang sudah lolos
// validasi, dan diperiksa lagi oleh job itu sendiri.
func (e *Executor) startJob(ctx context.Context, name string, args ...string) (string, error) {
	if !ValidJob(name) {
		return "", fmt.Errorf("job tidak dikenal: %q", name)
	}
	unit := JobPrefix + name
	st, _ := e.jobState(ctx, unit)
	if st.State == "running" {
		return "", fmt.Errorf("%s masih berjalan", name)
	}
	_, _ = e.Run(ctx, "systemctl", "stop", unit)
	_, _ = e.Run(ctx, "systemctl", "reset-failed", unit)
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	run := append([]string{"--no-block", "--quiet", "--unit=" + unit,
		"--property=Type=oneshot", "--property=RemainAfterExit=yes",
		"-E", "DEBIAN_FRONTEND=noninteractive", "-E", "LC_ALL=C",
		self, "job", name}, args...)
	if _, err := e.Run(ctx, "systemd-run", run...); err != nil {
		return "", err
	}
	return name + " berjalan", nil
}

// JobInfo: keadaan satu job untuk halaman. State: none | running | ok | failed.
type JobInfo struct {
	State string `json:"state"`
	Log   string `json:"log"`
	// Progress: hanya job apt yang sedang berjalan (APT::Status-Fd).
	Progress *AptProgress `json:"progress,omitempty"`
}

func (e *Executor) jobState(ctx context.Context, unit string) (JobInfo, string) {
	out, err := e.Run(ctx, "systemctl", "show", unit, "-p", "LoadState", "-p", "ActiveState", "-p", "Result", "-p", "InvocationID")
	if err != nil {
		return JobInfo{State: "none"}, ""
	}
	p := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(l), "=")
		p[k] = v
	}
	info := JobInfo{State: "none"}
	switch {
	case p["LoadState"] == "not-found" || p["InvocationID"] == "":
	case p["ActiveState"] == "activating" || p["ActiveState"] == "deactivating":
		info.State = "running"
	case p["ActiveState"] == "active" && p["Result"] == "success":
		info.State = "ok"
	case p["ActiveState"] == "failed" || (p["Result"] != "" && p["Result"] != "success"):
		info.State = "failed"
	}
	return info, p["InvocationID"]
}

func (e *Executor) jobStatus(ctx context.Context, name string) (string, error) {
	if !ValidJob(name) {
		return "", fmt.Errorf("job tidak dikenal: %q", name)
	}
	unit := JobPrefix + name
	info, inv := e.jobState(ctx, unit)
	if inv != "" {
		// Hanya keluaran run terakhir, bukan semua run yang pernah ada.
		info.Log, _ = e.Run(ctx, "journalctl", "-u", unit, "_SYSTEMD_INVOCATION_ID="+inv,
			"-o", "cat", "--no-pager", "-n", "300")
	}
	if name == AptJob && info.State == "running" {
		info.Progress = readAptProgress()
	}
	b, _ := json.Marshal(info)
	return string(b), nil
}

// ---------- disk & pool ----------

var poolNameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,62}$`)

var reservedPool = map[string]bool{"mirror": true, "raidz": true, "raidz1": true, "raidz2": true, "raidz3": true,
	"draid": true, "spare": true, "log": true, "cache": true, "special": true, "dedup": true}

// ValidPoolName: aturan zpool (huruf di depan, tanpa kata kunci vdev,
// tanpa awalan c0–c9 yang dibaca sebagai nama perangkat Solaris).
func ValidPoolName(n string) error {
	if !poolNameRe.MatchString(n) || reservedPool[strings.ToLower(n)] || regexp.MustCompile(`^c[0-9]`).MatchString(n) {
		return fmt.Errorf("nama pool %q tidak sah: huruf di depan, lalu huruf/angka/_ . -, bukan kata kunci zpool", n)
	}
	return nil
}

// MinDisks: jumlah disk minimum per bentuk vdev.
var MinDisks = map[string]int{"mirror": 2, "raidz1": 3, "raidz2": 4, "stripe": 1}

// DiskRoot: akar sysfs/dev untuk pembaca disk; diganti di test.
var DiskRoot = "/"

func (e *Executor) disks(ctx context.Context) ([]collector.Disk, error) {
	var pools []collector.Pool
	if out, err := e.Run(ctx, "zpool", "list", "-H", "-o", "name"); err == nil {
		for _, n := range strings.Fields(out) {
			st, _ := e.Run(ctx, "zpool", "status", n)
			p := collector.Pool{Name: n}
			collector.ParsePoolStatus(st, &p)
			pools = append(pools, p)
		}
	}
	return collector.CollectDisks(DiskRoot, pools)
}

// freeDisk: disk utuh yang boleh disentuh — tidak di pool, tidak dipakai
// sistem (mount, swap, LVM/LUKS/RAID).
func freeDisk(ds []collector.Disk, match func(collector.Disk) bool) (collector.Disk, error) {
	for _, d := range ds {
		if !match(d) {
			continue
		}
		if d.Pool != "" {
			return d, fmt.Errorf("%s anggota pool %s", d.Name, d.Pool)
		}
		if d.InUse != "" {
			return d, fmt.Errorf("%s sedang dipakai: %s", d.Name, d.InUse)
		}
		return d, nil
	}
	return collector.Disk{}, fmt.Errorf("disk tidak ditemukan")
}

// host: perintah di namespace host lewat systemd-run, menunggu hasilnya.
func (e *Executor) host(ctx context.Context, tag string, cmd ...string) (string, error) {
	return e.Run(ctx, "systemd-run", append([]string{"--pipe", "--wait", "--collect", "--quiet",
		"--unit=issboard-" + tag + "-" + strconv.FormatInt(e.Now().UnixNano(), 36)}, cmd...)...)
}

func (e *Executor) createPool(ctx context.Context, req Request) (string, error) {
	if err := ValidPoolName(req.Target); err != nil {
		return "", err
	}
	if _, err := e.pool(ctx, req.Target); err == nil {
		return "", fmt.Errorf("pool %q sudah ada", req.Target)
	}
	min, ok := MinDisks[req.Layout]
	if !ok {
		return "", fmt.Errorf("bentuk pool tidak dikenal: %q", req.Layout)
	}
	if len(req.Devices) < min {
		return "", fmt.Errorf("%s butuh minimal %d disk", req.Layout, min)
	}
	ds, err := e.disks(ctx)
	if err != nil {
		return "", err
	}
	seen := map[string]bool{}
	allSSD := true
	var paths []string
	for _, id := range req.Devices {
		if seen[id] {
			return "", fmt.Errorf("disk %s dipilih dua kali", id)
		}
		seen[id] = true
		d, err := freeDisk(ds, func(d collector.Disk) bool { return contains(d.IDs, id) })
		if err != nil {
			return "", fmt.Errorf("%s: %w", id, err)
		}
		if d.Rotational {
			allSSD = false
		}
		// Jalur by-id yang ditulis ke zpool: dari daftar helper sendiri.
		paths = append(paths, "/dev/disk/by-id/"+id)
	}
	args := []string{"zpool", "create", "-o", "ashift=12"}
	if allSSD {
		args = append(args, "-o", "autotrim=on")
	}
	args = append(args, "-O", "compression=lz4", "-O", "atime=off", "-O", "xattr=sa",
		"-O", "acltype=posixacl", "-O", "mountpoint=/"+req.Target, req.Target)
	if req.Layout != "stripe" {
		args = append(args, req.Layout)
	}
	args = append(args, paths...)
	if _, err := e.host(ctx, "zpool-create", args...); err != nil {
		return "", err
	}
	return fmt.Sprintf("pool %s dibuat (%s, %d disk), ter-mount di /%s", req.Target, req.Layout, len(paths), req.Target), nil
}

// wipeDisk menghapus tanda tangan partisi & filesystem dari satu disk utuh
// yang tidak dipakai. Isi data tidak ditimpa (cepat), tapi tanpa tabel
// partisi dan label, isinya praktis hilang.
func (e *Executor) wipeDisk(ctx context.Context, name string) (string, error) {
	ds, err := e.disks(ctx)
	if err != nil {
		return "", err
	}
	d, err := freeDisk(ds, func(d collector.Disk) bool { return d.Name == name })
	if err != nil {
		return "", err
	}
	parts, _ := filepath.Glob(filepath.Join(DiskRoot, "sys/block", d.Name, d.Name+"*"))
	for _, p := range parts {
		dev := "/dev/" + filepath.Base(p)
		// Label ZFS lama ada di awal DAN akhir partisi; wipefs tidak selalu
		// menghapus semuanya. Gagal di sini (bukan anggota ZFS) diabaikan.
		_, _ = e.host(ctx, "labelclear", "zpool", "labelclear", "-f", dev)
		if _, err := e.host(ctx, "wipefs", "wipefs", "-a", dev); err != nil {
			return "", err
		}
	}
	if _, err := e.host(ctx, "wipefs", "wipefs", "-a", "/dev/"+d.Name); err != nil {
		return "", err
	}
	_, _ = e.host(ctx, "rereadpt", "blockdev", "--rereadpt", "/dev/"+d.Name)
	return fmt.Sprintf("%s dikosongkan (%d partisi dihapus)", d.Name, len(parts)), nil
}

// ImportablePool: pool yang ada di disk tapi belum diimpor.
type ImportablePool struct {
	Name  string `json:"name"`
	ID    string `json:"id"`
	State string `json:"state"`
}

func parseImportable(out string) []ImportablePool {
	var ps []ImportablePool
	for _, l := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), ":")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch k {
		case "pool":
			ps = append(ps, ImportablePool{Name: v})
		case "id":
			if len(ps) > 0 {
				ps[len(ps)-1].ID = v
			}
		case "state":
			if len(ps) > 0 {
				ps[len(ps)-1].State = v
			}
		}
	}
	return ps
}

func (e *Executor) importable(ctx context.Context) ([]ImportablePool, error) {
	// Keluar 1 dengan "no pools available" bukan galat.
	out, err := e.Run(ctx, "zpool", "import", "-d", "/dev/disk/by-id")
	if err != nil && !strings.Contains(out+err.Error(), "no pools available") {
		return nil, err
	}
	return parseImportable(out), nil
}

func (e *Executor) importPool(ctx context.Context, name string) (string, error) {
	ps, err := e.importable(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range ps {
		if p.Name == name {
			if _, err := e.host(ctx, "zpool-import", "zpool", "import", "-d", "/dev/disk/by-id", name); err != nil {
				return "", err
			}
			return "pool " + name + " diimpor dengan nama disk by-id", nil
		}
	}
	return "", fmt.Errorf("pool %q tidak ada di daftar yang bisa diimpor", name)
}

func (e *Executor) poolByID(ctx context.Context, name string) (string, error) {
	p, err := e.pool(ctx, name)
	if err != nil {
		return "", err
	}
	if _, err := e.host(ctx, "zpool-export", "zpool", "export", p); err != nil {
		return "", fmt.Errorf("pool masih dipakai (hentikan container/layanan yang menulis ke sana) — tidak ada yang berubah: %w", err)
	}
	if _, err := e.host(ctx, "zpool-import", "zpool", "import", "-d", "/dev/disk/by-id", p); err != nil {
		// Jangan tinggalkan pool dalam keadaan terekspor.
		if _, err2 := e.host(ctx, "zpool-import", "zpool", "import", p); err2 != nil {
			return "", fmt.Errorf("⚠ pool %s TEREKSPOR dan gagal diimpor lagi — impor dari menu ZFS: %v / %v", p, err, err2)
		}
		return "", fmt.Errorf("impor dengan by-id gagal, pool diimpor lagi seperti semula: %w", err)
	}
	return "pool " + p + " sekarang memakai nama disk by-id", nil
}

// ---------- zvol ----------

var BlockSizes = []string{"4K", "8K", "16K", "32K", "64K", "128K"}

func blockBytes(bs string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSuffix(bs, "K"), 10, 64)
	return n << 10
}

func roundUp(n, m int64) int64 { return (n + m - 1) / m * m }

func (e *Executor) volume(ctx context.Context, want string) (string, error) {
	out, err := e.Run(ctx, "zfs", "list", "-H", "-o", "name", "-t", "volume")
	if err != nil {
		return "", err
	}
	if contains(strings.Fields(out), want) {
		return want, nil
	}
	return "", fmt.Errorf("zvol %q tidak ada", want)
}

func (e *Executor) createZvol(ctx context.Context, req Request) (string, error) {
	if _, err := e.dataset(ctx, req.Target); err != nil {
		return "", fmt.Errorf("dataset induk: %w", err)
	}
	if _, err := e.volume(ctx, req.Target); err == nil {
		return "", fmt.Errorf("%s adalah zvol — induk zvol harus dataset", req.Target)
	}
	if err := ValidName(req.Name); err != nil {
		return "", err
	}
	if !contains(BlockSizes, req.BlockSize) {
		return "", fmt.Errorf("volblocksize %q tidak dikenal", req.BlockSize)
	}
	if req.Value < 1<<20 {
		return "", fmt.Errorf("ukuran zvol minimal 1 MiB")
	}
	name := req.Target + "/" + req.Name
	if _, err := e.dataset(ctx, name); err == nil {
		return "", fmt.Errorf("%s sudah ada", name)
	}
	size := roundUp(req.Value, blockBytes(req.BlockSize))
	args := []string{"create"}
	if req.Sparse {
		args = append(args, "-s")
	}
	args = append(args, "-V", strconv.FormatInt(size, 10), "-o", "volblocksize="+req.BlockSize, name)
	if _, err := e.Run(ctx, "zfs", args...); err != nil {
		return "", err
	}
	return "zvol " + name + " dibuat: /dev/zvol/" + name, nil
}

func (e *Executor) resizeZvol(ctx context.Context, req Request) (string, error) {
	v, err := e.volume(ctx, req.Target)
	if err != nil {
		return "", err
	}
	out, err := e.Run(ctx, "zfs", "get", "-Hp", "-o", "value", "volsize,volblocksize", v)
	if err != nil {
		return "", err
	}
	f := strings.Fields(out)
	if len(f) < 2 {
		return "", fmt.Errorf("volsize %s tidak terbaca", v)
	}
	cur, _ := strconv.ParseInt(f[0], 10, 64)
	bs, _ := strconv.ParseInt(f[1], 10, 64)
	if bs <= 0 {
		bs = 16 << 10
	}
	size := roundUp(req.Value, bs)
	// Mengecilkan zvol memotong filesystem di dalamnya: ditolak selamanya.
	if size <= cur {
		return "", fmt.Errorf("zvol hanya bisa diperbesar (sekarang %d byte)", cur)
	}
	if _, err := e.Run(ctx, "zfs", "set", "volsize="+strconv.FormatInt(size, 10), v); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s diperbesar; perbesar juga filesystem/partisi di dalamnya", v), nil
}

// zvolBusy: zvol (atau partisinya) ter-mount atau dipegang device lain.
func zvolBusy(root, name string) string {
	t, err := os.Readlink(filepath.Join(root, "dev/zvol", name))
	if err != nil {
		return ""
	}
	zd := filepath.Base(t) // zd0
	sys := filepath.Join(root, "sys/block", zd)
	dirs, _ := filepath.Glob(filepath.Join(sys, zd+"*"))
	dirs = append(dirs, sys)
	for _, d := range dirs {
		if hs, _ := os.ReadDir(filepath.Join(d, "holders")); len(hs) > 0 {
			return "dipegang " + hs[0].Name()
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "proc/mounts")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) >= 2 && (strings.HasPrefix(f[0], "/dev/"+zd) || strings.HasPrefix(f[0], "/dev/zvol/"+name)) {
				return "ter-mount di " + f[1]
			}
		}
	}
	return ""
}

func (e *Executor) destroyZvol(ctx context.Context, target string) (string, error) {
	v, err := e.volume(ctx, target)
	if err != nil {
		return "", err
	}
	if why := zvolBusy(DiskRoot, v); why != "" {
		return "", fmt.Errorf("%s masih dipakai (%s) — lepas dulu", v, why)
	}
	if _, err := e.Run(ctx, "zfs", "destroy", "-r", v); err != nil {
		return "", err
	}
	return "zvol " + v + " dihapus beserta snapshot-nya", nil
}
