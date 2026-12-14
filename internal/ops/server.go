package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/legendia93/issboard/internal/backup"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/legendia93/issboard/internal/config"
)

// Executor mengerjakan permintaan di sisi root. Semua sentuhan ke sistem
// lewat field fungsi supaya bisa diuji tanpa root, tanpa ZFS, tanpa disk.
type Executor struct {
	Run       func(ctx context.Context, name string, args ...string) (string, error)
	ReadFile  func(path string) ([]byte, error)
	WriteFile func(path string, data []byte, perm os.FileMode) error
	Remove    func(path string) error
	// PersistDir adalah folder modprobe.d; bisa diganti di test.
	PersistDir string
	Now        func() time.Time
	// AgentEnv dan SettingsFile: berkas pengaturan notifikasi dan aplikasi;
	// AgentBin: issboard-agent untuk tes kirim. Bisa diganti di test.
	AgentEnv     string
	SettingsFile string
	BackupEnv    string
	DBEnv        string
	RcloneConf   string
	AgentBin     string
}

// NewExecutor memakai sistem sungguhan.
func NewExecutor() *Executor {
	return &Executor{
		Run: func(ctx context.Context, name string, args ...string) (string, error) {
			out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
			if err != nil {
				return string(out), fmt.Errorf("%s %s: %w: %s", name,
					strings.Join(args, " "), err, strings.TrimSpace(string(out)))
			}
			return string(out), nil
		},
		ReadFile:     os.ReadFile,
		WriteFile:    writeAtomic,
		Remove:       os.Remove,
		PersistDir:   ModprobeDir,
		Now:          time.Now,
		AgentEnv:     AgentEnvFile,
		SettingsFile: config.SettingsFile,
		BackupEnv:    BackupEnvFile,
		DBEnv:        DBEnvFile,
		RcloneConf:   backup.RcloneConf,
		AgentBin:     agentBin(),
	}
}

// Handle memvalidasi lalu mengerjakan satu permintaan.
//
// Urutannya selalu: cocokkan target dengan daftar dari sistem → baru
// jalankan. Tidak ada satu pun cabang di bawah yang meneruskan teks dari
// permintaan ke exec tanpa lewat daftar itu.
func (e *Executor) Handle(ctx context.Context, req Request) Response {
	out, err := e.handle(ctx, req)
	if err != nil {
		return Response{OK: false, Output: out, Error: err.Error()}
	}
	return Response{OK: true, Output: out}
}

