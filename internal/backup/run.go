package backup

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Bentuk riwayat & status.json — sama dengan skrip lama (dibaca collector).
type StackResult struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	DBs     int    `json:"databases"`
	Bytes   int64  `json:"bytes"`
	Rows    int64  `json:"rows"`
	Message string `json:"message"`
}

type TargetResult struct {
	Name      string  `json:"name"`
	State     string  `json:"state"` // ok | fail | off
	Snapshot  *string `json:"snapshot"`
	RepoBytes *int64  `json:"repoBytes"`
	// QuotaBytes: kuota yang diukur malam itu (GD tanpa GD_QUOTA_GB).
	QuotaBytes *int64  `json:"quotaBytes,omitempty"`
	Message    string  `json:"message"`
	Checked    *string `json:"checked"`
}

type RunResult struct {
	Date       string         `json:"date"`
	StartedAt  string         `json:"startedAt"`
	FinishedAt string         `json:"finishedAt"`
	OK         bool           `json:"ok"`
	Stacks     []StackResult  `json:"stacks"`
	Targets    []TargetResult `json:"targets"`
	Info       []string       `json:"info"`
}

type UjiItem struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type UjiResult struct {
	Date     string    `json:"date"`
	At       string    `json:"at"`
	Source   string    `json:"source"`
	Snapshot *string   `json:"snapshot"`
	OK       bool      `json:"ok"`
	Items    []UjiItem `json:"items"`
}

const (
	keepRuns    = 60
	historyDays = 14
)

type runner struct {
	cfg   Config
	rs    restic
	today string
	res   RunResult
	log   io.Writer
}

func newRunner(c Config) (*runner, func(), error) {
	if err := os.MkdirAll(c.WorkDir, 0o750); err != nil {
		return nil, nil, err
	}
	lf, err := openLog(c.LogFile())
	if err != nil {
		return nil, nil, err
	}
	r := &runner{cfg: c, rs: newRestic(c), today: time.Now().Format("2006-01-02"), log: io.MultiWriter(os.Stdout, lf)}
	return r, func() { lf.Close() }, nil
}

// openLog: backup.log di WORK_DIR, dipotong bila > 5 MB.
func openLog(p string) (*os.File, error) {
	if st, err := os.Stat(p); err == nil && st.Size() > 5<<20 {
		_ = os.Rename(p, p+".1")
	}
	return os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
}

func (r *runner) logf(f string, a ...any) {
	fmt.Fprintf(r.log, "[%s] %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(f, a...))
}

// lock: satu backup/uji pada satu waktu (berkas kunci sama dengan skrip lama).
func lock(p string, wait time.Duration) (func(), error) {
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o640)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
		}
		if time.Now().After(deadline) {
			f.Close()
			return nil, fmt.Errorf("backup lain masih berjalan")
		}
		time.Sleep(5 * time.Second)
	}
}

