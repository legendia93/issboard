package collector

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDetectComponents(t *testing.T) {
	dir := t.TempDir()
	zpool, dockerd, sock := filepath.Join(dir, "zpool"), filepath.Join(dir, "dockerd"), filepath.Join(dir, "docker.sock")
	oldZ, oldD := zfsMarks, dockerMarks
	zfsMarks, dockerMarks = []string{zpool}, []string{dockerd}
	defer func() { zfsMarks, dockerMarks = oldZ, oldD }()

	o := Options{DockerSocket: sock}
	if c := detectComponents(o); c.ZFS != CompMissing || c.Docker != CompMissing {
		t.Fatalf("server kosong: %+v", c)
	}
	os.WriteFile(zpool, nil, 0o755)
	os.WriteFile(dockerd, nil, 0o755) // dockerd ada, socket hilang = terpasang tapi mati
	if c := detectComponents(o); c.ZFS != CompOn || c.Docker != CompOn {
		t.Fatalf("terpasang: %+v", c)
	}
	o.NoZFS, o.NoDocker = true, true
	if c := detectComponents(o); c.ZFS != CompOff || c.Docker != CompOff {
		t.Fatalf("tidak dipakai: %+v", c)
	}
}

func TestCollectTanpaKomponen(t *testing.T) {
	oldZ, oldD := zfsMarks, dockerMarks
	zfsMarks, dockerMarks = []string{"/tidak/ada"}, []string{"/tidak/ada"}
	defer func() { zfsMarks, dockerMarks = oldZ, oldD }()
	s := NewCache().Collect(t.Context(), Options{DockerSocket: "/tidak/ada.sock", SmartCache: "/tidak/ada.json"})
	for _, e := range s.Errors {
		if e != "" && (contains(e, "docker") || contains(e, "zpool") || contains(e, "zfs")) {
			t.Errorf("komponen yang belum dipasang jadi error: %s", e)
		}
	}
}

func contains(s, sub string) bool { return indexOf(s, sub) >= 0 }

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