func (e *Executor) handle(ctx context.Context, req Request) (string, error) {
	switch req.Action {
	case ScrubStart, ScrubStop, ScrubPause:
		pool, err := e.pool(ctx, req.Target)
		if err != nil {
			return "", err
		}
		args := []string{"scrub"}
		switch req.Action {
		case ScrubStop:
			args = append(args, "-s")
		case ScrubPause:
			args = append(args, "-p")
		}
		return e.Run(ctx, "zpool", append(args, pool)...)

	case SmartShort, SmartLong, SmartAbort:
		dev, err := e.device(ctx, req.Target)
		if err != nil {
			return "", err
		}
		var args []string
		switch req.Action {
		case SmartShort:
			args = []string{"-t", "short"}
		case SmartLong:
			args = []string{"-t", "long"}
		case SmartAbort:
			args = []string{"-X"}
		}
		return e.Run(ctx, "smartctl", append(args, dev...)...)

	case SmartRefresh:
		// --no-block: pengumpul SMART bisa makan puluhan detik per disk, dan
		// hasilnya memang dibaca dari berkas cache, bukan dari jawaban ini.
		return e.Run(ctx, "systemctl", "start", "--no-block", "issboard-smart.service")

	case SysUserAdd:
		return e.sysUserAdd(ctx, req)
	case SysSudo:
		return e.sysSudo(ctx, req)

	case AuthTOTP:
		return authTOTP(req)

	case DirsRefresh:
		// Sama seperti SMART: hasilnya dibaca dari berkas cache.
		return e.Run(ctx, "systemctl", "start", "--no-block", "issboard-dirs.service")

	case ARCSet:
		return e.setARC(req.Value, req.Persist)

	case SnapCreate:
		ds, err := e.dataset(ctx, req.Target)
		if err != nil {
			return "", err
		}
		if err := ValidTag(req.Name); err != nil {
			return "", err
		}
		name := SnapName(ds, req.Name, e.Now())
		args := []string{"snapshot"}
		if req.Recursive {
			args = append(args, "-r")
		}
		if _, err := e.Run(ctx, "zfs", append(args, name)...); err != nil {
			return "", err
		}
		return "dibuat " + name, nil

	case SnapRollbackPlan:
		return e.rollbackPlanJSON(ctx, req.Target)
	case SnapRollback:
		return e.startRollback(ctx, req.Target, req.Value)

	case SnapDestroy:
		snap, err := e.snapshot(ctx, req.Target)
		if err != nil {
			return "", err
		}
		// Tanpa -r dan tanpa -R, selamanya: satu snapshot, satu nama. Snapshot
		// yang punya clone ditolak ZFS sendiri, dan itu memang yang diinginkan.
		if _, err := e.Run(ctx, "zfs", "destroy", snap); err != nil {
			return "", err
		}
		return "dihapus " + snap, nil

	case DSCreate:
		return e.createDataset(ctx, req)

	case DSDestroy:
		return e.destroyDataset(ctx, req.Target)
	case DirSize:
		return e.folderSize(ctx, req.Target, req.Name)
	case DirDestroy:
		return e.destroyFolder(ctx, req.Target, req.Name)
	case DirConvert:
		return e.startConvert(ctx, req.Target, req.Name)
	case DirConvertMany:
		return e.startConvertMany(ctx, req.Folders)

	case DSSet:
		ds, err := e.dataset(ctx, req.Target)
		if err != nil {
			return "", err
		}
		if err := ValidateProp(req.Prop, req.PropValue); err != nil {
			return "", err
		}
		if req.PropValue == "inherit" {
			if _, err := e.Run(ctx, "zfs", "inherit", req.Prop, ds); err != nil {
				return "", err
			}
			return req.Prop + " " + ds + " kembali mewarisi induknya", nil
		}
		if _, err := e.Run(ctx, "zfs", "set", req.Prop+"="+req.PropValue, ds); err != nil {
			return "", err
		}
		return req.Prop + "=" + req.PropValue + " pada " + ds, nil

	case NotifyStatus:
		return e.notifyStatus()
	case NotifySet:
		return e.notifySet(req.Props)
	case NotifyTest:
		return e.notifyTest(ctx)
	case SettingsSet:
		// compose_dirs hanya lewat stack.adopt, yang memeriksa Docker dulu.
		if _, ok := req.Props["compose_dirs"]; ok {
			return "", fmt.Errorf("compose_dirs diubah lewat Stack → kelola dari sini")
		}
		if _, ok := req.Props["stack_datasets"]; ok {
			return "", fmt.Errorf("stack_datasets diubah lewat Stack → Akar stack")
		}
		return e.settingsSet(req.Props)

	case CleanStatus:
		return e.cleanStatus(ctx)
	case AptClean:
		return e.aptJob(ctx, "apt-get clean", "apt-get", "clean")
	case AptAutoremove:
		return e.aptJob(ctx, "apt-get autoremove --purge", "apt-get", "-y", "autoremove", "--purge")
	case AptPurge:
		return e.aptPurgeResidual(ctx)
	case JournalVacuum:
		return e.journalVacuum(ctx, req.Value)

	case RebootSchedule:
		return e.rebootSchedule(ctx, req.Value)
	case RebootCancel:
		return e.rebootCancel(ctx)

	case ZFSInstall:
		if busy := e.aptBusy(ctx, JobPrefix+"zfs-install"); busy != "" {
			return "", fmt.Errorf("%s — tunggu sampai selesai", busy)
		}
		return e.startJob(ctx, "zfs-install")

	case SysStatus:
		return e.sysStatus(ctx)
	case SysIdentity:
		return e.sysIdentity(ctx, req)
	case SysNet:
		return e.sysNet(ctx, req)
	case SysSSH:
		return e.sysSSH(ctx, req)
	case SysFirewall:
		return e.sysFirewall(ctx, req)
	case SysKeyAdd, SysKeyDel:
		return e.sysKey(ctx, req, req.Action == SysKeyAdd)
	case SysKeep:
		return e.sysKeep(ctx)
	case SysBase:
		return e.sysBase(ctx)
	case SysSwap:
		return e.sysSwap(ctx, req)
	case SysLocale:
		return e.sysLocale(ctx, req)
	case SysRevertNow:
		return e.sysRevertNow(ctx)

	case DockerStatus:
		return e.dockerStatus(ctx)
	case DockerInstall:
		return e.dockerInstall(ctx, req)
	case StackList:
		return e.stackList(ctx)
	case StackPorts:
		return e.stackPorts(ctx)
	case StackGet:
		return e.stackGet(ctx, req.Target)
	case StackEnv:
		return e.stackEnv(ctx, req.Target)
	case StackSave:
		return e.stackSave(ctx, req)
	case StackOp:
		return e.stackOp(ctx, req.Target, req.Name)
	case StackLogs:
		return e.stackLogs(ctx, req.Target, req.Value)
	case DockerLogs:
		return e.dockerLogs(ctx)
	case StackAdopt:
		return e.stackAdopt(ctx, req.Target, req.Name == "on")
	case StackImagePlan:
		p, _, err := e.stackImagePlan(ctx, req.Target, req.Props)
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(p)
		return string(b), nil
	case StackImageUpdate:
		return e.stackImageUpdate(ctx, req.Target, req.Props)
	case StackImageRollback:
		return e.stackImageRollback(ctx, req.Target)
	case StackRootSet:
		return e.stackRootSet(ctx, req.Target, req.Name == "on")

	case AptStatus:
		return e.aptStatus(ctx)
	case AptSearch:
		return e.aptSearch(ctx, req.Name)
	case AptPlan:
		p, err := e.aptPlan(ctx, req.Target, req.Packages)
		if err != nil {
			return "", err
		}
		b, _ := json.Marshal(p)
		return string(b), nil
	case AptRun:
		return e.aptRun(ctx, req)
	case AptInfo:
		return e.aptInfo(ctx, req.Packages)
	case JobStatus:
		return e.jobStatus(ctx, req.Target)
	case DiskWipe:
		return e.wipeDisk(ctx, req.Target)
	case PoolCreate:
		return e.createPool(ctx, req)
	case PoolImportList:
		ps, err := e.importable(ctx)
		if err != nil {
			return "", err
		}
		if ps == nil {
			ps = []ImportablePool{}
		}
		b, _ := json.Marshal(ps)
		return string(b), nil
	case PoolImport:
		return e.importPool(ctx, req.Target)
	case PoolByID:
		return e.poolByID(ctx, req.Target)
	case PoolExport, PoolDestroy:
		p, err := e.pool(ctx, req.Target)
		if err != nil {
			return "", err
		}
		verb, done := "export", "diekspor — disk-nya aman dicabut atau dipindah ke mesin lain"
		if req.Action == PoolDestroy {
			verb, done = "destroy", "dihancurkan"
		}
		if _, err := e.host(ctx, "zpool-"+verb, "zpool", verb, p); err != nil {
			return "", fmt.Errorf("pool masih dipakai? tidak ada yang berubah: %w", err)
		}
		return "pool " + p + " " + done, nil
	case ZvolCreate:
		return e.createZvol(ctx, req)
	case ZvolResize:
		return e.resizeZvol(ctx, req)
	case ZvolDestroy:
		return e.destroyZvol(ctx, req.Target)
	case BackupGet:
		return e.backupGet(ctx)
	case BackupSave:
		return e.backupSave(ctx, req.Backup)
	case BackupAdd:
		return e.backupAdd(ctx, req.Backup)
	case BackupDBEnv:
		return e.backupDBEnv(ctx, req.Backup)
	case BackupTimerSet:
		return e.backupTimer(ctx, req.Value == 1)
	case BackupJobStart:
		return e.backupJob(ctx, req.Target)
	case SanoidRun:
		// Lewat unit-nya, bukan memanggil sanoid langsung: unit itulah yang
		// dijalankan timer, dengan config dan lingkungan yang sama. Kalau
		// dashboard menjalankan sanoid dengan cara lain, hasil "berhasil" di
		// sini tidak membuktikan apa pun tentang jadwal yang sesungguhnya.
		return e.Run(ctx, "systemctl", "start", "--no-block", "sanoid.service")
	}
	return "", fmt.Errorf("aksi tidak dikenal: %q", req.Action)
}

