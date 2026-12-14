package ops

// Putar balik dataset ke snapshot (`zfs rollback`) — aksi kelas C.
//
// Plan 08 menahan aksi ini dengan syarat minimal: ketik ulang nama, tampilkan
// apa yang akan hilang, catat di audit sebelum jalan. Di sini "yang hilang"
// dihitung helper dari ZFS sendiri, bukan dari halaman:
//
//   - data yang ditulis sejak snapshot itu (written@snap);
//   - snapshot yang lebih baru — `zfs rollback -r` menghapusnya, termasuk
//     snapshot sanoid dan titik aman lain;
//   - app yang memakai dataset itu, yang dihentikan selama rollback.
//
// Ditolak bila: ada snapshot lebih baru yang punya clone (butuh -R, yang
// ikut menghancurkan dataset lain) atau di-hold; dataset sistem (/, /usr,
// /var, …) — memutar balik OS yang sedang berjalan dari halaman web bukan
// pemulihan, itu cara merusak mesin; atau daftar snapshot lebih baru sudah
// berubah sejak rencana ditampilkan (sanoid membuat yang baru tiap jam).
//
// Tidak ada titik aman sebelum rollback: snapshot apa pun yang dibuat
// sekarang lebih baru dari target, jadi ikut dihapus -r. Itulah kenapa ini
// kelas C dan rencananya harus jujur menyebut "tidak ada undo".

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/legendia93/issboard/internal/collector"
)

const (
	// SnapRollbackPlan: hanya baca — apa yang hilang bila diputar balik.
	SnapRollbackPlan = "snap.rollback-plan"
	// SnapRollback: menyalakan job rollback (Request.Target = snapshot,
	// Request.Value = jumlah snapshot lebih baru yang ditampilkan).
	SnapRollback = "snap.rollback"
	// RollbackJob: unit issboard-job-zfs-rollback.
	RollbackJob = "zfs-rollback"
)

// RollbackPlan: yang terjadi bila dataset diputar balik ke Snapshot.
type RollbackPlan struct {
	Snapshot string `json:"snapshot"`
	Dataset  string `json:"dataset"`
	Mount    string `json:"mount,omitempty"`
	// Written: byte yang ditulis ke dataset sejak snapshot ini — hilang.
	Written int64 `json:"written"`
	// Newer: snapshot yang lebih baru, ikut dihapus (urut lama → baru).
	Newer []string `json:"newer"`
	// NewerBytes: ruang yang dibebaskan snapshot-snapshot itu (perkiraan).
	NewerBytes int64 `json:"newer_bytes"`
	// Children: dataset anak — TIDAK ikut diputar balik.
	Children []string `json:"children,omitempty"`
	// Users: container yang memakai dataset ini (diisi issboard dari daftar
	// container; job menghitungnya sendiri).
	Users   []string `json:"users,omitempty"`
	Blocked []string `json:"blocked,omitempty"`
}

type snapRow struct {
	name     string
	txg      int64
	used     int64
	userrefs int64
	clones   string
}

// parseSnapRows: `zfs list -H -p -t snapshot -d 1 -o name,createtxg,used,userrefs,clones`.
func parseSnapRows(out string) []snapRow {
	var rows []snapRow
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(l, "\t")
		if len(f) != 5 {
			continue
		}
		txg, _ := strconv.ParseInt(f[1], 10, 64)
		used, _ := strconv.ParseInt(f[2], 10, 64)
		refs, _ := strconv.ParseInt(f[3], 10, 64)
		cl := f[4]
		if cl == "-" {
			cl = ""
		}
		rows = append(rows, snapRow{name: f[0], txg: txg, used: used, userrefs: refs, clones: cl})
	}
	return rows
}

// newerThan: snapshot dataset yang sama yang dibuat sesudah target, urut
// createtxg. ok=false kalau target tidak ada di daftar.
func newerThan(rows []snapRow, target string) (newer []snapRow, ok bool) {
	var t int64 = -1
	for _, r := range rows {
		if r.name == target {
			t = r.txg
		}
	}
	if t < 0 {
		return nil, false
	}
	for _, r := range rows {
		if r.txg > t {
			newer = append(newer, r)
		}
	}
	return newer, true
}

// systemMount: dataset yang memuat OS yang sedang berjalan. /home, /srv,
// /opt boleh — isinya data, bukan sistem.
func systemMount(mp string) bool {
	if mp == "/" || mp == "/var" || mp == "/root" {
		return true
	}
	for _, sd := range systemDirs {
		if mp == sd || strings.HasPrefix(mp, sd+"/") {
			return true
		}
	}
	return false
}

