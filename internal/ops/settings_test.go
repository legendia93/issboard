package ops

import (
	"testing"

	"github.com/legendia93/issboard/internal/auth"
)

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

func TestAuthTOTP(t *testing.T) {
	old := AuthFile
	AuthFile = t.TempDir() + "/auth"
	defer func() { AuthFile = old }()
	c := auth.Credentials{User: "admin", Hash: "x", Secret: auth.NewSecret()}
	if err := auth.Save(AuthFile, c, -1); err != nil {
		t.Fatal(err)
	}
	sec := auth.EncodeTOTP(auth.NewTOTPSecret())
	if _, err := authTOTP(Request{Name: "on", Secret: "bukan base32!"}); err == nil {
		t.Fatal("rahasia rusak diterima")
	}
	if _, err := authTOTP(Request{Name: "on", Secret: sec}); err != nil {
		t.Fatal(err)
	}
	got, _ := auth.Load(AuthFile)
	if auth.EncodeTOTP(got.TOTP) != sec || got.Hash != "x" || string(got.Secret) != string(c.Secret) {
		t.Fatalf("berkas berubah lebih dari TOTP: %+v", got)
	}
	authTOTP(Request{Name: "off"})
	if got, _ := auth.Load(AuthFile); got.TOTPEnabled() {
		t.Fatal("tidak mati")
	}
}
