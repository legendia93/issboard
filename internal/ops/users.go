package ops

// Pengguna admin + sudo (plan 10D). Membuat pengguna dan mengubah grup
// menulis /etc/passwd, /etc/shadow, /etc/group, dan /home — semuanya di luar
// sandbox helper, jadi lewat `issboard-helper host user-add|sudo` di
// namespace host. Menghapus pengguna sengaja TIDAK ada di halaman.
//
// Kata sandi pengguna baru tidak pernah jadi argumen perintah (terlihat di
// daftar proses dan di deskripsi unit systemd-run di journal): helper
// menaruhnya sebentar di berkas 0600 di /etc/issboard, perintah host
// membacanya, langsung menghapusnya, lalu menyalurkannya ke chpasswd.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	SysUserAdd = "sys.user.add"
	SysSudo    = "sys.sudo"
)

var (
	UserStagingDir = "/etc/issboard"
	unixNameRe     = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)
	// Nama yang sudah dipakai sistem atau menyesatkan.
	reservedUsers = map[string]bool{"root": true, "issboard": true, "daemon": true, "bin": true, "sys": true,
		"sync": true, "nobody": true, "sudo": true, "docker": true}
)

func ValidUnixName(n string) error {
	if !unixNameRe.MatchString(n) || reservedUsers[n] {
		return fmt.Errorf("nama pengguna %q tidak sah (huruf kecil, angka, - atau _; maks. 32)", n)
	}
	return nil
}

func ValidUserPassword(p string) error {
	switch {
	case len([]rune(p)) < 10:
		return fmt.Errorf("kata sandi minimal 10 karakter")
	case len(p) > 200:
		return fmt.Errorf("kata sandi terlalu panjang")
	case strings.ContainsAny(p, "\n\r\x00"):
		return fmt.Errorf("kata sandi tidak boleh memuat baris baru")
	}
	return nil
}

// sudoGroup: "sudo" (Debian/Ubuntu) atau "wheel"; kosong = tidak ada.
func sudoGroup() string {
	b, _ := os.ReadFile(GroupFile)
	have := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.SplitN(l, ":", 2); len(f) == 2 {
			have[f[0]] = true
		}
	}
	for _, g := range []string{"sudo", "wheel"} {
		if have[g] {
			return g
		}
	}
	return ""
}

func userExists(name string) bool {
	b, _ := os.ReadFile(PasswdFile)
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, name+":") {
			return true
		}
	}
	return false
}

func stagingPath(name string) string { return filepath.Join(UserStagingDir, ".user-"+name) }

