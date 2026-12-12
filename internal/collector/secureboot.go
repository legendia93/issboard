package collector

import (
	"os"
	"path/filepath"
	"strings"
)

// Secure Boot dibaca dari efivarfs, yang terbuka untuk semua user: 4 bita
// atribut lalu 1 bita nilai. Dipakai sebelum memasang ZFS — di Debian modul
// ZFS dibangun DKMS dan belum ditandatangani, jadi dengan Secure Boot menyala
// modulnya ditolak kernel sampai kuncinya didaftarkan lewat layar fisik.
const secureBootVar = "sys/firmware/efi/efivars/SecureBoot-8be4df61-93ca-11d2-aa0d-00e098032b8c"

// SecureBoot: "on", "off", atau "" kalau tidak bisa diketahui. Tanpa EFI
// (BIOS lama) = "off": Secure Boot memang tidak ada.
func SecureBoot(root string) string {
	if _, err := os.Stat(filepath.Join(root, "sys/firmware/efi")); err != nil {
		if os.IsNotExist(err) {
			return "off"
		}
		return ""
	}
	b, err := os.ReadFile(filepath.Join(root, secureBootVar))
	if err != nil {
		if os.IsNotExist(err) {
			return "off"
		}
		return ""
	}
	if len(b) < 5 {
		return ""
	}
	if b[4] == 1 {
		return "on"
	}
	return "off"
}

// SignedZFS: distro yang modul ZFS-nya sudah ditandatangani (ikut kernel),
// jadi Secure Boot tidak jadi masalah. Debian membangunnya lewat DKMS.
func SignedZFS(root string) bool {
	b, _ := os.ReadFile(filepath.Join(root, "etc/os-release"))
	for _, l := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(l, "=")
		if !ok || (k != "ID" && k != "ID_LIKE") {
			continue
		}
		for _, w := range strings.Fields(strings.Trim(v, `"`)) {
			if w == "ubuntu" {
				return true
			}
		}
	}
	return false
}