// pool mengembalikan nama pool HANYA kalau persis ada di `zpool list`.
func (e *Executor) pool(ctx context.Context, want string) (string, error) {
	out, err := e.Run(ctx, "zpool", "list", "-H", "-o", "name")
	if err != nil {
		return "", err
	}
	for _, name := range strings.Fields(out) {
		if name == want {
			return name, nil
		}
	}
	return "", fmt.Errorf("pool %q tidak ada di zpool list", want)
}

// dataset mengembalikan nama filesystem/volume HANYA kalau persis ada.
func (e *Executor) dataset(ctx context.Context, want string) (string, error) {
	out, err := e.Run(ctx, "zfs", "list", "-H", "-o", "name", "-t", "filesystem,volume")
	if err != nil {
		return "", err
	}
	if contains(strings.Fields(out), want) {
		return want, nil
	}
	return "", fmt.Errorf("dataset %q tidak ada di zfs list", want)
}

func (e *Executor) snapshot(ctx context.Context, want string) (string, error) {
	if !strings.Contains(want, "@") {
		return "", fmt.Errorf("%q bukan nama snapshot", want)
	}
	out, err := e.Run(ctx, "zfs", "list", "-H", "-o", "name", "-t", "snapshot")
	if err != nil {
		return "", err
	}
	if contains(strings.Fields(out), want) {
		return want, nil
	}
	return "", fmt.Errorf("snapshot %q tidak ada di zfs list", want)
}

