// Package ops adalah jalur aksi yang butuh root: scrub, SMART self-test, dan
// batas ARC.
//
// 🔴 issboard sendiri TIDAK PERNAH jadi root dan tidak memakai sudo.
// issboard.service berjalan dengan NoNewPrivileges=yes, yang membuat sudo
// mustahil — dan itu disengaja. Aksi root dikerjakan issboard-helper: proses
// kecil milik root yang dinyalakan systemd per koneksi lewat socket unix
// (issboard-helper.socket, Accept=yes), mengerjakan SATU permintaan, lalu
// keluar. Sama seperti issboard: tidak ada yang menyala saat tidak dipakai.
//
// Helper tidak mempercayai issboard. Setiap target — nama pool, perangkat
// disk — dicocokkan lagi dengan daftar yang diambil helper sendiri dari
// sistem, persis (design.md §8: daftar-putih, bukan regex). issboard yang
// dibobol hanya bisa meminta aksi yang memang ada di daftar di bawah ini,
// terhadap target yang memang ada.
package ops

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"
)

// Aksi yang dikenal helper. Tidak ada aksi "jalankan perintah ini": daftar ini
// adalah seluruh kemampuan root yang bisa dijangkau dari dashboard.
const (
	ScrubStart   = "scrub.start"
	ScrubStop    = "scrub.stop"
	ScrubPause   = "scrub.pause"
	SmartShort   = "smart.short"
	SmartLong    = "smart.long"
	SmartAbort   = "smart.abort"
	SmartRefresh = "smart.refresh"
	DirsRefresh  = "dirs.refresh"
	AuthTOTP     = "auth.totp"
	ARCSet       = "arc.set"

	SnapCreate  = "snap.create"
	SnapDestroy = "snap.destroy"
	DSCreate    = "ds.create"
	DSSet       = "ds.set"
	DSDestroy   = "ds.destroy"
	// Folder biasa di dalam dataset: ukur (du) dan hapus (rm -rf).
	DirSize    = "dir.size"
	DirDestroy = "dir.destroy"
	SanoidRun  = "sanoid.run"

	// Fase 10B: ZFS dari nol. Kelas S/C — lewat mutateS (kata sandi diketik
	// ulang) di issboard, dan dicocokkan ulang di sini.
	ZFSInstall     = "zfs.install"
	JobStatus      = "job.status"
	DiskWipe       = "disk.wipe"
	PoolCreate     = "pool.create"
	PoolExport     = "pool.export"
	PoolImportList = "pool.importable"
	PoolImport     = "pool.import"
	PoolByID       = "pool.byid"
	PoolDestroy    = "pool.destroy"
	ZvolCreate     = "zvol.create"
	ZvolResize     = "zvol.resize"
	ZvolDestroy    = "zvol.destroy"
	// Backup database (kunci R2/B2 → /etc/issboard/backup.env, db.env, timer, job).
	BackupGet      = "backup.get"
	BackupSave     = "backup.save"
	BackupAdd      = "backup.add"
	BackupDBEnv    = "backup.dbenv"
	BackupTimerSet = "backup.timer"
	BackupJobStart = "backup.job"

	NotifyStatus = "notify.status"
	NotifySet    = "notify.set"
	NotifyTest   = "notify.test"
	SettingsSet  = "settings.set"
)

