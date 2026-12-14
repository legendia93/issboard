package ops

// Pelaksana job (`issboard-helper job <nama>`): dijalankan systemd sebagai
// unit oneshot sementara, sebagai root, DI LUAR sandbox helper. Keluarannya
// (stdout) masuk journal unit itu, dan halaman kelola menampilkannya baris
// demi baris lewat job.status.

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/legendia93/issboard/internal/collector"
)

// RunJob mengembalikan kode keluar. Nama job sudah lewat ValidJob di helper
// yang menyalakannya, dan dicek lagi di sini.
func RunJob(name string, args ...string) int {
	if !ValidJob(name) {
		fmt.Printf("job tidak dikenal: %q\n", name)
		return 2
	}
	var err error
	switch name {
	case "zfs-install":
		err = installZFS()
	case "backup-init", "backup-run", "backup-uji":
		err = runBackupJob(name, args)
	case AptJob:
		err = runAptJob(args)
	case StackJob:
		err = runStackJob(args)
	case DockerJob:
		err = runDockerJob(args)
	case NetJob:
		err = runNetJob(args)
	case BaseJob:
		err = runBaseJob(args)
	case ConvertJob:
		err = runConvertJob(args)
	case RollbackJob:
		err = runRollbackJob(args)
	}
	if err != nil {
		fmt.Printf("\n✗ GAGAL: %v\n", err)
		return 1
	}
	fmt.Println("\n✓ selesai")
	return 0
}

func step(msg string) { fmt.Printf("\n▸ %s\n", msg) }

func sh(name string, args ...string) error {
	fmt.Printf("$ %s %s\n", name, strings.Join(args, " "))
	c := exec.Command(name, args...)
	c.Stdout, c.Stderr = os.Stdout, os.Stdout
	return c.Run()
}

func osRelease() map[string]string {
	m := map[string]string{}
	b, _ := os.ReadFile("/etc/os-release")
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(l, "=")
		if ok {
			m[k] = strings.Trim(v, `"`)
		}
	}
	return m
}

// kernelFlavour: "6.12.43+deb13-amd64" → "amd64", "…-cloud-amd64" →
// "cloud-amd64". Untuk paket meta linux-headers-<flavour>, supaya kernel
// yang datang lewat upgrade nanti juga ikut punya header (DKMS butuh itu).
func kernelFlavour(release string) string {
	m := regexp.MustCompile(`-((?:cloud-|rt-)?(?:amd64|arm64|armmp(?:-lpae)?|686(?:-pae)?|rpi|v[0-9]+))$`).FindStringSubmatch(release)
	if m == nil {
		return ""
	}
	return m[1]
}

func installZFS() error {
	osr := osRelease()
	id, like := osr["ID"], osr["ID_LIKE"]
	fmt.Printf("sistem: %s\n", osr["PRETTY_NAME"])

	if id == "ubuntu" || strings.Contains(like, "ubuntu") {
		step("memperbarui daftar paket")
		if err := sh("apt-get", "update"); err != nil {
			return err
		}
		step("memasang zfsutils-linux (modul ZFS sudah ikut kernel Ubuntu)")
		if err := sh("apt-get", "install", "-y", "zfsutils-linux"); err != nil {
			return err
		}
	} else if id == "debian" || strings.Contains(like, "debian") {
		if collector.SecureBoot("/") == "on" {
			fmt.Println("⚠ Secure Boot menyala: modul yang dibangun DKMS harus didaftarkan lewat MOK sebelum bisa dimuat.")
		}
		step("menyalakan komponen contrib (tempat ZFS di Debian)")
		changed, err := enableComponent("contrib")
		if err != nil {
			return err
		}
		if len(changed) == 0 {
			fmt.Println("contrib sudah aktif")
		}
		for _, f := range changed {
			fmt.Printf("ditambahkan ke %s (cadangan: %s.issboard-bak)\n", f, f)
		}
		step("memperbarui daftar paket")
		if err := sh("apt-get", "update"); err != nil {
			return err
		}
		out, _ := exec.Command("uname", "-r").Output()
		rel := strings.TrimSpace(string(out))
		pkgs := []string{"linux-headers-" + rel}
		if f := kernelFlavour(rel); f != "" {
			pkgs = append(pkgs, "linux-headers-"+f)
		}
		step("memasang header kernel, zfs-dkms, zfsutils-linux — membangun modul ZFS, beberapa menit")
		if err := sh("apt-get", append([]string{"install", "-y"}, append(pkgs, "zfs-dkms", "zfsutils-linux")...)...); err != nil {
			return err
		}
	} else {
		return fmt.Errorf("distro %q belum didukung pemasang ZFS otomatis", id)
	}

	step("memuat modul ZFS")
	if err := sh("modprobe", "zfs"); err != nil {
		if sb, _ := exec.Command("mokutil", "--sb-state").CombinedOutput(); strings.Contains(string(sb), "enabled") {
			return fmt.Errorf("Secure Boot menyala: kernel menolak modul ZFS yang belum ditandatangani. Daftarkan kunci DKMS: `sudo mokutil --import /var/lib/dkms/mok.pub` (buat kata sandi sekali pakai), reboot, lalu di layar biru MOK Manager pilih \"Enroll MOK\" dan masukkan kata sandi itu — butuh layar fisik/konsol VM. Atau matikan Secure Boot di BIOS")
		}
		return err
	}
	return sh("zpool", "version")
}

// addContrib: addComponent untuk "contrib" (tempat ZFS di Debian).
func addContrib(src string, deb822 bool) (string, bool) { return addComponent(src, deb822, "contrib") }

// addComponent: murni teks, supaya bisa diuji. deb822: baris "Components:".
// Lama: baris "deb …"/"deb-src …" yang bukan komentar.
func addComponent(src string, deb822 bool, comp string) (string, bool) {
	lines := strings.Split(src, "\n")
	changed := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") {
			continue
		}
		var words []string
		if deb822 {
			v, ok := strings.CutPrefix(t, "Components:")
			if !ok {
				continue
			}
			words = strings.Fields(v)
		} else {
			if !strings.HasPrefix(t, "deb ") && !strings.HasPrefix(t, "deb-src ") {
				continue
			}
			words = strings.Fields(t)
		}
		if contains(words, "main") && !contains(words, comp) {
			lines[i] = strings.TrimRight(l, " \t") + " " + comp
			changed = true
		}
	}
	return strings.Join(lines, "\n"), changed
}