// createDataset membuat anak dataset TANPA me-mount-nya (-u), lalu me-mount
// lewat systemd-run.
//
// 🔴 Helper berjalan di mount namespace-nya sendiri (ProtectSystem=strict
// membuatnya). `zfs create` biasa akan me-mount dataset baru HANYA di dalam
// namespace itu — di host ia terlihat tidak ter-mount, lalu hilang begitu
// helper keluar. systemd-run menjalankan `zfs mount` sebagai unit sementara
// di namespace host, tempat mount itu memang harus berada.
func (e *Executor) createDataset(ctx context.Context, req Request) (string, error) {
	parent, err := e.dataset(ctx, req.Target)
	if err != nil {
		return "", err
	}
	if err := ValidName(req.Name); err != nil {
		return "", err
	}
	child := parent + "/" + req.Name
	if _, err := e.dataset(ctx, child); err == nil {
		return "", fmt.Errorf("dataset %q sudah ada", child)
	}

	args := []string{"create", "-u"}
	keys := make([]string, 0, len(req.Props))
	for k := range req.Props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := req.Props[k]
		if v == "" || v == "inherit" {
			continue // dataset baru sudah mewarisi dengan sendirinya
		}
		if err := ValidateProp(k, v); err != nil {
			return "", err
		}
		args = append(args, "-o", k+"="+v)
	}
	if _, err := e.Run(ctx, "zfs", append(args, child)...); err != nil {
		return "", err
	}

	msg := "dibuat " + child
	if _, err := e.Run(ctx, "systemd-run", "--wait", "--collect", "--quiet",
		"--unit=issboard-mount-"+strconv.FormatInt(e.Now().UnixNano(), 36),
		"zfs", "mount", child); err != nil {
		// Datasetnya SUDAH ada; gagal mount bukan alasan untuk mengaku gagal
		// total — orang perlu tahu dua fakta itu terpisah.
		msg += "; ⚠ belum ter-mount: " + err.Error()
	} else {
		msg += " dan ter-mount"
	}
	return msg, nil
}