type Request struct {
	Action string `json:"action"`
	// Target: nama pool atau perangkat disk, tergantung aksinya.
	Target string `json:"target,omitempty"`
	// Value: batas ARC dalam byte untuk arc.set. 0 = kembali ke bawaan ZFS.
	Value int64 `json:"value,omitempty"`
	// Persist: arc.set juga menulis /etc/modprobe.d supaya selamat reboot.
	Persist bool `json:"persist,omitempty"`
	// Name: tag snapshot (snap.create) atau nama anak dataset (ds.create).
	// Ini satu-satunya teks BARU yang bisa masuk dari luar — nama yang belum
	// ada tidak bisa dicocokkan dengan daftar, jadi ia diperiksa dengan
	// himpunan karakter yang sempit (ValidName/ValidTag) dan selalu jadi satu
	// argumen utuh di belakang nama yang sudah lolos daftar-putih.
	Name string `json:"name,omitempty"`
	// Recursive: snap.create ikut membuat snapshot anak-anaknya (-r).
	Recursive bool `json:"recursive,omitempty"`
	// Prop/PropValue: ds.set. Props: ds.create. Semuanya lewat ValidateProp.
	Prop      string            `json:"prop,omitempty"`
	PropValue string            `json:"prop_value,omitempty"`
	Props     map[string]string `json:"props,omitempty"`
	// Devices + Layout: pool.create — nama by-id disk dan bentuk vdev
	// (mirror, raidz1, raidz2, stripe). Dicocokkan dengan /dev/disk/by-id
	// dan status disk yang dibaca helper sendiri.
	Devices []string `json:"devices,omitempty"`
	Layout  string   `json:"layout,omitempty"`
	// Sparse + BlockSize: zvol.create.
	Sparse    bool   `json:"sparse,omitempty"`
	BlockSize string `json:"block_size,omitempty"`
	// Packages: apt.plan / apt.run (pasang, hapus). Lewat ValidatePkgs, lalu
	// dicocokkan dengan apt-cache policy / dpkg-query.
	Packages []string `json:"packages,omitempty"`
	// Compose + Env: stack.save — isi compose.yaml dan .env. Env memuat
	// rahasia: SENGAJA tidak ikut dicatat di log audit helper.
	Compose string `json:"compose,omitempty"`
	Env     string `json:"env,omitempty"`
	// KeepEnv: stack.save memakai .env yang sudah ada (halaman tidak
	// membukanya) — bukan menghapusnya.
	KeepEnv bool `json:"keep_env,omitempty"`
	// Subs: stack.save — folder data di dalam stack ("library",
	// "postgres:16K"). Di pool: dataset anak (recordsize bila disebut); di
	// /srv/stacks: folder biasa. Lewat ParseStackSub. Fase 12B (app katalog).
	Subs []string `json:"subs,omitempty"`
	// Folders: dir.convert-many — "dataset/nama" tiap folder (nama folder
	// tanpa garis miring, jadi yang terakhir pemisahnya). Paling banyak
	// ConvertMax; tiap butir diperiksa convertCheck.
	Folders []string `json:"folders,omitempty"`
	// Secret: auth.totp — rahasia TOTP (base32). SENGAJA tidak ikut dicatat
	// di log audit helper.
	Secret string `json:"secret,omitempty"`
	// Ports: sys.firewall — "tcp:443", lewat ParseFwPort.
	Ports []string `json:"ports,omitempty"`
	// Backup: backup.save / backup.dbenv. Memuat rahasia — SENGAJA tidak
	// ikut dicatat di log audit helper.
	Backup *BackupConfig `json:"backup,omitempty"`
	// Actor hanya untuk log audit helper. Helper tidak memakainya untuk
	// memutuskan apa pun — yang membatasi siapa boleh bicara dengannya adalah
	// izin socket-nya (root:issboard 0660).
	Actor string `json:"actor,omitempty"`
}

type Response struct {
	OK     bool   `json:"ok"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ErrUnavailable: socket helper tidak ada — belum dipasang, atau unit
// socket-nya tidak aktif. Dibedakan supaya UI bisa bilang "helper belum
// terpasang" alih-alih error koneksi yang membingungkan.
var ErrUnavailable = errors.New("issboard-helper tidak terjangkau")

// Call mengirim satu permintaan ke helper dan menunggu jawabannya.
//
// Batas waktunya longgar karena `smartctl -t` pada disk yang tidur harus
// menunggu disk itu berputar dulu.
func Call(ctx context.Context, socket string, req Request) (Response, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	var d net.Dialer
	c, err := d.DialContext(ctx, "unix", socket)
	if err != nil {
		return Response{}, fmt.Errorf("%w (%s): %v", ErrUnavailable, socket, err)
	}
	defer c.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}

	b, err := json.Marshal(req)
	if err != nil {
		return Response{}, err
	}
	if _, err := c.Write(append(b, '\n')); err != nil {
		return Response{}, fmt.Errorf("kirim ke helper: %w", err)
	}

	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		return Response{}, fmt.Errorf("jawaban helper: %w", err)
	}
	var resp Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return Response{}, fmt.Errorf("jawaban helper tidak terbaca: %w", err)
	}
	return resp, nil
}