func (e *Executor) rollbackPlan(ctx context.Context, want string) (RollbackPlan, error) {
	snap, err := e.snapshot(ctx, want)
	if err != nil {
		return RollbackPlan{}, err
	}
	ds, _, _ := strings.Cut(snap, "@")
	p := RollbackPlan{Snapshot: snap, Dataset: ds, Newer: []string{}}

	out, err := e.Run(ctx, "zfs", "list", "-H", "-p", "-t", "snapshot", "-d", "1", "-o", "name,createtxg,used,userrefs,clones", ds)
	if err != nil {
		return p, err
	}
	newer, ok := newerThan(parseSnapRows(out), snap)
	if !ok {
		return p, fmt.Errorf("snapshot %s tidak ada", snap)
	}
	for _, r := range newer {
		p.Newer = append(p.Newer, r.name)
		p.NewerBytes += r.used
		if r.clones != "" {
			p.Blocked = append(p.Blocked, fmt.Sprintf("%s punya clone (%s) — rollback akan ikut menghancurkan dataset itu; hapus clone-nya dulu", r.name, r.clones))
		}
		if r.userrefs > 0 {
			p.Blocked = append(p.Blocked, fmt.Sprintf("%s di-hold (zfs hold) — lepas dulu dengan zfs release", r.name))
		}
	}
	if w, err := e.Run(ctx, "zfs", "get", "-H", "-p", "-o", "value", "written@"+snap[strings.Index(snap, "@")+1:], ds); err == nil {
		p.Written, _ = strconv.ParseInt(strings.TrimSpace(w), 10, 64)
	}
	if mp, err := e.Run(ctx, "zfs", "get", "-H", "-o", "value", "mountpoint", ds); err == nil {
		p.Mount = strings.TrimSpace(mp)
		if p.Mount == "none" || p.Mount == "legacy" || p.Mount == "-" {
			p.Mount = ""
		}
	}
	if p.Mount != "" && systemMount(p.Mount) {
		p.Blocked = append(p.Blocked, fmt.Sprintf("%s ter-mount di %s, bagian dari sistem yang sedang berjalan — putar balik lewat konsol/boot environment, bukan dari sini", ds, p.Mount))
	}
	if kids, err := e.Run(ctx, "zfs", "list", "-H", "-o", "name", "-d", "1", "-t", "filesystem,volume", ds); err == nil {
		for _, k := range strings.Fields(kids) {
			if k != ds {
				p.Children = append(p.Children, k)
			}
		}
	}
	return p, nil
}

func (e *Executor) rollbackPlanJSON(ctx context.Context, want string) (string, error) {
	p, err := e.rollbackPlan(ctx, want)
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(p)
	return string(b), nil
}

// startRollback: rencana ulang di helper (penolakan langsung terlihat),
// lalu job. newer = jumlah snapshot lebih baru yang DITAMPILKAN ke orangnya.
func (e *Executor) startRollback(ctx context.Context, want string, newer int64) (string, error) {
	p, err := e.rollbackPlan(ctx, want)
	if err != nil {
		return "", err
	}
	if err := rollbackOK(p, newer); err != nil {
		return "", err
	}
	if _, err := e.startJob(ctx, RollbackJob, p.Snapshot, strconv.FormatInt(newer, 10)); err != nil {
		return "", err
	}
	return "memutar balik " + p.Dataset + " ke " + p.Snapshot + " — log tampil di halaman ini", nil
}

func rollbackOK(p RollbackPlan, shown int64) error {
	if len(p.Blocked) > 0 {
		return fmt.Errorf("ditolak: %s", strings.Join(p.Blocked, "; "))
	}
	if int64(len(p.Newer)) != shown {
		return fmt.Errorf("daftar snapshot yang akan terhapus berubah sejak ditampilkan (%d → %d, mis. sanoid baru membuat snapshot) — buka lagi rencananya", shown, len(p.Newer))
	}
	return nil
}

// ProjectUsers: nama container yang memakai path p, ditambah container lain
// di proyek compose yang sama — yang dihentikan job rollback dan konversi.
func ProjectUsers(cs []collector.Container, p string) []string {
	var out []string
	for _, c := range convertUsers(cs, p) {
		out = append(out, c.Name)
	}
	return out
}

// runRollbackJob: `issboard-helper job zfs-rollback <snapshot> <jumlah-lebih-baru>`.
func runRollbackJob(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("argumen job zfs-rollback tidak sah: %v", args)
	}
	shown, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || shown < 0 {
		return fmt.Errorf("jumlah snapshot tidak sah: %q", args[1])
	}
	e := NewExecutor()
	ctx := context.Background()

	step("memeriksa ulang " + args[0])
	p, err := e.rollbackPlan(ctx, args[0])
	if err != nil {
		return err
	}
	if err := rollbackOK(p, shown); err != nil {
		return err
	}
	fmt.Printf("dataset: %s\nditulis sejak snapshot: %d MiB — hilang\n", p.Dataset, p.Written>>20)
	if len(p.Newer) > 0 {
		fmt.Printf("snapshot lebih baru yang ikut dihapus (%d):\n  %s\n", len(p.Newer), strings.Join(p.Newer, "\n  "))
	}
	if len(p.Children) > 0 {
		fmt.Printf("dataset anak TIDAK ikut diputar balik: %s\n", strings.Join(p.Children, ", "))
	}

	var users []collector.Container
	if p.Mount != "" {
		cs, err := collector.CollectContainers(ctx, convertSocket)
		if err != nil {
			// Tanpa daftar container, app yang sedang menulis ke dataset ini
			// tidak bisa dihentikan — rollback di bawah kakinya merusak data.
			if _, lerr := exec.LookPath("docker"); lerr == nil {
				return fmt.Errorf("tidak bisa memeriksa container: %w", err)
			}
		}
		users = convertUsers(cs, p.Mount)
	}
	start, err := stopContainers(ctx, users)
	if err != nil {
		return err
	}
	args2 := []string{"rollback"}
	if len(p.Newer) > 0 {
		args2 = append(args2, "-r")
	}
	step("zfs " + strings.Join(append(args2, p.Snapshot), " "))
	rerr := sh("zfs", append(args2, p.Snapshot)...)
	start()
	if rerr != nil {
		return fmt.Errorf("zfs rollback gagal: %w — app dinyalakan lagi; periksa daftar snapshot (dengan -r, sebagian snapshot lebih baru mungkin sudah terhapus)", rerr)
	}
	fmt.Printf("%s sekarang sama dengan %s\n", p.Dataset, p.Snapshot)
	return nil
}