// Run: backup malam ini. Galat = ada yang gagal (status tetap ditulis).
func Run(c Config) error {
	unlock, err := lock(c.LockFile(), 0)
	if err != nil {
		return err
	}
	defer unlock()
	old := syscall.Umask(0o027) // dump berisi hash password: bukan untuk user lain
	defer syscall.Umask(old)
	r, done, err := newRunner(c)
	if err != nil {
		return err
	}
	defer done()
	start := time.Now()
	r.res = RunResult{Date: r.today, StartedAt: start.Format(time.RFC3339), Stacks: []StackResult{}, Targets: []TargetResult{}, Info: []string{}}
	fmt.Fprintf(r.log, "=== %s mulai (%s) ===\n", start.Format("2006-01-02 15:04:05"), r.rs.Kind())
	r.ping("/start", "")

	for _, d := range []string{c.Staging(), c.RunDir()} {
		_ = os.RemoveAll(d)
	}
	for _, d := range []string{c.BackupDir(), c.CacheDir(), c.Staging() + "/pg", c.Staging() + "/files", c.RunDir()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	_ = os.Chmod(c.Staging(), 0o700)

	for _, s := range c.Stacks {
		r.dumpPG(s)
	}
	for _, f := range c.Files {
		r.copySource(f)
	}
	if err := writeSums(c.Staging()); err != nil {
		r.logf("GAGAL files.sha256: %v", err)
	}
	if err := r.localArchive(); err != nil {
		r.logf("salinan lokal berkas gagal: %v", err)
	}
	r.cleanLocal()

	stagingOK := true
	for _, s := range r.res.Stacks {
		stagingOK = stagingOK && s.OK
	}
	if len(r.res.Stacks) == 0 {
		r.logf("tidak ada sumber backup — isi PG_STACKS atau FILES")
	}
	for _, t := range c.Targets {
		r.res.Targets = append(r.res.Targets, r.offsite(t))
	}

	ok := len(r.res.Stacks) > 0 && stagingOK
	for _, t := range r.res.Targets {
		ok = ok && t.State != "fail"
	}
	r.res.OK = ok
	r.res.FinishedAt = time.Now().Format(time.RFC3339)
	if err := r.saveRun(); err != nil {
		r.logf("GAGAL menulis status.json: %v", err)
	}
	if ok {
		fmt.Fprintln(r.log, "=== selesai, semua lolos ===")
		r.ping("", r.tail(40))
		_ = os.RemoveAll(c.Staging()) // sudah di semua tujuan
		return nil
	}
	fmt.Fprintln(r.log, "=== SELESAI DENGAN KEGAGALAN ===")
	r.ping("/fail", failText(r.res, c.Host))
	return fmt.Errorf("ada yang gagal — lihat %s", c.LogFile())
}

func failText(run RunResult, host string) string {
	l := []string{fmt.Sprintf("Backup %s %s GAGAL", host, run.Date)}
	for _, s := range run.Stacks {
		if !s.OK {
			l = append(l, "• "+s.Name+": "+s.Message)
		}
	}
	for _, t := range run.Targets {
		if t.State == "fail" {
			l = append(l, "• "+t.Name+": "+t.Message)
		}
	}
	return strings.Join(l, "\n")
}

// offsite: kirim staging ke satu tujuan + retensi (+ check 5% hari Minggu).
func (r *runner) offsite(t Target) TargetResult {
	res := TargetResult{Name: t.Name}
	if !t.Ready() {
		r.logf("%s belum disiapkan — dilewati", t.Name)
		res.State, res.Message = "off", "belum disiapkan"
		return res
	}
	fail := func(step string, err error) TargetResult {
		if t.Rclone != "" {
			err = driveErr(err)
		}
		r.logf("GAGAL %s %s: %v", t.Name, step, err)
		res.State, res.Message = "fail", step+": "+err.Error()
		res.RepoBytes = r.repoBytes(t)
		return res
	}
	_, _ = r.rs.run(t, "", "unlock") // hanya membuang lock basi
	out, err := r.rs.run(t, "", "backup", "--host", r.cfg.Host, "--tag", "malam", "--json", "--quiet", r.rs.forT(t).dataPath())
	if err != nil {
		return fail("backup", err)
	}
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var m struct {
			Type string `json:"message_type"`
			ID   string `json:"snapshot_id"`
		}
		if json.Unmarshal(sc.Bytes(), &m) == nil && m.Type == "summary" && m.ID != "" {
			id := m.ID
			if len(id) > 8 {
				id = id[:8]
			}
			res.Snapshot = &id
		}
	}
	if t.QuotaAuto {
		if q := r.driveQuota(t); q > 0 {
			t.QuotaByte = q
			res.QuotaBytes = &q
		}
	}
	note, err := r.retensi(t)
	if err != nil {
		return fail("retensi", err)
	}
	extra := ""
	if time.Now().Weekday() == time.Sunday {
		if _, err := r.rs.run(t, "", "check", "--read-data-subset=5%"); err != nil {
			f := "fail"
			res.Checked = &f
			return fail("check", err)
		}
		ok := "ok"
		res.Checked = &ok
		extra = ", check 5% ok"
	}
	res.RepoBytes = r.repoBytes(t)
	res.State = "ok"
	snap := ""
	if res.Snapshot != nil {
		snap = *res.Snapshot
	}
	var size int64
	if res.RepoBytes != nil {
		size = *res.RepoBytes
	}
	if note != "" {
		res.Message = note
	}
	r.logf("OK %s: snapshot %s, repo %s%s", t.Name, snap, decBytes(size), extra)
	return res
}

