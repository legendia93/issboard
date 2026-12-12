package collector

import "os"

// Keadaan komponen yang boleh tidak ada di server. "missing" bukan error:
// server baru memang belum punya ZFS atau Docker, dan layar Penyiapan yang
// menawarkannya — bukan deretan error di dashboard.
const (
	CompOn      = "on"      // terpasang: dibaca, rusak = error
	CompMissing = "missing" // belum terpasang
	CompOff     = "off"     // sengaja tidak dipakai (use_zfs/use_docker: off)
)

type Components struct {
	ZFS    string `json:"zfs"`
	Docker string `json:"docker"`
}

// Jalur yang menandakan "terpasang". Variabel supaya bisa diganti di test.
var (
	// Hanya perintahnya, bukan /dev/zfs: kernel Ubuntu membawa modul ZFS
	// (jadi /dev/zfs ada) tanpa zfsutils-linux — tanpa zpool tidak ada yang
	// bisa dibaca, dan itu "belum terpasang", bukan error. (Ketahuan di uji
	// VM Ubuntu 24.04.)
	zfsMarks    = []string{"/usr/sbin/zpool", "/sbin/zpool", "/usr/local/sbin/zpool"}
	dockerMarks = []string{"/usr/bin/dockerd", "/usr/sbin/dockerd"}
)

func anyExists(paths ...string) bool {
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func detectComponents(o Options) Components {
	c := Components{ZFS: CompOn, Docker: CompOn}
	switch {
	case o.NoZFS:
		c.ZFS = CompOff
	case !anyExists(zfsMarks...):
		c.ZFS = CompMissing
	}
	switch {
	case o.NoDocker:
		c.Docker = CompOff
	// Socket yang ada = Docker terpasang walau dockerd di tempat lain;
	// dockerd ada tapi socket hilang = terpasang tapi mati → tetap error.
	case !anyExists(append([]string{o.DockerSocket}, dockerMarks...)...):
		c.Docker = CompMissing
	}
	return c
}
