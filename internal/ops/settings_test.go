package ops

import "testing"

func TestValidWatchDir(t *testing.T) {
	for _, ok := range []string{"/srv", "/var/lib/docker", "/home/admin", "/kolam/data"} {
		if err := ValidWatchDir(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "/", "srv", "/srv/", "/srv/../etc", "/proc", "/sys/fs", "/run/x", "/dev"} {
		if ValidWatchDir(bad) == nil {
			t.Errorf("lolos: %q", bad)
		}
	}
	if ValidateSetting("watch_dirs", "/srv, /home") != nil || ValidateSetting("watch_dirs", "/srv, /proc") == nil {
		t.Fatal("watch_dirs")
	}
}