// driveQuota: ruang Drive untuk backup = total − (terpakai − repo ini).
// Gmail dan Foto ikut memakai kuota yang sama; yang mereka pakai bukan
// milik backup. 0 = tidak diketahui (kuota bawaan tetap dipakai).
func (r *runner) driveQuota(t Target) int64 {
	total, used, err := driveAbout(t)
	if err != nil || total <= 0 {
		if err != nil {
			r.logf("%s: kuota Drive tidak terbaca: %v", t.Name, err)
		}
		return 0
	}
	var repo int64
	if b := r.repoBytes(t); b != nil {
		repo = *b
	}
	q := total - used + repo
	r.logf("%s: Drive %s dari %s terpakai; ruang backup %s", t.Name, decBytes(used), decBytes(total), decBytes(q))
	return q
}

// retensiTangga: retensi biasa lalu makin ketat (harian, mingguan, bulanan).
// Anak tangga terakhir tetap menyimpan 3 harian: penjaga kuota tidak pernah
// menghapus semua cadangan.
var retensiTangga = [][3]int{{7, 4, 12}, {7, 4, 6}, {7, 4, 3}, {7, 4, 0}, {7, 2, 0}, {7, 0, 0}, {5, 0, 0}, {3, 0, 0}}

// retensi: forget + prune. Bila repo masih di atas batas kuota (LimitByte),
// retensi diperketat selangkah demi selangkah sampai di bawah batas.
// note ≠ "" bila diperketat atau batas tidak tercapai.
//
// --group-by host,tags: snapshot lewat Docker (/data) dan biner host
// (jalur staging) satu kelompok retensi, jadi pindah mode tidak
// meninggalkan snapshot lama yang tidak pernah di-prune.
func (r *runner) retensi(t Target) (string, error) {
	for i, k := range retensiTangga {
		if _, err := r.rs.run(t, "", "forget", "--host", r.cfg.Host, "--group-by", "host,tags",
			"--keep-daily", strconv.Itoa(k[0]), "--keep-weekly", strconv.Itoa(k[1]),
			"--keep-monthly", strconv.Itoa(k[2]), "--prune", "--quiet"); err != nil {
			return "", err
		}
		lim := t.LimitByte()
		if lim <= 0 {
			return "", nil
		}
		b := r.repoBytes(t)
		if b == nil || *b <= lim {
			if i == 0 {
				return "", nil
			}
			return fmt.Sprintf("kuota: retensi diperketat ke %d harian, %d mingguan, %d bulanan", k[0], k[1], k[2]), nil
		}
		r.logf("%s: repo %s di atas batas %s — retensi diperketat", t.Name, decBytes(*b), decBytes(lim))
	}
	return fmt.Sprintf("kuota: tetap di atas batas %d%% walau hanya 3 harian disimpan", t.LimitPct), nil
}

func (r *runner) repoBytes(t Target) *int64 {
	out, err := r.rs.run(t, "", "stats", "--mode", "raw-data", "--json")
	if err != nil {
		return nil
	}
	var s struct {
		Total int64 `json:"total_size"`
	}
	if json.Unmarshal([]byte(out), &s) != nil {
		return nil
	}
	return &s.Total
}

