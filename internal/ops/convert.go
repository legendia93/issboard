package ops

// Jadikan dataset: folder biasa di dalam dataset → dataset anak dengan nama
// dan path yang SAMA, supaya compose, bind mount, dan label working_dir
// container tidak perlu diubah.
//
// Jalannya (job "dir-convert", di luar sandbox, sebagai root):
//
//  1. periksa ulang semuanya (folderPath, nama dataset, ruang kosong);
//  2. snapshot induk (titik aman, issboard_…_pra-konversi);
//  3. hentikan container yang memakai folder itu, plus container lain di
//     proyek compose yang sama (app + database-nya berhenti bersama);
//  4. geser folder lama → <nama>.issboard-lama-<waktu> (rename, instan);
//  5. zfs create induk/nama (ter-mount di path lama);
//  6. rsync -aHAX --numeric-ids lama/ baru/ — pemilik, grup, setgid, ACL,
//     xattr, hardlink ikut;
//  7. bandingkan jumlah entri dan total byte kedua sisi;
//  8. nyalakan lagi container yang tadi berjalan.
//
// Beberapa folder sekaligus: dikelompokkan menurut proyek pemakainya.
// Tiap kelompok — container-nya berhenti SEKALI, semua foldernya dikonversi,
// lalu menyala lagi — dikerjakan bergantian, jadi hanya satu app yang mati
// pada satu waktu. Folder yang gagal dikembalikan; folder lain di
// kelompoknya yang sudah selesai (dan terbukti sama) tetap, lalu job
// berhenti — kelompok berikutnya tidak disentuh.
//
// Gagal di langkah 4–7 = dikembalikan: dataset baru dihapus, folder lama
// dinamai balik, container dinyalakan lagi. Folder lama TIDAK dihapus job
// ini: ia muncul di daftar folder biasa dan dihapus orangnya sendiri setelah
// app terbukti sehat.

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/legendia93/issboard/internal/collector"
)

const (
	DirConvert = "dir.convert"
	// DirConvertMany: beberapa folder sekaligus (Request.Folders).
	DirConvertMany = "dir.convert-many"
	// ConvertJob: unit issboard-job-dir-convert.
	ConvertJob = "dir-convert"
	// convertSocket: socket Docker di host (job berjalan di luar sandbox).
	convertSocket = "/var/run/docker.sock"
)

// ConvertCheck: pemeriksaan bersama helper (sebelum job) dan job.
func (e *Executor) convertCheck(ctx context.Context, dataset, name string) (path, child string, err error) {
	p, err := e.folderPath(ctx, dataset, name)
	if err != nil {
		return "", "", err
	}
	if err := ValidName(name); err != nil {
		return "", "", fmt.Errorf("nama folder tidak bisa jadi nama dataset — %v", err)
	}
	child = dataset + "/" + name
	if _, err := e.dataset(ctx, child); err == nil {
		return "", "", fmt.Errorf("dataset %s sudah ada", child)
	}
	return p, child, nil
}

func (e *Executor) startConvert(ctx context.Context, dataset, name string) (string, error) {
	return e.startConvertMany(ctx, []string{dataset + "/" + name})
}

// ConvertMax: folder per job "Jadikan dataset" sekaligus.
const ConvertMax = 16

// splitItem: "tank/prod/aksflow/uploads" → (tank/prod/aksflow, uploads).
// Nama folder tidak pernah memuat garis miring, jadi yang terakhir pemisahnya.
func splitItem(it string) (dataset, name string, err error) {
	i := strings.LastIndex(it, "/")
	if i <= 0 || i == len(it)-1 {
		return "", "", fmt.Errorf("folder %q tidak sah (dataset/nama)", it)
	}
	return it[:i], it[i+1:], nil
}

// startConvertMany: dir.convert-many — semua folder diperiksa dulu; satu
// gagal = tidak ada yang dimulai.
func (e *Executor) startConvertMany(ctx context.Context, items []string) (string, error) {
	if len(items) == 0 || len(items) > ConvertMax {
		return "", fmt.Errorf("pilih 1–%d folder", ConvertMax)
	}
	seen := map[string]bool{}
	for _, it := range items {
		if seen[it] {
			return "", fmt.Errorf("%s disebut dua kali", it)
		}
		seen[it] = true
		if _, _, err := splitItem(it); err != nil {
			return "", err
		}
	}
	for _, it := range items {
		ds, name, _ := splitItem(it)
		if _, _, err := e.convertCheck(ctx, ds, name); err != nil {
			return "", err
		}
	}
	return e.startJob(ctx, ConvertJob, items...)
}

