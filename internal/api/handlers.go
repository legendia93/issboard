// Package api melayani JSON untuk dashboard.
//
// Bagian baca (GET) terbuka seperti sejak v1. Endpoint bermutasi ada di
// manage.go, dan SEMUANYA lewat s.mutate — sesi, CSRF, audit — lebih dulu.
package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/legendia93/issboard/internal/auth"
	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/config"
	"github.com/legendia93/issboard/internal/health"
	"github.com/legendia93/issboard/internal/history"
	"github.com/legendia93/issboard/internal/version"
)

type Server struct {
	// cfgp, bukan cfg biasa: halaman kelola bisa mengubah pengaturan, dan
	// saringan pool atau snapshot_exempt harus berlaku di permintaan
	// berikutnya — bukan baru setelah proses kebetulan idle-exit.
	cfgp  atomic.Pointer[config.Config]
	cache *collector.Cache
	// Reload memuat ulang config dari berkas (dipasang main). nil = tidak bisa.
	Reload func() (config.Config, error)
	// Touch dipanggil tiap request supaya pengatur idle tahu ada yang melihat.
	Touch func()

	limiter *auth.Limiter
	apps    appsCache
	// demoCreds: di mode demo, login dengan demo/demo dan aksinya pura-pura.
	// Rahasianya acak per proses — sesi demo tidak berarti apa-apa di luar.
	demoCreds auth.Credentials
	// demoAptAt: waktu "job apt" demo terakhir (ms) — supaya bilah progres
	// bisa dilihat di mode demo tanpa menyentuh apa pun.
	demoAptAt atomic.Int64
}

func New(cfg config.Config, cache *collector.Cache, touch func()) *Server {
	if touch == nil {
		touch = func() {}
	}
	s := &Server{cache: cache, Touch: touch, limiter: auth.NewLimiter()}
	s.cfgp.Store(&cfg)
	if cfg.Demo {
		// Iterasi kecil: kata sandinya memang tertulis di sini.
		h, _ := auth.HashPasswordIter("demo", 1000)
		s.demoCreds = auth.Credentials{User: "demo", Hash: h, Secret: auth.NewSecret()}
	}
	return s
}

func (s *Server) conf() config.Config { return *s.cfgp.Load() }

// reload dipanggil sesudah pengaturan berubah. Gagal memuat ulang tidak
// menjatuhkan apa pun: config lama tetap dipakai, dan errornya dilaporkan.
func (s *Server) reload() error {
	if s.Reload == nil {
		return nil
	}
	c, err := s.Reload()
	if err != nil {
		return err
	}
	s.cfgp.Store(&c)
	s.cache.Invalidate()
	return nil
}