// localArchive: berkas-<tgl>.tar.gz = files + files.sha256 + manifest/meta
// (uji pulih lokal butuh semuanya; dump .sql.gz-nya terpisah).
func (r *runner) localArchive() error {
	st := r.cfg.Staging()
	var items []string
	for _, p := range []string{"files", "files.sha256"} {
		if _, err := os.Stat(filepath.Join(st, p)); err == nil {
			items = append(items, p)
		}
	}
	m, _ := filepath.Glob(filepath.Join(st, "pg", "*.manifest"))
	mt, _ := filepath.Glob(filepath.Join(st, "pg", "*.meta"))
	for _, p := range append(m, mt...) {
		rel, _ := filepath.Rel(st, p)
		items = append(items, rel)
	}
	dst := filepath.Join(r.cfg.BackupDir(), "berkas-"+r.today+".tar.gz")
	f, err := os.OpenFile(dst+".part", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(f)
	tw := tar.NewWriter(zw)
	for _, it := range items {
		err := filepath.WalkDir(filepath.Join(st, it), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			link := ""
			if fi.Mode()&fs.ModeSymlink != 0 {
				link, _ = os.Readlink(p)
			} else if !fi.IsDir() && !fi.Mode().IsRegular() {
				return nil
			}
			h, err := tar.FileInfoHeader(fi, link)
			if err != nil {
				return err
			}
			h.Name, _ = filepath.Rel(st, p)
			if fi.IsDir() {
				h.Name += "/"
			}
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			if fi.Mode().IsRegular() {
				in, err := os.Open(p)
				if err != nil {
					return err
				}
				_, err = io.Copy(tw, in)
				in.Close()
				return err
			}
			return nil
		})
		if err != nil {
			f.Close()
			return err
		}
	}
	if err := tw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(dst+".part", dst)
}

// cleanLocal: *.sql.gz & *.tar.gz > KeepDays, *.RUSAK > 30 hari.
func (r *runner) cleanLocal() {
	ents, _ := os.ReadDir(r.cfg.BackupDir())
	now := time.Now()
	for _, e := range ents {
		n := e.Name()
		days := 0
		switch {
		case strings.HasSuffix(n, ".RUSAK"):
			days = 30
		case strings.HasSuffix(n, ".sql.gz"), strings.HasSuffix(n, ".tar.gz"):
			days = r.cfg.KeepDays
		default:
			continue
		}
		if fi, err := e.Info(); err == nil && now.Sub(fi.ModTime()) > time.Duration(days)*24*time.Hour+time.Hour {
			_ = os.Remove(filepath.Join(r.cfg.BackupDir(), n))
		}
	}
}

func (r *runner) tail(n int) string {
	b, err := os.ReadFile(r.cfg.LogFile())
	if err != nil {
		return ""
	}
	ls := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, "\n")
}

// ping: healthchecks.io (dead man's switch). Gagal ping tidak menggagalkan backup.
func (r *runner) ping(suffix, body string) {
	if r.cfg.HCURL == "" {
		return
	}
	cl := &http.Client{Timeout: 15 * time.Second}
	for i := 0; i < 3; i++ {
		resp, err := cl.Post(r.cfg.HCURL+suffix, "text/plain", strings.NewReader(body))
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode < 300 {
				return
			}
		}
		time.Sleep(2 * time.Second)
	}
	r.logf("ping healthchecks gagal")
}

// ── riwayat & status.json ──

func loadRuns(p string) []RunResult {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []RunResult
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 4<<20)
	for sc.Scan() {
		var r RunResult
		if json.Unmarshal(sc.Bytes(), &r) == nil && r.Date != "" {
			out = append(out, r)
		}
	}
	return out
}

func writeAtomic(p string, b []byte, mode os.FileMode) error {
	if err := os.WriteFile(p+".part", b, mode); err != nil {
		return err
	}
	_ = os.Chmod(p+".part", mode)
	return os.Rename(p+".part", p)
}

// saveRun: malam ini ke riwayat (jalan ulang di hari sama menimpa), lalu status.json.
func (r *runner) saveRun() error {
	runs := []RunResult{}
	for _, x := range loadRuns(r.cfg.Riwayat()) {
		if x.Date != r.res.Date {
			runs = append(runs, x)
		}
	}
	runs = append(runs, r.res)
	if len(runs) > keepRuns {
		runs = runs[len(runs)-keepRuns:]
	}
	var b strings.Builder
	for _, x := range runs {
		j, _ := json.Marshal(x)
		b.Write(j)
		b.WriteByte('\n')
	}
	if err := writeAtomic(r.cfg.Riwayat(), []byte(b.String()), 0o640); err != nil {
		return err
	}
	return WriteStatus(r.cfg)
}

