package health

import (
	"strings"
	"testing"
	"time"

	"github.com/legendia93/issboard/internal/collector"
)

func i64(n int64) *int64 { return &n }

// dbSehat: dua container, keduanya dibackup, backup semalam berhasil.
func dbSehat(now time.Time) collector.DBReport {
	return collector.DBReport{
		Present:   true,
		WrittenAt: now.Add(-30 * time.Second),
		Containers: []collector.PGContainer{
			{Name: "app-db", State: "running", Running: true, VersionNum: 180004, MaxConnections: 150, Reserved: 3, Connections: 10},
			{Name: "foto-db", State: "running", Running: true, VersionNum: 180002, MaxConnections: 100, Reserved: 3, Connections: 1},
		},
		Backup: collector.BackupInfo{
			PGStacks: []collector.PGStack{{Name: "app", Container: "app-db"}, {Name: "foto", Container: "foto-db"}},
			Status: &collector.BackupStatus{
				LastRun: &collector.BackupRun{
					Date: "2026-12-11", OK: true, FinishedAt: now.Add(-9 * time.Hour),
					Targets: []collector.BackupTarget{{Name: "R2", State: "ok"}, {Name: "B2", State: "ok"}},
				},
				Repos:       []collector.BackupRepo{{Name: "R2", Bytes: i64(2e8), QuotaBytes: 1e10}},
				RestoreTest: &collector.RestoreTest{At: now.Add(-10 * 24 * time.Hour), OK: true, Source: "B2"},
			},
		},
	}
}

func TestDBSehatSunyi(t *testing.T) {
	now := time.Now()
	if fs := evalDB(dbSehat(now), now); len(fs) != 0 {
		t.Fatalf("host sehat tidak boleh punya temuan, dapat %+v", fs)
	}
	// Cache tidak ada = fitur belum dipasang: diam, bukan merah.
	if fs := evalDB(collector.DBReport{}, now); len(fs) != 0 {
		t.Fatalf("tanpa cache harus diam, dapat %+v", fs)
	}
}

func TestDBContainerTanpaBackupDanDaftarBasi(t *testing.T) {
	now := time.Now()
	r := dbSehat(now)
	r.Containers = append(r.Containers, collector.PGContainer{Name: "baru-db", State: "running", Running: true})
	r.Backup.PGStacks = append(r.Backup.PGStacks, collector.PGStack{Name: "lama", Container: "lama-db"})
	fs := evalDB(r, now)
	if f := punyaKunci(fs, "backup.missing.baru-db"); f == nil || f.Level != Crit || f.Subject != "baru-db" {
		t.Fatalf("container di luar PG_STACKS harus merah, dapat %+v", fs)
	}
	if f := punyaKunci(fs, "backup.orphan.lama"); f == nil || f.Level != Warn {
		t.Fatalf("PG_STACKS yang menunjuk container hilang harus kuning, dapat %+v", fs)
	}

	// Daftar backup tidak terbaca: cakupan tidak bisa dibuktikan → diam, plus satu temuan kuning.
	r.Backup.PGStacks, r.Backup.LibError = nil, "backup-lib.sh: No such file"
	fs = evalDB(r, now)
	if punyaKunci(fs, "backup.missing.baru-db") != nil || punyaKunci(fs, "backup.list") == nil {
		t.Fatalf("tanpa daftar backup: hanya backup.list, dapat %+v", fs)
	}
}

func TestDBKoneksiDanMati(t *testing.T) {
	now := time.Now()
	r := dbSehat(now)
	r.Containers[0].Connections = 105 // 105/147 = 71 %
	r.Containers[1].Running, r.Containers[1].State = false, "exited"
	fs := evalDB(r, now)
	if f := punyaKunci(fs, "db.conn.app-db"); f == nil || f.Level != Warn {
		t.Fatalf("71%% slot = kuning, dapat %+v", fs)
	}
	if f := punyaKunci(fs, "db.down.foto-db"); f == nil || f.Level != Crit {
		t.Fatalf("container mati = merah, dapat %+v", fs)
	}
	r.Containers[0].Connections = 140
	if f := punyaKunci(evalDB(r, now), "db.conn.app-db"); f == nil || f.Level != Crit {
		t.Fatal("95% slot harus merah")
	}
	r.Containers[0].Connections, r.Containers[0].LongestIdleTxS = 1, 900
	if f := punyaKunci(evalDB(r, now), "db.idletx.app-db"); f == nil {
		t.Fatal("transaksi idle 15 menit harus jadi temuan")
	}
}

func TestBackupBasiGagalDanUjiPulih(t *testing.T) {
	now := time.Now()
	r := dbSehat(now)
	r.Backup.Status.LastRun.FinishedAt = now.Add(-27 * time.Hour)
	r.Backup.Status.LastRun.OK = false
	r.Backup.Status.LastRun.Stacks = []collector.BackupStack{{Name: "app", OK: true}, {Name: "foto", OK: false, Message: "dump gagal"}}
	r.Backup.Status.LastRun.Targets[1].State = "fail"
	r.Backup.Status.RestoreTest.At = now.Add(-45 * 24 * time.Hour)
	fs := evalDB(r, now)
	for _, k := range []string{"backup.stale", "backup.failed", "backup.target.B2"} {
		if f := punyaKunci(fs, k); f == nil || f.Level != Crit {
			t.Fatalf("%s harus merah, dapat %+v", k, fs)
		}
	}
	if f := punyaKunci(fs, "backup.failed"); f.Detail != "malam 2026-12-11: foto dump gagal" {
		t.Fatalf("rincian gagal: %q", f.Detail)
	}
	if f := punyaKunci(fs, "backup.restore"); f == nil || f.Level != Warn {
		t.Fatalf("uji pulih 45 hari = kuning, dapat %+v", fs)
	}
	if punyaKunci(fs, "backup.target.R2") != nil {
		t.Fatal("R2 ok tidak boleh jadi temuan")
	}

	r.Backup.Status, r.Backup.Error = nil, "status.json: Permission denied"
	if f := punyaKunci(evalDB(r, now), "backup.status"); f == nil || f.Level != Crit {
		t.Fatal("status backup tak terbaca harus merah")
	}
}

// Host yang tidak mengatur lokasi status backup: aturan backup diam
// seluruhnya. Dulu skrip menebak jalur milik satu host, dan setiap host lain
// mendapat "Status backup tidak terbaca" berlevel kritis di menit pertama.
func TestBackupTidakDiaturDiam(t *testing.T) {
	now := time.Now()
	r := dbSehat(now)
	r.Backup = collector.BackupInfo{Off: true}
	r.Containers = append(r.Containers, collector.PGContainer{Name: "baru-db", State: "running", Running: true, MaxConnections: 100, Reserved: 3})
	for _, f := range evalDB(r, now) {
		if strings.HasPrefix(f.Key, "backup.") {
			t.Fatalf("backup tidak diatur tidak boleh menghasilkan temuan, dapat %+v", f)
		}
	}
}