// destroyDataset menghapus SATU dataset beserta snapshot-nya.
//
// Pagar yang diperiksa helper sendiri (tidak mempercayai issboard):
//   - nama persis ada di `zfs list` (daftar-putih, seperti aksi lain);
//   - bukan akar pool — itu urusan `zpool destroy`, bukan dashboard;
//   - tidak punya dataset anak. Tanpa ini `-r` akan menghapus seluruh cabang
//     diam-diam; orang harus menghapus anaknya satu per satu, dengan sadar.
//   - `-r` (bukan `-R`): hanya snapshot milik dataset ini. Snapshot yang punya
//     clone di tempat lain membuat ZFS menolak, dan itu memang diinginkan.
//
// Dijalankan lewat systemd-run, sama seperti mount di createDataset: helper
// punya namespace mount sendiri, dan unmount di sana tidak melepas mount di
// host. Urutannya unmount dulu — kalau dataset sedang dipakai, gagal di
// langkah itu dan belum ada yang hilang — baru destroy.
func (e *Executor) destroyDataset(ctx context.Context, target string) (string, error) {
	ds, err := e.dataset(ctx, target)
	if err != nil {
		return "", err
	}
	if !strings.Contains(ds, "/") {
		return "", fmt.Errorf("%q adalah akar pool — tidak bisa dihapus dari dashboard", ds)
	}
	out, err := e.Run(ctx, "zfs", "list", "-H", "-o", "name", "-r", "-t", "filesystem,volume", ds)
	if err != nil {
		return "", err
	}
	if kids := len(strings.Fields(out)) - 1; kids > 0 {
		return "", fmt.Errorf("%s punya %d dataset anak — hapus anaknya dulu", ds, kids)
	}
	host := func(args ...string) error {
		_, err := e.Run(ctx, "systemd-run", append([]string{"--pipe", "--wait", "--collect", "--quiet",
			"--unit=issboard-zfs-" + args[0] + "-" + strconv.FormatInt(e.Now().UnixNano(), 36), "zfs"}, args...)...)
		return err
	}
	mounted, _ := e.Run(ctx, "zfs", "get", "-H", "-o", "value", "mounted", ds)
	if strings.TrimSpace(mounted) == "yes" {
		if err := host("unmount", ds); err != nil {
			return "", fmt.Errorf("tidak bisa dilepas (masih dipakai?) — tidak ada yang dihapus: %w", err)
		}
	}
	if err := host("destroy", "-r", ds); err != nil {
		// Sudah terlepas tapi gagal dihapus: pasang lagi supaya keadaannya
		// tidak setengah jalan.
		if strings.TrimSpace(mounted) == "yes" {
			_ = host("mount", ds)
		}
		return "", fmt.Errorf("gagal menghapus %s: %w", ds, err)
	}
	return "dihapus " + ds + " beserta snapshot-nya", nil
}

// device mengembalikan argumen smartctl untuk perangkat yang persis ada di
// `smartctl --scan`, TERMASUK `-d tipe` dari hasil scan itu sendiri.
//
// Argumen yang dikembalikan seluruhnya berasal dari keluaran scan, bukan dari
// permintaan: teks permintaan hanya dipakai untuk mencari barisnya.
func (e *Executor) device(ctx context.Context, want string) ([]string, error) {
	out, err := e.Run(ctx, "smartctl", "--scan")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(out, "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) > 0 && f[0] == want {
			return append(f[1:], f[0]), nil
		}
	}
	return nil, fmt.Errorf("perangkat %q tidak ada di smartctl --scan", want)
}