// sysUserAdd: Target nama, Secret kata sandi, Name sudo|nosudo, Props["key"]
// kunci SSH opsional.
func (e *Executor) sysUserAdd(ctx context.Context, req Request) (string, error) {
	name := req.Target
	if err := ValidUnixName(name); err != nil {
		return "", err
	}
	if userExists(name) {
		return "", fmt.Errorf("pengguna %s sudah ada", name)
	}
	if err := ValidUserPassword(req.Secret); err != nil {
		return "", err
	}
	if req.Name != "sudo" && req.Name != "nosudo" {
		return "", fmt.Errorf("sudo: sudo atau nosudo")
	}
	if req.Name == "sudo" && (sudoGroup() == "" || !fileExists("/usr/bin/sudo")) {
		return "", fmt.Errorf("paket sudo belum terpasang — pasang dulu lewat Paket (APT)")
	}
	key := strings.TrimSpace(req.Props["key"])
	if key != "" {
		k, err := ParseSSHKey(key)
		if err != nil {
			return "", err
		}
		key = k
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	sp := stagingPath(name)
	if err := os.WriteFile(sp, []byte(req.Secret), 0o600); err != nil {
		return "", err
	}
	defer os.Remove(sp)
	out, err := e.host(ctx, "user", self, "host", "user-add", name, req.Name)
	if err != nil {
		return out, err
	}
	if key != "" {
		if o, err := e.host(ctx, "ssh-key-add", self, "host", "ssh-key-add", name, key); err != nil {
			return out + o, fmt.Errorf("pengguna dibuat, tapi kunci SSH gagal ditambahkan: %w", err)
		}
		out += "kunci SSH ditambahkan\n"
	}
	return strings.TrimSpace(out), nil
}

// sysSudo: Target nama, Name on|off. Mencabut sudo terakhir ditolak.
func (e *Executor) sysSudo(ctx context.Context, req Request) (string, error) {
	name := req.Target
	if !unixNameRe.MatchString(name) || name == "root" {
		return "", fmt.Errorf("pengguna tidak sah: %q", name)
	}
	us, err := loginUsers()
	if err != nil {
		return "", err
	}
	found := false
	for _, u := range us {
		if u.Name == name && u.UID >= 1000 {
			found = true
		}
	}
	if !found {
		return "", fmt.Errorf("%s bukan pengguna login biasa", name)
	}
	if sudoGroup() == "" {
		return "", fmt.Errorf("grup sudo tidak ada — pasang paket sudo dulu")
	}
	on := req.Name == "on"
	if !on && req.Name != "off" {
		return "", fmt.Errorf("sudo: on atau off")
	}
	if !on {
		m := sudoMembers()
		delete(m, "root")
		if m[name] && len(m) == 1 {
			return "", fmt.Errorf("%s satu-satunya pengguna sudo — jadikan pengguna lain admin dulu", name)
		}
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	return e.host(ctx, "sudo", self, "host", "sudo", name, map[bool]string{true: "on", false: "off"}[on])
}

// ---------- di namespace host ----------

func userAdd(name, mode string) error {
	if err := ValidUnixName(name); err != nil {
		return err
	}
	sp := stagingPath(name)
	pw, err := os.ReadFile(sp)
	os.Remove(sp)
	if err != nil {
		return fmt.Errorf("kata sandi tidak ditemukan: %w", err)
	}
	if err := ValidUserPassword(string(pw)); err != nil {
		return err
	}
	if userExists(name) {
		return fmt.Errorf("pengguna %s sudah ada", name)
	}
	args := []string{"-m", "-s", "/bin/bash"}
	if mode == "sudo" {
		g := sudoGroup()
		if g == "" {
			return fmt.Errorf("grup sudo tidak ada")
		}
		args = append(args, "-G", g)
	}
	if out, err := exec.Command("useradd", append(args, name)...).CombinedOutput(); err != nil {
		return fmt.Errorf("useradd: %v: %s", err, out)
	}
	c := exec.Command("chpasswd")
	c.Stdin = strings.NewReader(name + ":" + string(pw) + "\n")
	if out, err := c.CombinedOutput(); err != nil {
		// Pengguna tanpa kata sandi yang sah tidak dibiarkan setengah jadi.
		_ = exec.Command("userdel", "-r", name).Run()
		return fmt.Errorf("chpasswd: %v: %s", err, out)
	}
	fmt.Printf("pengguna %s dibuat", name)
	if mode == "sudo" {
		fmt.Print(" (admin, boleh sudo)")
	}
	fmt.Println()
	return nil
}

func sudoSet(name string, on bool) error {
	if !unixNameRe.MatchString(name) || name == "root" {
		return fmt.Errorf("pengguna tidak sah")
	}
	g := sudoGroup()
	if g == "" {
		return fmt.Errorf("grup sudo tidak ada")
	}
	flag := "-d"
	if on {
		flag = "-a"
	}
	if out, err := exec.Command("gpasswd", flag, name, g).CombinedOutput(); err != nil {
		return fmt.Errorf("gpasswd: %v: %s", err, out)
	}
	if on {
		fmt.Printf("%s sekarang boleh sudo (berlaku saat login berikutnya)\n", name)
	} else {
		fmt.Printf("sudo %s dicabut\n", name)
	}
	return nil
}