// convertUsers: container yang memakai p, ditambah semua container di proyek
// compose yang sama dengan salah satunya.
func convertUsers(cs []collector.Container, p string) []collector.Container {
	in := func(x string) bool { x = filepath.Clean(x); return x == p || strings.HasPrefix(x, p+"/") }
	projects := map[string]bool{}
	hit := map[string]bool{}
	for _, c := range cs {
		u := c.WorkDir != "" && in(c.WorkDir)
		for _, m := range c.Mounts {
			u = u || in(m)
		}
		if u {
			hit[c.ID] = true
			if c.Project != "" {
				projects[c.Project] = true
			}
		}
	}
	var out []collector.Container
	for _, c := range cs {
		if hit[c.ID] || (c.Project != "" && projects[c.Project]) {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

var dbImages = []string{"postgres", "postgis", "timescale", "mysql", "mariadb", "redis", "valkey", "mongo", "pgvecto", "pgvector"}

// isDBImage: image database yang umum, dari nama repo (tanpa registry/tag).
func isDBImage(image string) bool {
	name := image
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name, _, _ = strings.Cut(name, ":")
	name, _, _ = strings.Cut(name, "@")
	for _, d := range dbImages {
		if strings.Contains(name, d) {
			return true
		}
	}
	return false
}

// waitReady: tunggu database menerima koneksi, paling lama 60 detik.
// Healthcheck bila ada; Postgres tanpa healthcheck ditanya pg_isready di
// dalam container-nya; selain itu jeda singkat.
func waitReady(ctx context.Context, c collector.Container) {
	deadline := time.Now().Add(60 * time.Second)
	ready := func() bool { return false }
	switch {
	case c.Health != "":
		ready = func() bool {
			cs, err := collector.CollectContainers(ctx, convertSocket)
			if err != nil {
				return false
			}
			for _, x := range cs {
				if x.ID == c.ID {
					return x.Health == "healthy"
				}
			}
			return false
		}
	case strings.Contains(c.Image, "postgres") || strings.Contains(c.Image, "postgis") || strings.Contains(c.Image, "timescale"):
		// -U/-d dari env container itu sendiri: tanpa itu pg_isready memakai
		// "root" (atau nama pengguna sebagai nama database), dan Postgres
		// mencatat FATAL role/database does not exist tiap kali ditanya.
		ready = func() bool {
			return exec.Command("docker", "exec", c.ID, "sh", "-c", `pg_isready -q -U "${POSTGRES_USER:-postgres}" -d "${POSTGRES_DB:-${POSTGRES_USER:-postgres}}"`).Run() == nil
		}
	default:
		fmt.Printf("menunggu %s 5 detik (tanpa healthcheck)\n", c.Name)
		time.Sleep(5 * time.Second)
		return
	}
	for time.Now().Before(deadline) {
		if ready() {
			fmt.Printf("siap: %s\n", c.Name)
			return
		}
		time.Sleep(time.Second)
	}
	fmt.Printf("⚠ %s belum siap setelah 60 detik — app tetap dinyalakan\n", c.Name)
}

// treeSum: jumlah entri dan total ukuran berkas biasa, tanpa mengikuti
// symlink. Dipakai untuk membandingkan salinan dengan aslinya.
func treeSum(root string) (n int, size int64, err error) {
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		// .zfs (snapdir=visible) milik dataset baru, bukan isi salinan.
		if d.IsDir() && d.Name() == ".zfs" && filepath.Dir(p) == root {
			return filepath.SkipDir
		}
		n++
		if d.Type().IsRegular() {
			fi, err := d.Info()
			if err != nil {
				return err
			}
			size += fi.Size()
		}
		return nil
	})
	return
}

// convertItem: satu folder dalam job.
type convertItem struct {
	dataset, name, path, child string
	size                       int64
	users                      []collector.Container
}

// groupKey: proyek (atau nama container tanpa proyek) pemakai folder ini.
func groupKey(users []collector.Container) string {
	ids := map[string]bool{}
	for _, c := range users {
		id := c.Project
		if id == "" {
			id = c.Name
		}
		ids[id] = true
	}
	var l []string
	for id := range ids {
		l = append(l, id)
	}
	sort.Strings(l)
	return strings.Join(l, ", ")
}

func runConvertJob(args []string) error {
	if len(args) == 0 || len(args) > ConvertMax {
		return fmt.Errorf("argumen job dir-convert tidak sah: %v", args)
	}
	e := NewExecutor()
	ctx := context.Background()

	step("memeriksa " + strings.Join(args, ", "))
	var items []*convertItem
	need := map[string]int64{} // pool → ruang untuk salinan
	for _, it := range args {
		ds, name, err := splitItem(it)
		if err != nil {
			return err
		}
		p, child, err := e.convertCheck(ctx, ds, name)
		if err != nil {
			return err
		}
		n, size, err := treeSum(p)
		if err != nil {
			return fmt.Errorf("tidak bisa membaca isi %s: %w", p, err)
		}
		fmt.Printf("%s: %d entri, %d MiB\n", p, n, size>>20)
		pool, _, _ := strings.Cut(ds, "/")
		need[pool] += size + size/10 + 64<<20
		items = append(items, &convertItem{dataset: ds, name: name, path: p, child: child, size: size})
	}
	// Salinan butuh ruang sebesar isinya selama folder lama masih ada.
	for pool, n := range need {
		availOut, err := e.Run(ctx, "zfs", "get", "-Hp", "-o", "value", "available", pool)
		if err != nil {
			return err
		}
		avail, _ := strconv.ParseInt(strings.TrimSpace(availOut), 10, 64)
		if avail < n {
			return fmt.Errorf("ruang kosong %s tidak cukup: butuh ±%d MiB, tersedia %d MiB", pool, n>>20, avail>>20)
		}
		fmt.Printf("ruang kosong %s: %d MiB (butuh ±%d MiB)\n", pool, avail>>20, n>>20)
	}

	cs, err := collector.CollectContainers(ctx, convertSocket)
	if err != nil {
		return fmt.Errorf("tidak bisa memeriksa container: %w", err)
	}
	var order []string
	groups := map[string][]*convertItem{}
	for _, it := range items {
		it.users = convertUsers(cs, it.path)
		k := groupKey(it.users)
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], it)
	}

	var done []string
	for gi, k := range order {
		g := groups[k]
		if len(order) > 1 {
			label := k
			if label == "" {
				label = "tanpa container"
			}
			step(fmt.Sprintf("kelompok %d/%d: %s", gi+1, len(order), label))
		}
		olds, err := convertGroup(ctx, e, g)
		done = append(done, olds...)
		if err != nil {
			if len(done) > 0 {
				fmt.Printf("\nSudah jadi dataset sebelum gagal:\n  %s\n", strings.Join(done, "\n  "))
			}
			return err
		}
	}
	fmt.Printf("\nSelesai. Folder lama disimpan — hapus dari halaman Dataset (Sisa konversi) setelah app terbukti sehat:\n  %s\n", strings.Join(done, "\n  "))
	return nil
}

