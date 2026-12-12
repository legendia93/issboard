package collector

import (
	"math"
	"runtime"
	"time"
)

// DemoSnapshot mengembalikan data palsu yang tidak menyentuh sistem sama sekali.
//
// Ada dua alasan, dan yang kedua yang membuatnya dikerjakan sejak awal:
//
//  1. Tampilan kondisi sakit — disk memburuk, pool hampir penuh, container Up
//     tanpa network — mustahil digarap kalau harus menunggu hal itu benar-benar
//     terjadi di mesin nyata. Tanpa ini, aturan "sehat pastel, bermasalah pekat"
//     tidak bisa dilihat hasilnya.
//
//  2. Dashboard ini menampilkan hostname, alamat IP, nama pool, dan nama app.
//     Mode demo membuat screenshot dan rekaman layar aman dibagikan — persis
//     hal yang .gitignore repo ini susah payah jaga.
//
// Semua nama di bawah sengaja generik. Jangan pernah menaruh nama mesin nyata
// di sini: berkas ini publik.
func ptr[T any](v T) *T { return &v }

func DemoSnapshot() Snapshot {
	now := time.Now()

	// Sedikit gerakan supaya angkanya tidak terlihat beku, tapi tetap
	// deterministik terhadap waktu — bukan acak, supaya screenshot bisa diulang.
	wobble := func(base, amp float64, periodSec float64) float64 {
		return base + amp*math.Sin(float64(now.Unix())/periodSec)
	}

	const gib = int64(1) << 30
	const kib = int64(1) << 10

	return Snapshot{
		Components:  Components{ZFS: CompOn, Docker: CompOn},
		CollectedAt: now,
		System: System{
			Distro:    "Demo Linux 13 (contoh)",
			Kernel:    "6.12.0-demo-amd64",
			Arch:      "amd64",
			CPUModel:  "Demo CPU 8-Core @ 3.4GHz",
			CPUCores:  8,
			CPUTempC:  round2(wobble(48, 3, 120)),
			GoVersion: runtime.Version(),
		},
		Host: Host{
			CPUPercent:    round2(wobble(18, 9, 110)),
			Hostname:      "demo-host",
			Uptime:        int64(37*24*time.Hour/time.Second) + now.Unix()%3600,
			Load1:         round2(wobble(0.42, 0.18, 90)),
			Load5:         round2(wobble(0.55, 0.12, 240)),
			Load15:        0.61,
			MemTotalBytes: 32 * gib,
			MemAvailBytes: int64(wobble(11.5, 0.9, 150) * float64(gib)),
			SwapTotal:     8 * gib,
			SwapFree:      8 * gib,
			ARCSizeBytes:  int64(wobble(9.8, 0.4, 300) * float64(gib)),
			ARCMaxBytes:   16 * gib,
			ARCHitRatio:   round2(wobble(97.4, 1.2, 200)),
		},
		Pools: []Pool{
			{
				// Sehat sepenuhnya: mirror, baru di-scrub, masih longgar.
				Name: "pool-cepat", Health: "ONLINE",
				SizeBytes: 1800 * gib, AllocBytes: 640 * gib, FreeBytes: 1160 * gib,
				Fragmentation: 8,
				ScanLine:      "scrub repaired 0B in 01:42:10 with 0 errors on " + ctime(now.Add(-6*24*time.Hour)),
				Mirrored:      true,
				Devices:       []string{"ata-DEMO-DISK-A", "ata-DEMO-DISK-B"},
			},
			{
				// Dua masalah sekaligus: stripe (tanpa redundansi) dan hampir
				// penuh. Justru kombinasi seperti inilah yang perlu terlihat.
				Name: "pool-arsip", Health: "ONLINE",
				SizeBytes: 18500 * gib, AllocBytes: 17100 * gib, FreeBytes: 1400 * gib,
				Fragmentation: 31,
				ScanLine:      "scrub repaired 0B in 09:12:44 with 0 errors on " + ctime(now.Add(-52*24*time.Hour)),
				Mirrored:      false,
				Devices:       []string{"sdc", "sdd"},
			},
			{
				// Belum pernah di-scrub, dan sudah mencatat error checksum.
				Name: "pool-uji", Health: "DEGRADED",
				SizeBytes: 500 * gib, AllocBytes: 120 * gib, FreeBytes: 380 * gib,
				Fragmentation: 3,
				ScanLine:      "none requested",
				Mirrored:      true,
				Devices:       []string{"ata-DEMO-DISK-E", "ata-DEMO-DISK-F"},
				CksumErr:      4,
			},
		},
		// 🔴 Data demo hanya sebaik imajinasi penulisnya — pelajaran yang
		// sudah dibayar sekali di proyek ini: versi pertama menulis disk
		// `standby: true` bersama `passed: true`, karena yang mengarangnya
		// tahu disknya sehat, dan cacatnya baru muncul di mesin sungguhan.
		//
		// Karena itu daftar di bawah sengaja memuat KELIMA jalur aturan
		// snapshot sekaligus, termasuk dua yang tidak boleh jadi temuan:
		// dataset wadah yang kecil, dan dataset yang dikecualikan dengan
		// sadar. Aturan yang cuma diuji lawan keadaan sakit tidak pernah
		// ketahuan menyala untuk keadaan sehat.
		SnapPolicy: SnapPolicySet{Source: "/etc/sanoid/sanoid.conf", Present: true, Templates: []string{"prod", "arsip"}},
		Filesystems: []Filesystem{
			{Mount: "/", Device: "/dev/nvme0n1p2", Type: "ext4", Size: 234 << 30, Used: 61 << 30, Avail: 161 << 30, Inodes: 15_000_000, InodesUsed: 610_000},
			{Mount: "/boot/efi", Device: "/dev/nvme0n1p1", Type: "vfat", Size: 512 << 20, Used: 6 << 20, Avail: 506 << 20},
			{Mount: "/mnt/arsip-usb", Device: "/dev/sdf1", Type: "exfat", Size: 931 << 30, Used: 829 << 30, Avail: 102 << 30},
		},
		Datasets: []Dataset{
			// Wadah: `used` besar karena anak-anaknya, isinya sendiri nyaris
			// nol. Tidak tercakup, dan memang TIDAK boleh jadi temuan.
			{Name: "pool-cepat", UsedBytes: 306 * gib, UsedByDataset: 112 * kib,
				AvailBytes: 1160 * gib, Mountpoint: "/pool-cepat"},

			// Sehat: tercakup, autosnap menyala, snapshot terakhir 20 menit lalu.
			{Name: "pool-cepat/app", UsedBytes: 210 * gib, UsedByDataset: 209 * gib,
				AvailBytes: 1160 * gib, Mountpoint: "/srv/app", SnapshotCount: 148,
				LastSnapshot: ptr(now.Add(-20 * time.Minute)),
				SnapPolicy:   &SnapPolicy{Section: "pool-cepat", Template: "prod", Autosnap: true, Hourly: 48, Daily: 30, Monthly: 6}},
			// Cucu: supaya pohon dataset di halaman kelola punya tingkat ketiga.
			{Name: "pool-cepat/app/unggahan", UsedBytes: 1 * gib, UsedByDataset: 1 * gib,
				AvailBytes: 1160 * gib, Mountpoint: "/srv/app/unggahan", SnapshotCount: 148,
				LastSnapshot: ptr(now.Add(-20 * time.Minute)),
				SnapPolicy:   &SnapPolicy{Section: "pool-cepat", Template: "prod", Autosnap: true, Hourly: 48, Daily: 30, Monthly: 6}},

			// Terlambat: seharusnya tiap jam, terakhir 5 jam lalu.
			{Name: "pool-cepat/basis-data", UsedBytes: 96 * gib, UsedByDataset: 94 * gib,
				AvailBytes: 1160 * gib, Mountpoint: "/srv/db", SnapshotCount: 312,
				LastSnapshot: ptr(now.Add(-5 * time.Hour)),
				SnapPolicy:   &SnapPolicy{Section: "pool-cepat", Template: "prod", Autosnap: true, Hourly: 48, Daily: 30, Monthly: 6}},

			// Tidak tercakup apa pun, dan berisi data sungguhan. Inilah lubang
			// yang tidak diberitahukan alat mana pun: dataset baru tidak ikut
			// sendiri ke berkas kebijakan.
			{Name: "pool-cepat/media", UsedBytes: 84 * gib, UsedByDataset: 84 * gib,
				AvailBytes: 1160 * gib, Mountpoint: "/srv/media", SnapshotCount: 2,
				LastSnapshot: ptr(now.Add(-11 * 24 * time.Hour))},

			// Dikecualikan dengan sadar lewat config: rekaman yang memang tidak
			// perlu di-snapshot. Tanpa jalan mematikan satu temuan, orang
			// mematikan seluruh daftarnya.
			{Name: "pool-arsip/rekaman", UsedBytes: 16800 * gib, UsedByDataset: 16800 * gib,
				AvailBytes: 1400 * gib, Mountpoint: "/srv/rekaman", SnapshotCount: 0,
				SnapExempt: true},

			// Yang tertulis tidak sama dengan yang terjadi: berkasnya mengklaim
			// dataset ini di-snapshot harian, dan tidak ada satu pun snapshot.
			{Name: "pool-uji/coba", UsedBytes: 118 * gib, UsedByDataset: 118 * gib,
				AvailBytes: 380 * gib, Mountpoint: "/srv/coba", SnapshotCount: 0,
				SnapPolicy: &SnapPolicy{Section: "pool-uji", Template: "arsip", Autosnap: true, Daily: 14, Monthly: 12}},
		},
		Containers: []Container{
			{Name: "web", Project: "toko", Image: "demo/web:1.4.2", State: "running", Status: "Up 6 days",
				Health: "healthy", Networks: []string{"jaring-depan"},
				PublishedPorts: []string{"127.0.0.1:8080->8080/tcp"}},
			{Name: "basis-data", Project: "toko", Image: "demo/postgres:16", State: "running", Status: "Up 6 days",
				Networks: []string{"jaring-belakang"},
				// Port database terbuka ke seluruh jaringan — nyaris selalu
				// tidak disengaja, dan tidak pernah muncul sendiri di layar.
				PublishedPorts: []string{"*:5432->5432/tcp"}},
			{Name: "pekerja", Project: "toko", Image: "demo/worker:0.9", State: "running", Status: "Up 2 hours",
				// Jebakan mahal: statusnya Up, jadi semuanya terlihat normal.
				Networks: nil},
			{Name: "cache", Project: "toko", Image: "demo/redis:7", State: "running", Status: "Up 6 days",
				Health: "unhealthy", Networks: []string{"jaring-belakang"}},
			{Name: "pencadang", Project: "cadangan", Image: "demo/backup:2.1", State: "exited", Status: "Exited (1) 3 hours ago",
				Networks: []string{"jaring-belakang"}},
		},
		Smart: SmartReport{
			// Sengaja segar: supaya tampilan "cache basi" bisa diuji terpisah
			// dengan menyetel ini ke waktu lampau.
			WrittenAt: now.Add(-2 * time.Hour),
			Stale:     false,
			Disks: []SmartDisk{
				{Device: "/dev/sda", Model: "DEMO SSD 2TB", Serial: "DEMO-0001", Passed: true,
					Temperature: 34, PowerOnHrs: 14820, LastSelfTest: "Completed without error"},
				{Device: "/dev/sdb", Model: "DEMO SSD 2TB", Serial: "DEMO-0002", Passed: true,
					Temperature: 36, PowerOnHrs: 14818, LastSelfTest: "Completed without error"},
				// Disk tua di pool stripe: reallocated sudah banyak. Scrub bisa
				// memberi tahu, tapi tanpa redundansi tidak bisa memperbaiki.
				{Device: "/dev/sdc", Model: "DEMO HDD 10TB", Serial: "DEMO-0003", Passed: true,
					Temperature: 41, PowerOnHrs: 41230, Reallocated: 88,
					LastSelfTest: "Completed without error"},
				{Device: "/dev/sdd", Model: "DEMO HDD 10TB", Serial: "DEMO-0004", Passed: true,
					Temperature: 52, PowerOnHrs: 41190, Reallocated: 2, PendingSect: 8,
					LastSelfTest: "Completed: read failure"},
				// Disk yang sedang tidur: suhunya memang tidak terbaca, dan itu
				// bukan temuan — membangunkannya justru yang dihindari.
				{Device: "/dev/sde", Model: "DEMO HDD 4TB", Serial: "DEMO-0005", Passed: true,
					Standby: true, PowerOnHrs: 9110},
			},
		},
		Errors: []string{"mode demo aktif — seluruh data di halaman ini palsu"},
		// Database & backup (9C): satu container hampir penuh, satu tanpa
		// backup, satu entri daftar backup yang container-nya sudah hilang,
		// satu container versi mayor tertinggal.
		DB: demoDB(now),
	}
}