// WriteStatus: status.json dari riwayat + uji pulih terakhir. 0644 — tanpa rahasia.
func WriteStatus(c Config) error {
	runs := loadRuns(c.Riwayat())
	var uji *UjiResult
	if b, err := os.ReadFile(c.UjiFile()); err == nil {
		var u UjiResult
		if json.Unmarshal(b, &u) == nil {
			uji = &u
		}
	}
	type repoAt struct {
		bytes int64
		at    string
		quota int64
	}
	last := map[string]repoAt{}
	for _, x := range runs {
		for _, t := range x.Targets {
			if t.RepoBytes != nil {
				q := int64(0)
				if t.QuotaBytes != nil {
					q = *t.QuotaBytes
				}
				last[t.Name] = repoAt{*t.RepoBytes, x.FinishedAt, q}
			}
		}
	}
	type hist struct {
		Date        string            `json:"date"`
		OK          bool              `json:"ok"`
		StartedAt   string            `json:"startedAt"`
		FinishedAt  string            `json:"finishedAt"`
		StacksOK    int               `json:"stacksOk"`
		StacksTotal int               `json:"stacksTotal"`
		Bytes       int64             `json:"bytes"`
		Targets     map[string]string `json:"targets"`
		Info        []string          `json:"info"`
	}
	type repo struct {
		Name  string  `json:"name"`
		Bytes *int64  `json:"bytes"`
		At    *string `json:"at"`
		Quota int64   `json:"quotaBytes"`
		Limit int     `json:"limitPct"`
	}
	body := struct {
		Version     int        `json:"version"`
		UpdatedAt   string     `json:"updatedAt"`
		LastRun     *RunResult `json:"lastRun"`
		History     []hist     `json:"history"`
		Repos       []repo     `json:"repos"`
		RestoreTest *UjiResult `json:"restoreTest"`
	}{Version: 1, UpdatedAt: time.Now().Format(time.RFC3339), History: []hist{}, Repos: []repo{}, RestoreTest: uji}
	if len(runs) > 0 {
		body.LastRun = &runs[len(runs)-1]
	}
	for i := len(runs) - 1; i >= 0 && i >= len(runs)-historyDays; i-- {
		x := runs[i]
		h := hist{Date: x.Date, OK: x.OK, StartedAt: x.StartedAt, FinishedAt: x.FinishedAt,
			StacksTotal: len(x.Stacks), Targets: map[string]string{}, Info: x.Info}
		if h.Info == nil {
			h.Info = []string{}
		}
		for _, s := range x.Stacks {
			if s.OK {
				h.StacksOK++
			}
			h.Bytes += s.Bytes
		}
		for _, t := range x.Targets {
			h.Targets[t.Name] = t.State
		}
		body.History = append(body.History, h)
	}
	for _, t := range c.Targets {
		rp := repo{Name: t.Name, Quota: t.QuotaByte, Limit: t.LimitPct}
		if l, ok := last[t.Name]; ok {
			b, at := l.bytes, l.at
			rp.Bytes, rp.At = &b, &at
			if t.QuotaAuto && l.quota > 0 {
				rp.Quota = l.quota
			}
		}
		body.Repos = append(body.Repos, rp)
	}
	sort.SliceStable(body.Repos, func(i, j int) bool { return targetIdx(body.Repos[i].Name) < targetIdx(body.Repos[j].Name) })
	j, err := json.MarshalIndent(body, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.StatusFile), 0o755); err != nil {
		return err
	}
	return writeAtomic(c.StatusFile, j, 0o644)
}

// decBytes: ukuran desimal ringkas untuk log.
func decBytes(n int64) string {
	f := float64(n)
	for _, u := range []string{"B", "KB", "MB", "GB"} {
		if f < 1000 || u == "GB" {
			if u == "B" {
				return fmt.Sprintf("%.0f B", f)
			}
			return fmt.Sprintf("%.1f %s", f, u)
		}
		f /= 1000
	}
	return ""
}

// targetIdx: urutan tetap R2, B2, GD.
func targetIdx(n string) int {
	for i, x := range TargetNames {
		if x == n {
			return i
		}
	}
	return len(TargetNames)
}