func (s *Server) Routes(static http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	mux.HandleFunc("GET /api/v1/status", s.handleStatus)
	mux.HandleFunc("GET /api/v1/history", s.handleHistory)
	mux.HandleFunc("GET /api/v1/manage", s.handleManage)
	mux.HandleFunc("GET /api/v1/dataset", s.handleDataset)
	mux.HandleFunc("GET /api/v1/apps", s.handleApps)

	mux.HandleFunc("GET /api/v1/session", s.handleSession)
	mux.HandleFunc("POST /api/v1/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/logout", s.handleLogout)
	mux.HandleFunc("POST /api/v1/sudo", s.handleSudo)

	// 🔴 POST, bukan GET: GET yang mengubah keadaan akan dijalankan oleh
	// prefetch browser dan crawler. Semua lewat s.mutate.
	mux.HandleFunc("POST /api/v1/containers/{name}/{action}", s.mutate("container", s.actContainer))
	mux.HandleFunc("POST /api/v1/pools/{name}/scrub/{op}", s.mutate("scrub", s.actScrub))
	mux.HandleFunc("POST /api/v1/smart/{op}", s.mutate("smart", s.actSmart))
	mux.HandleFunc("POST /api/v1/arc", s.mutate("arc", s.actARC))
	mux.HandleFunc("POST /api/v1/snapshots", s.mutate("snapshot.create", s.actSnapCreate))
	mux.HandleFunc("POST /api/v1/snapshots/destroy", s.mutate("snapshot.destroy", s.actSnapDestroy))
	mux.HandleFunc("GET /api/v1/snapshots/rollback-plan", s.authed(s.handleRollbackPlan))
	mux.HandleFunc("POST /api/v1/snapshots/rollback", s.mutateS("snapshot.rollback", s.actSnapRollback))
	mux.HandleFunc("POST /api/v1/datasets", s.mutate("dataset.create", s.actDSCreate))
	mux.HandleFunc("POST /api/v1/datasets/props", s.mutate("dataset.set", s.actDSSet))
	mux.HandleFunc("POST /api/v1/datasets/destroy", s.mutate("dataset.destroy", s.actDSDestroy))
	mux.HandleFunc("GET /api/v1/dataset/folder-size", s.authed(s.handleFolderSize))
	mux.HandleFunc("GET /api/v1/folders", s.authed(s.handleFolders))
	mux.HandleFunc("POST /api/v1/folders/destroy", s.mutate("folder.destroy", s.actFolderDestroy))
	mux.HandleFunc("POST /api/v1/folders/destroy-old", s.mutateS("folder.destroy-old", s.actFolderDestroyOld))
	mux.HandleFunc("POST /api/v1/folders/convert", s.mutateS("folder.convert", s.actFolderConvert))
	mux.HandleFunc("POST /api/v1/folders/convert-many", s.mutateS("folder.convert-many", s.actFolderConvertMany))
	mux.HandleFunc("GET /api/v1/cleaner", s.authed(s.handleCleaner))
	mux.HandleFunc("GET /api/v1/docker/images", s.authed(s.handleImages))
	mux.HandleFunc("POST /api/v1/cleaner/host/{op}", s.mutate("clean.host", s.actCleanHost))
	mux.HandleFunc("POST /api/v1/cleaner/images", s.mutate("clean.images", s.actCleanImages))
	mux.HandleFunc("POST /api/v1/cleaner/volume", s.mutate("clean.volume", s.actCleanVolume))
	mux.HandleFunc("POST /api/v1/cleaner/prune/{what}", s.mutate("clean.prune", s.actCleanPrune))
	mux.HandleFunc("GET /api/v1/reboot", s.authed(s.handleReboot))
	mux.HandleFunc("GET /api/v1/disks", s.authed(s.handleDisks))
	// Fase 10B: ZFS dari nol. mutateS = kata sandi diketik ulang (kelas S/C).
	mux.HandleFunc("GET /api/v1/zfs/job", s.authed(s.handleJob))
	mux.HandleFunc("POST /api/v1/zfs/install", s.mutateS("zfs.install", s.actZFSInstall))
	mux.HandleFunc("POST /api/v1/disks/wipe", s.mutateS("disk.wipe", s.actDiskWipe))
	mux.HandleFunc("POST /api/v1/pools/create", s.mutateS("pool.create", s.actPoolCreate))
	mux.HandleFunc("GET /api/v1/pools/importable", s.authed(s.handleImportable))
	mux.HandleFunc("POST /api/v1/pools/{name}/{op}", s.mutateS("pool.op", s.actPoolOp))
	mux.HandleFunc("GET /api/v1/zvols", s.authed(s.handleZvols))
	mux.HandleFunc("POST /api/v1/zvols/destroy", s.mutateS("zvol.destroy", s.actZvolDestroy))
	mux.HandleFunc("POST /api/v1/zvols/{op}", s.mutate("zvol", s.actZvol))
	mux.HandleFunc("GET /api/v1/containers/stats", s.authed(s.handleContainerStats))
	// Backup database: kunci R2/B2 → helper; GET tanpa rahasia.
	mux.HandleFunc("GET /api/v1/jobs", s.authed(s.handleJob))
	mux.HandleFunc("GET /api/v1/backup", s.authed(s.handleBackup))
	mux.HandleFunc("POST /api/v1/backup/save", s.mutateS("backup.save", s.actBackupSave))
	mux.HandleFunc("POST /api/v1/backup/dbenv", s.mutateS("backup.dbenv", s.actBackupDBEnv))
	mux.HandleFunc("POST /api/v1/backup/timer", s.mutate("backup.timer", s.actBackupTimer))
	mux.HandleFunc("POST /api/v1/backup/init", s.mutateS("backup.init", s.actBackupJob("backup-init")))
	mux.HandleFunc("POST /api/v1/backup/run", s.mutate("backup.run", s.actBackupJob("backup-run")))
	mux.HandleFunc("POST /api/v1/backup/uji", s.mutate("backup.uji", s.actBackupJob("backup-uji")))
	mux.HandleFunc("POST /api/v1/reboot/schedule", s.mutate("reboot.schedule", s.actRebootSchedule))
	mux.HandleFunc("POST /api/v1/reboot/cancel", s.mutate("reboot.cancel", s.actRebootCancel))
	mux.HandleFunc("POST /api/v1/sanoid/run", s.mutate("sanoid.run", s.actSanoid))

	// Fase 10D: jaringan & dasar host. IP/SSH/firewall = kelas S + checkpoint.
	mux.HandleFunc("GET /api/v1/system", s.authed(s.handleSystem))
	mux.HandleFunc("GET /api/v1/system/checkpoint", s.authed(s.handleCheckpoint))
	mux.HandleFunc("POST /api/v1/system/identity", s.mutate("sys.identity", s.actSysIdentity))
	mux.HandleFunc("POST /api/v1/system/net", s.mutateS("sys.net", s.actSysNet))
	mux.HandleFunc("POST /api/v1/system/ssh", s.mutateS("sys.ssh", s.actSysSSH))
	mux.HandleFunc("POST /api/v1/system/ssh/keys", s.mutateS("sys.key.add", s.actSysKey(true)))
	mux.HandleFunc("POST /api/v1/system/ssh/keys/remove", s.mutateS("sys.key.del", s.actSysKey(false)))
	mux.HandleFunc("POST /api/v1/system/firewall", s.mutateS("sys.firewall", s.actSysFirewall))
	mux.HandleFunc("POST /api/v1/system/users", s.mutateS("sys.user.add", s.actSysUserAdd))
	mux.HandleFunc("POST /api/v1/system/users/sudo", s.mutateS("sys.sudo", s.actSysSudo))
	mux.HandleFunc("POST /api/v1/system/keep", s.mutate("sys.keep", s.actSysKeep))
	mux.HandleFunc("POST /api/v1/system/revert", s.mutate("sys.revert", s.actSysRevert))
	mux.HandleFunc("GET /api/v1/system/base", s.authed(s.handleSystemBase))
	mux.HandleFunc("POST /api/v1/system/swap", s.mutate("sys.swap", s.actSysSwap))
	mux.HandleFunc("POST /api/v1/system/locale", s.mutate("sys.locale", s.actSysLocale))
	mux.HandleFunc("GET /api/v1/dirs", s.authed(s.handleDirs))
	mux.HandleFunc("GET /api/v1/security", s.authed(s.handleSecurity))
	mux.HandleFunc("GET /api/v1/security/totp/new", s.authed(s.handleTOTPNew))
	mux.HandleFunc("POST /api/v1/security/totp/enable", s.mutateS("auth.totp.on", s.actTOTPEnable))
	mux.HandleFunc("POST /api/v1/security/totp/disable", s.mutateS("auth.totp.off", s.actTOTPDisable))
	mux.HandleFunc("POST /api/v1/dirs/refresh", s.mutate("dirs.refresh", s.actDirsRefresh))

	// Fase 10C: Docker & stack. up/pull/hapus/simpan/baca .env = kelas S.
	mux.HandleFunc("GET /api/v1/docker", s.authed(s.handleDocker))
	mux.HandleFunc("POST /api/v1/docker/install", s.mutateS("docker.install", s.actDockerInstall))
	mux.HandleFunc("POST /api/v1/docker/logs", s.mutateS("docker.logs", s.actDockerLogs))
	mux.HandleFunc("GET /api/v1/stacks", s.authed(s.handleStacks))
	mux.HandleFunc("POST /api/v1/stacks", s.mutateS("stack.save", s.actStackSave))
	mux.HandleFunc("POST /api/v1/stacks/adopt", s.mutateS("stack.adopt", s.actStackAdopt))
	mux.HandleFunc("POST /api/v1/stacks/roots", s.mutateS("stack.root", s.actStackRoot))
	mux.HandleFunc("GET /api/v1/stacks/{name}", s.authed(s.handleStack))
	mux.HandleFunc("GET /api/v1/stacks/{name}/logs", s.authed(s.handleStackLogs))
	mux.HandleFunc("POST /api/v1/stacks/{name}/env", s.mutateS("stack.env", s.actStackEnv))
	mux.HandleFunc("POST /api/v1/stacks/{name}/{op}", s.stackOpRoute())

	// Fase 10A: APT. Update = A, pembaruan otomatis = B, sisanya kelas S.
	mux.HandleFunc("GET /api/v1/apt", s.authed(s.handleApt))
	mux.HandleFunc("GET /api/v1/apt/search", s.authed(s.handleAptSearch))
	mux.HandleFunc("GET /api/v1/apt/plan", s.authed(s.handleAptPlan))
	mux.HandleFunc("GET /api/v1/catalog", s.authed(s.handleCatalog))
	mux.HandleFunc("GET /api/v1/catalog/logo/{id}", s.authed(s.handleCatalogLogo))
	mux.HandleFunc("POST /api/v1/catalog/apps/install", s.mutateS("app.install", s.actAppInstall))
	mux.HandleFunc("POST /api/v1/catalog/apps/update", s.mutateS("app.update", s.actAppUpdate))
	mux.HandleFunc("GET /api/v1/catalog/apps/manual", s.authed(s.handleManualPlan))
	// 12C: app → backup bawaan (menulis backup.env sebagai root = kelas S).
	mux.HandleFunc("GET /api/v1/catalog/apps/backup", s.authed(s.handleAppBackupPlan))
	mux.HandleFunc("POST /api/v1/catalog/apps/backup", s.mutateS("app.backup", s.actAppBackup))
	mux.HandleFunc("POST /api/v1/catalog/apps/manual-update", s.mutateS("app.manual-update", s.actManualUpdate))
	mux.HandleFunc("POST /api/v1/catalog/apps/manual-rollback", s.mutateS("app.manual-rollback", s.actManualRollback))
	mux.HandleFunc("POST /api/v1/apt/update", s.mutate("apt.update", s.actAptUpdate))
	mux.HandleFunc("POST /api/v1/apt/run", s.mutateS("apt.run", s.actAptRun))
	mux.HandleFunc("POST /api/v1/apt/component", s.mutateS("apt.component", s.actAptComponent))
	mux.HandleFunc("POST /api/v1/apt/repo", s.mutateS("apt.repo", s.actAptRepo))
	mux.HandleFunc("POST /api/v1/apt/unattended", s.mutate("apt.unattended", s.actAptUnattended))

	mux.HandleFunc("GET /api/v1/settings", s.authed(s.handleSettings))
	mux.HandleFunc("POST /api/v1/settings/notify", s.mutate("settings.notify", s.actNotifySet))
	mux.HandleFunc("POST /api/v1/settings/notify/test", s.mutate("settings.notify.test", s.actNotifyTest))
	mux.HandleFunc("POST /api/v1/settings/app", s.mutate("settings.app", s.actSettingsSet))
	mux.Handle("/", static)
	return s.middleware(mux)
}