// convertGroup: satu kelompok — hentikan container-nya sekali, konversi
// tiap folder, nyalakan lagi. Balikan: "<path> ← lama <path-lama>" untuk
// tiap folder yang selesai.
func convertGroup(ctx context.Context, e *Executor, g []*convertItem) ([]string, error) {
	var running []collector.Container
	seen := map[string]bool{}
	for _, it := range g {
		for _, c := range it.users {
			if !seen[c.ID] && (c.State == "running" || c.State == "restarting") {
				seen[c.ID] = true
				running = append(running, c)
			}
		}
	}
	step("snapshot titik aman")
	snapped := map[string]bool{}
	for _, it := range g {
		if snapped[it.dataset] {
			continue
		}
		snapped[it.dataset] = true
		snap := SnapName(it.dataset, "pra-konversi", time.Now())
		if _, err := e.Run(ctx, "zfs", "list", "-H", "-o", "name", snap); err == nil {
			// Kelompok sebelumnya membuat snapshot dataset ini di detik yang
			// sama: tunggu sedetik supaya titik aman ini benar-benar baru.
			time.Sleep(time.Second)
			snap = SnapName(it.dataset, "pra-konversi", time.Now())
		}
		if _, err := e.Run(ctx, "zfs", "snapshot", snap); err != nil {
			return nil, err
		}
		fmt.Println(snap)
	}

	startAll, err := stopContainers(ctx, running)
	if err != nil {
		return nil, err
	}
	if len(running) == 0 {
		fmt.Println("tidak ada container yang berjalan memakai folder ini")
	}

	var done []string
	for _, it := range g {
		old, err := convertFolder(ctx, e, it)
		if err != nil {
			startAll()
			return done, fmt.Errorf("%s: %w", it.path, err)
		}
		done = append(done, it.path+" ← lama "+old)
	}
	startAll()
	return done, nil
}