// ctime meniru format tanggal yang dipakai `zpool status` pada baris scan:,
// supaya parser scrub yang sesungguhnya ikut teruji di mode demo.
func ctime(t time.Time) string { return t.Format("Mon Jan _2 15:04:05 2006") }

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func demoDB(now time.Time) DBReport {
	const mib = int64(1) << 20
	i := func(n int64) *int64 { return &n }
	ok := func(name string, dbs int, b, rows int64) BackupStack {
		return BackupStack{Name: name, OK: true, Databases: dbs, Bytes: b, Rows: rows}
	}
	finished := time.Date(now.Year(), now.Month(), now.Day(), 1, 2, 0, 0, now.Location())
	if finished.After(now) {
		finished = finished.Add(-24 * time.Hour)
	}
	return DBReport{
		WrittenAt: now.Add(-20 * time.Second),
		Present:   true,
		Containers: []PGContainer{
			{Name: "app-db", Image: "postgres:18-alpine", Project: "app", State: "running", Running: true,
				Version: "18.4", VersionNum: 180004, MaxConnections: 150, Reserved: 3, Connections: 112,
				ByDB: []NameCount{{"app", 70}, {"tenant_a", 30}, {"tenant_b", 12}}, ByRole: []NameCount{{"app", 112}},
				Databases: []DBSize{{"app", 210 * mib}, {"tenant_a", 64 * mib}, {"tenant_b", 31 * mib}, {"postgres", 8 * mib}}},
			{Name: "billing-db", Image: "postgres:15-alpine", Project: "billing", State: "running", Running: true,
				Version: "15.20", VersionNum: 150020, MaxConnections: 150, Reserved: 3, Connections: 25,
				ByDB: []NameCount{{"billing", 25}}, ByRole: []NameCount{{"billing", 25}},
				Databases: []DBSize{{"billing", 52 * mib}, {"postgres", 8 * mib}}},
			{Name: "foto-db", Image: "example/postgres:18-vector", Project: "foto", State: "running", Running: true,
				Version: "18.2", VersionNum: 180002, MaxConnections: 100, Reserved: 3, Connections: 2,
				ByDB: []NameCount{{"foto", 2}}, ByRole: []NameCount{{"foto", 2}},
				Databases: []DBSize{{"foto", 240 * mib}, {"postgres", 8 * mib}}},
			{Name: "baru-db", Image: "postgres:18-alpine", Project: "baru", State: "running", Running: true,
				Version: "18.4", VersionNum: 180004, MaxConnections: 50, Reserved: 3,
				Databases: []DBSize{{"baru", 12 * mib}, {"postgres", 8 * mib}}},
		},
		Backup: BackupInfo{
			Source:   "/srv/backup/status.json",
			PGStacks: []PGStack{{"app", "app-db"}, {"billing", "billing-db"}, {"foto", "foto-db"}, {"lama", "lama-db"}},
			Status: &BackupStatus{
				UpdatedAt: finished,
				LastRun: &BackupRun{
					Date: finished.Format("2006-01-02"), StartedAt: finished.Add(-2 * time.Minute), FinishedAt: finished, OK: true,
					Stacks: []BackupStack{ok("app", 4, 90*mib, 120000), ok("billing", 1, 20*mib, 48000), ok("foto", 1, 50*mib, 290000),
						{Name: "berkas", OK: true, Bytes: 40 * mib, Message: "3400 file"}},
					Targets: []BackupTarget{{Name: "R2", State: "ok", Snapshot: "a1b2c3d4", RepoBytes: i(220 * mib)},
						{Name: "B2", State: "ok", Snapshot: "e5f6a7b8", RepoBytes: i(215 * mib)}},
				},
				History: []BackupDay{{Date: finished.Format("2006-01-02"), OK: true, FinishedAt: finished, StacksOK: 4, StacksTotal: 4,
					Bytes: 200 * mib, Targets: map[string]string{"R2": "ok", "B2": "ok"}}},
				Repos: []BackupRepo{{Name: "R2", Bytes: i(220 * mib), QuotaBytes: 10_000_000_000},
					{Name: "B2", Bytes: i(215 * mib), QuotaBytes: 10_000_000_000}},
				RestoreTest: &RestoreTest{At: now.Add(-10 * 24 * time.Hour), Source: "B2", Snapshot: "c0ffee12", OK: true,
					Items: []RestoreItem{{"app", true, "4 database · 120000 baris cocok"}, {"foto", true, "1 database · 290000 baris cocok"}}},
			},
		},
	}
}