func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Touch()
		// Dashboard read-only yang di-embed: tidak ada aset pihak ketiga.
		// frame-ancestors: lewat tunnel (9E) halaman ini ada di internet, dan
		// halaman kelola yang dibingkai situs lain bisa dipakai untuk
		// clickjacking tombol aksi. Master app dibuka lewat tautan, bukan
		// iframe (keputusan 2), jadi tidak ada yang perlu membingkainya.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// 🔴 Cache ditentukan di sini, bukan diserahkan ke bawaan CDN.
		//
		// Di belakang Cloudflare, .css dan .js di-cache di edge menurut
		// ekstensinya. Setelah upgrade, HTML baru tersaji bersama style.css
		// LAMA — halaman kelola tampil tanpa gaya sama sekali, dan hanya lewat
		// domain itu; lewat tailnet semuanya benar. Aset ter-embed tidak punya
		// waktu ubah, jadi tidak ada validator yang bisa dipakai: no-cache
		// memaksa diambil ulang, dan ukurannya cuma puluhan KB.
		//
		// API tidak boleh disimpan di mana pun: /session membawa token CSRF,
		// /status memuat peta host.
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "time": time.Now()})
}

// statusResponse menyematkan Snapshot apa adanya lalu menambahkan vonis.
//
// Vonisnya dihitung di sini, bukan di JavaScript, supaya issboard-agent
// (fase 2) memakai aturan yang persis sama untuk mengirim notifikasi. Aturan
// yang disalin ke dua bahasa akan berbeda pelan-pelan, dan yang gagal duluan
// justru jalur alert — satu-satunya yang bekerja saat halaman tidak dibuka.
type statusResponse struct {
	collector.Snapshot
	Verdict  health.Verdict   `json:"verdict"`
	Findings []health.Finding `json:"findings"`
	Demo     bool             `json:"demo,omitempty"`
	// Versi issboard yang menjawab, untuk header halaman. Tidak lebih
	// rahasia dari versi kernel dan daftar paket yang sudah ada di sini.
	Issboard version.Info `json:"issboard"`
}