// stopContainers menghentikan container yang sedang berjalan (app dulu,
// database terakhir) dan mengembalikan fungsi untuk menyalakannya lagi
// (database dulu, ditunggu siap sebelum app). Gagal menghentikan salah satu =
// yang sudah berhenti dinyalakan lagi.
func stopContainers(ctx context.Context, cs []collector.Container) (start func(), err error) {
	var running []collector.Container
	for _, c := range cs {
		if c.State == "running" || c.State == "restarting" {
			running = append(running, c)
		}
	}
	// Database dinyalakan dulu (app yang menyala lebih dulu langsung gagal
	// "database system is starting up"); dihentikan dengan urutan terbalik.
	sort.SliceStable(running, func(i, j int) bool { return isDBImage(running[i].Image) && !isDBImage(running[j].Image) })
	start = func() {
		if len(running) == 0 {
			return
		}
		step("menyalakan container lagi")
		for i, c := range running {
			if _, err := collector.ContainerAction(ctx, convertSocket, c.ID, "start"); err != nil {
				fmt.Printf("⚠ %s tidak menyala lagi: %v — nyalakan dari menu Docker\n", c.Name, err)
				continue
			}
			fmt.Printf("menyala: %s\n", c.Name)
			// Database terakhir dalam kelompoknya: tunggu siap sebelum app.
			if isDBImage(c.Image) && i+1 < len(running) && !isDBImage(running[i+1].Image) {
				for _, d := range running[:i+1] {
					waitReady(ctx, d)
				}
			}
		}
	}
	if len(running) == 0 {
		return start, nil
	}
	step("menghentikan container")
	for i := len(running) - 1; i >= 0; i-- {
		c := running[i]
		if _, err := collector.ContainerAction(ctx, convertSocket, c.ID, "stop"); err != nil {
			stopped := running[i+1:]
			running = stopped
			start()
			return func() {}, fmt.Errorf("gagal menghentikan %s: %w", c.Name, err)
		}
		fmt.Printf("berhenti: %s\n", c.Name)
	}
	return start, nil
}

// convertFolder: satu folder, container pemakainya sudah berhenti. Gagal di
// tengah = dikembalikan (dataset baru dihapus, folder lama dinamai balik).
func convertFolder(ctx context.Context, e *Executor, it *convertItem) (string, error) {
	p, child := it.path, it.child
	old := fmt.Sprintf("%s.issboard-lama-%s", p, time.Now().Format("20060102-150405"))
	step("menggeser " + p + " → " + filepath.Base(old))
	if err := os.Rename(p, old); err != nil {
		return "", err
	}
	created := false
	undo := func(why error) (string, error) {
		step("mengembalikan " + p)
		if created {
			if out, err := exec.Command("zfs", "destroy", child).CombinedOutput(); err != nil {
				fmt.Printf("⚠ dataset %s belum terhapus: %v %s\n", child, err, out)
			}
		}
		_ = os.Remove(p) // mountpoint kosong yang mungkin tertinggal
		if err := os.Rename(old, p); err != nil {
			fmt.Printf("⚠ folder lama tetap di %s: %v\n", old, err)
		} else {
			fmt.Println("folder lama kembali ke " + p)
		}
		return "", why
	}

	step("zfs create " + child)
	if err := sh("zfs", "create", child); err != nil {
		return undo(err)
	}
	created = true
	if mp, _ := e.Run(ctx, "zfs", "get", "-H", "-o", "value", "mountpoint,mounted", child); strings.Join(strings.Fields(mp), " ") != p+" yes" {
		return undo(fmt.Errorf("%s ter-mount di %q, bukan %s", child, strings.TrimSpace(mp), p))
	}

	// Hitungan pembanding diambil SESUDAH container berhenti: database yang
	// masih menulis membuat hitungan sebelumnya basi.
	n0, size, err := treeSum(old)
	if err != nil {
		return undo(err)
	}

	step("menyalin isi " + filepath.Base(p))
	if err := sh("rsync", "-aHAX", "--numeric-ids", old+"/", p+"/"); err != nil {
		return undo(err)
	}

	n1, size1, err := treeSum(p)
	if err != nil {
		return undo(err)
	}
	fmt.Printf("lama: %d entri, %d byte · baru: %d entri, %d byte\n", n0, size, n1, size1)
	if n1 != n0 || size1 != size {
		return undo(fmt.Errorf("salinan tidak sama dengan aslinya"))
	}
	fmt.Printf("%s sekarang dataset %s\n", p, child)
	return old, nil
}
