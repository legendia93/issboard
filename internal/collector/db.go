package collector

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Database & backup semua container Postgres (fase 9C).
//
// Sama dengan SMART: issboard TIDAK menjalankan apa pun di container dan
// tidak memegang password DB. Datanya ditulis issboard-db.timer (root, tiap
// menit) ke cache JSON; di sini hanya dibaca. Lihat libexec/issboard-db-collect.

type NameCount struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

type DBSize struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// PGContainer adalah satu container Postgres yang ditemukan lewat Docker.
// Kolom angka nol bila container mati atau kueri gagal (Error terisi).
type PGContainer struct {
	Name    string `json:"name"`
	Image   string `json:"image"`
	Project string `json:"project"`
	State   string `json:"state"`
	Running bool   `json:"running"`
	Error   string `json:"error,omitempty"`

	Version        string      `json:"version,omitempty"`
	VersionNum     int         `json:"version_num,omitempty"`
	MaxConnections int         `json:"max_connections,omitempty"`
	Reserved       int         `json:"reserved,omitempty"`
	Connections    int         `json:"connections"`
	ByDB           []NameCount `json:"by_db,omitempty"`
	ByRole         []NameCount `json:"by_role,omitempty"`
	Databases      []DBSize    `json:"databases,omitempty"`
	LongestQueryS  int         `json:"longest_query_s"`
	LongestIdleTxS int         `json:"longest_idle_tx_s"`
}

// Major adalah versi mayor (15, 18); 0 bila tidak diketahui.
func (c PGContainer) Major() int { return c.VersionNum / 10000 }

// TotalBytes menjumlah ukuran semua database di container.
func (c PGContainer) TotalBytes() int64 {
	var n int64
	for _, d := range c.Databases {
		n += d.Bytes
	}
	return n
}

// UsablePct adalah persen slot koneksi biasa yang terpakai (slot superuser
// cadangan tidak dihitung: app tidak bisa memakainya).
func (c PGContainer) UsablePct() int {
	usable := c.MaxConnections - c.Reserved
	if usable <= 0 {
		return 0
	}
	return c.Connections * 100 / usable
}

// Bentuk status.json yang ditulis skrip backup host (backup-alat.py). Hanya
// kolom yang dipakai issboard yang didefinisikan; sisanya diabaikan.
type BackupStack struct {
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	Databases int    `json:"databases"`
	Bytes     int64  `json:"bytes"`
	Rows      int64  `json:"rows"`
	Message   string `json:"message"`
}

type BackupTarget struct {
	Name      string `json:"name"`
	State     string `json:"state"` // ok | fail | skip | …
	Snapshot  string `json:"snapshot"`
	RepoBytes *int64 `json:"repoBytes"`
	Message   string `json:"message"`
}

type BackupRun struct {
	Date       string         `json:"date"`
	StartedAt  time.Time      `json:"startedAt"`
	FinishedAt time.Time      `json:"finishedAt"`
	OK         bool           `json:"ok"`
	Stacks     []BackupStack  `json:"stacks"`
	Targets    []BackupTarget `json:"targets"`
	Info       []string       `json:"info"`
}

type BackupDay struct {
	Date        string            `json:"date"`
	OK          bool              `json:"ok"`
	FinishedAt  time.Time         `json:"finishedAt"`
	StacksOK    int               `json:"stacksOk"`
	StacksTotal int               `json:"stacksTotal"`
	Bytes       int64             `json:"bytes"`
	Targets     map[string]string `json:"targets"`
}

type BackupRepo struct {
	Name       string `json:"name"`
	Bytes      *int64 `json:"bytes"`
	QuotaBytes int64  `json:"quotaBytes"`
	LimitPct   int    `json:"limitPct,omitempty"` // 0 = status lama → 75
}

type RestoreItem struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type RestoreTest struct {
	At       time.Time     `json:"at"`
	Source   string        `json:"source"`
	Snapshot string        `json:"snapshot"`
	OK       bool          `json:"ok"`
	Items    []RestoreItem `json:"items"`
}

type BackupStatus struct {
	UpdatedAt   time.Time    `json:"updatedAt"`
	LastRun     *BackupRun   `json:"lastRun"`
	History     []BackupDay  `json:"history"`
	Repos       []BackupRepo `json:"repos"`
	RestoreTest *RestoreTest `json:"restoreTest"`
}

type PGStack struct {
	Name      string `json:"name"`
	Container string `json:"container"`
}

type BackupInfo struct {
	// Off: host ini tidak mengatur ISSBOARD_BACKUP_STATUS (/etc/issboard/db.env).
	// Pemeriksaan backup mati seluruhnya — diam, bukan merah. Nilai nolnya
	// (false) berarti "diatur", supaya cache lama tetap dibaca seperti dulu.
	Off    bool          `json:"off,omitempty"`
	Source string        `json:"source"`
	Error  string        `json:"error,omitempty"`
	Status *BackupStatus `json:"status"`
	// PGStacks: daftar stack Postgres yang dibackup (PG_STACKS di
	// backup-lib.sh). nil = daftar tidak terbaca (LibError), BUKAN "kosong":
	// tanpa daftar, aturan "container tanpa backup" diam.
	PGStacks []PGStack `json:"pg_stacks"`
	LibError string    `json:"lib_error,omitempty"`
}

type DBReport struct {
	WrittenAt  time.Time     `json:"written_at"`
	Stale      bool          `json:"stale"`
	Present    bool          `json:"present"`
	Error      string        `json:"error,omitempty"`
	Containers []PGContainer `json:"containers"`
	Backup     BackupInfo    `json:"backup"`
}

// dbStaleAfter: timer menulis tiap menit; lima menit tanpa tulisan baru
// berarti timernya mati, dan angka koneksi di layar sudah tidak berarti.
const dbStaleAfter = 5 * time.Minute

// ReadDBCache membaca cache yang ditulis issboard-db.timer. Berkas tidak ada
// = fitur belum dipasang: Present=false dan aturan DB/backup diam, supaya
// host tanpa Postgres tidak dihujani temuan.
func ReadDBCache(path string) (DBReport, error) {
	var r DBReport
	if path == "" {
		return r, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return r, nil
		}
		return r, fmt.Errorf("cache DB %s: %w", path, err)
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return DBReport{Present: true, Stale: true}, fmt.Errorf("cache DB %s rusak: %w", path, err)
	}
	r.Present = true
	r.Stale = time.Since(r.WrittenAt) > dbStaleAfter
	return r, nil
}