// collect: snapshot dari cache (sama dengan /status).
func (s *Server) collect(r *http.Request) collector.Snapshot {
	return s.cache.Collect(r.Context(), collector.Options{
		SmartCache:     s.conf().SmartCache,
		DBCache:        s.conf().DBCache,
		DockerSocket:   s.conf().DockerSocket,
		Pools:          s.conf().Pools,
		SnapPolicyFile: s.conf().SnapPolicyFile,
		SnapExempt:     s.conf().SnapExempt,
		NoZFS:          s.conf().UseZFS == "off",
		NoDocker:       s.conf().UseDocker == "off",
	})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	// ?fresh=1 (hanya untuk yang sudah masuk): halaman memintanya sesudah
	// sebuah job selesai — cache dibuang saat job DIMULAI, jadi tanpa ini
	// hasilnya (mis. dataset baru) baru terlihat setelah TTL habis.
	if r.URL.Query().Get("fresh") == "1" {
		if _, _, ok := s.session(r); ok {
			s.cache.Invalidate()
		}
	}
	var snap collector.Snapshot
	if s.conf().Demo {
		snap = collector.DemoSnapshot()
	} else {
		snap = s.collect(r)
	}

	fs := health.Evaluate(snap)
	writeJSON(w, http.StatusOK, statusResponse{
		Snapshot: snap,
		Verdict:  health.Summarize(fs),
		Findings: fs,
		Demo:     s.conf().Demo,
		Issboard: version.Get(),
	})
}