func (e *Executor) setARC(v int64, persist bool) (string, error) {
	stats, err := e.ReadFile("/proc/spl/kstat/zfs/arcstats")
	if err != nil {
		return "", fmt.Errorf("ZFS tidak termuat: %w", err)
	}
	_, _, cmin := parseArcstats(string(stats))
	mem, err := e.ReadFile("/proc/meminfo")
	if err != nil {
		return "", err
	}
	var total int64
	for _, line := range strings.Split(string(mem), "\n") {
		if s, ok := strings.CutPrefix(line, "MemTotal:"); ok {
			kb, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(s), " kB"), 10, 64)
			total = kb * 1024
		}
	}
	if err := ValidateARC(v, total, cmin); err != nil {
		return "", err
	}

	own := filepath.Join(e.PersistDir, filepath.Base(ARCPersistFile))

	// Konflik diperiksa SEBELUM apa pun diubah. modprobe membaca berkas
	// menurut abjad dan nilai terakhir menang, jadi zfs_arc_max di berkas
	// lain bisa diam-diam mengalahkan milik kita setelah reboot. Menulis
	// berkas yang kalah lalu melapor "tersimpan" adalah kebohongan.
	if persist {
		var lain []string
		for _, p := range ReadPersistedARC(e.PersistDir) {
			if filepath.Base(p.File) != filepath.Base(own) {
				lain = append(lain, p.File)
			}
		}
		if len(lain) > 0 {
			return "", fmt.Errorf("zfs_arc_max sudah diatur di %s — hapus atau samakan di sana dulu; "+
				"issboard tidak menyunting berkas milik orang lain", strings.Join(lain, ", "))
		}
	}

	if err := e.WriteFile(ARCParam, []byte(strconv.FormatInt(v, 10)+"\n"), 0o644); err != nil {
		return "", fmt.Errorf("tulis %s: %w", ARCParam, err)
	}

	var msg []string
	// Baca ulang c_max: satu-satunya bukti bahwa ZFS menerima nilainya.
	if b, err := e.ReadFile("/proc/spl/kstat/zfs/arcstats"); err == nil {
		_, cmax, _ := parseArcstats(string(b))
		msg = append(msg, "c_max sekarang "+human(cmax))
		if v != 0 && cmax != v {
			msg = append(msg, "⚠ ZFS tidak memakai nilai yang diminta ("+human(v)+")")
		}
	}

	if persist {
		if v == 0 {
			if err := e.Remove(own); err != nil && !os.IsNotExist(err) {
				return strings.Join(msg, "; "), fmt.Errorf("hapus %s: %w", own, err)
			}
			msg = append(msg, "pengaturan permanen dihapus ("+own+")")
		} else {
			body := "# Ditulis issboard-helper. Hapus berkas ini untuk kembali ke bawaan ZFS.\n" +
				"options zfs zfs_arc_max=" + strconv.FormatInt(v, 10) + "\n"
			if err := e.WriteFile(own, []byte(body), 0o644); err != nil {
				return strings.Join(msg, "; "), fmt.Errorf("tulis %s: %w", own, err)
			}
			msg = append(msg, "disimpan di "+own)
		}
	}
	return strings.Join(msg, "; "), nil
}

// writeAtomic menulis lewat berkas sementara lalu rename, kecuali untuk /sys:
// berkas parameter modul bukan berkas biasa dan harus ditulis langsung.
//
// Mode dipasang SEBELUM isinya ditulis: berkas kredensial yang sempat 0644
// walau sepersekian detik adalah berkas kredensial yang bocor.
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	if strings.HasPrefix(path, "/sys/") {
		return os.WriteFile(path, data, perm)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".issboard-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