// historyResponse menyertakan catatan, bukan cuma titik-titiknya.
//
// Grafik kosong punya dua arti yang sangat berbeda — "mesin ini baru dipasang"
// dan "timer agent-nya mati" — dan tanpa catatan ini keduanya terlihat sama:
// halaman yang tenang. Itu persis bentuk kebutaan yang dihindari di seluruh
// proyek ini (design.md §5).
type historyResponse struct {
	history.File
	Note string `json:"note,omitempty"`
}

// handleHistory MEMBACA berkas yang ditulis issboard-agent. Ia tidak
// mengumpulkan apa pun dan tidak pernah menulis: persis pola cache SMART.
//
// Kalau agent-nya mati, satu-satunya tempat hal itu bisa ketahuan adalah di
// sini. Agent tidak bisa mengabari bahwa dirinya sendiri berhenti jalan.
func (s *Server) handleHistory(w http.ResponseWriter, _ *http.Request) {
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, historyResponse{File: history.DemoFile()})
		return
	}

	h, err := history.Load(s.conf().HistoryFile)
	resp := historyResponse{File: h}
	switch {
	case err != nil:
		resp.Note = "riwayat tidak terbaca: " + err.Error()
	case h.WrittenAt.IsZero():
		resp.Note = "belum ada riwayat — apakah issboard-agent.timer sudah aktif?"
	case time.Since(h.WrittenAt) > 5*time.Minute:
		// Agent menulis tiap menit. Lebih dari lima menit berarti timernya
		// mati, dan itu temuan tersendiri — bukan sekadar grafik yang pendek.
		resp.Note = "riwayat berhenti " + h.WrittenAt.Format("15:04") +
			" — periksa issboard-agent.timer"
	}
	writeJSON(w, http.StatusOK, resp)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
