package backup

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// resticPalsu: tiap forget memotong ukuran repo; stats mengembalikannya.
func resticPalsu(t *testing.T, awal, potong, lantai int) (restic, string) {
	t.Helper()
	d := t.TempDir()
	st := filepath.Join(d, "ukuran")
	lg := filepath.Join(d, "log")
	if err := os.WriteFile(st, []byte(strings.TrimSpace(strconv.Itoa(awal))), 0o600); err != nil {
		t.Fatal(err)
	}
	sh := "#!/bin/sh\nn=$(cat " + st + ")\ncase \"$1\" in\n" +
		"forget) echo \"$@\" >> " + lg + "; n=$((n-" + strconv.Itoa(potong) + ")); [ $n -lt " + strconv.Itoa(lantai) + " ] && n=" + strconv.Itoa(lantai) + "; echo $n > " + st + ";;\n" +
		"stats) echo \"{\\\"total_size\\\":$n}\";;\nesac\n"
	bin := filepath.Join(d, "restic")
	if err := os.WriteFile(bin, []byte(sh), 0o700); err != nil {
		t.Fatal(err)
	}
	return restic{native: bin}, lg
}

func TestRetensiKuota(t *testing.T) {
	tg := Target{Name: "R2", Repo: "x", Password: "p", QuotaByte: 1000, LimitPct: 75}
	cases := []struct {
		awal, potong, lantai, forget int
		note                         string
	}{
		{500, 0, 0, 1, ""}, // jauh di bawah batas
		{800, 0, 0, len(retensiTangga), "tetap di atas"}, // forget tidak memotong apa pun
		{900, 100, 0, 2, "diperketat ke 7 harian, 4 mingguan, 6 bulanan"},
		{2000, 10, 1500, len(retensiTangga), "tetap di atas batas 75%"},
	}
	for _, c := range cases {
		rs, lg := resticPalsu(t, c.awal, c.potong, c.lantai)
		r := &runner{cfg: Config{Host: "h"}, rs: rs, log: io.Discard}
		note, err := r.retensi(tg)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(lg)
		n := strings.Count(string(b), "forget")
		if n != c.forget || (c.note == "") != (note == "") || !strings.Contains(note, c.note) {
			t.Fatalf("awal %d: forget %d (mau %d), note %q", c.awal, n, c.forget, note)
		}
		if !strings.Contains(string(b), "--group-by host,tags") {
			t.Fatal("tanpa --group-by")
		}
		if c.forget == len(retensiTangga) && !strings.Contains(string(b), "--keep-daily 3 --keep-weekly 0 --keep-monthly 0") {
			t.Fatal("anak tangga terakhir tidak sampai 3 harian")
		}
	}
}

func TestLimitDariEnv(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "backup.env")
	for env, want := range map[string]int{"": 75, "QUOTA_LIMIT_PCT='60'\n": 60, "QUOTA_LIMIT_PCT='99'\n": 75} {
		_ = os.WriteFile(p, []byte(env), 0o600)
		c, err := Load(p)
		if err != nil {
			t.Fatal(err)
		}
		if c.Targets[0].LimitPct != want || c.Targets[0].LimitByte() != int64(10e9)/100*int64(want) {
			t.Fatalf("%q → %d", env, c.Targets[0].LimitPct)
		}
	}
}

func TestGoogleDriveLewatHost(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "backup.env")
	_ = os.WriteFile(p, []byte("RESTIC_MODE='docker'\nGD_REPOSITORY='rclone:issboard-gd:x'\nGD_PASSWORD='p'\nR2_REPOSITORY='s3:x'\nR2_PASSWORD='p'\n"), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	gd, r2 := *c.TargetNamed("GD"), *c.TargetNamed("R2")
	if gd.Rclone != RcloneConf || gd.QuotaByte != 15e9 || r2.Rclone != "" {
		t.Fatalf("%+v", gd)
	}
	rs := restic{cfg: c, host: "/usr/bin/restic"}
	if rs.forT(gd).native != "/usr/bin/restic" || rs.forT(r2).native != "" {
		t.Fatal("GD harus lewat host, R2 tetap Docker")
	}
	if !strings.Contains(strings.Join(gd.env("/c"), "\n"), "RCLONE_CONFIG="+RcloneConf) {
		t.Fatal("tanpa RCLONE_CONFIG")
	}
	if err := (restic{}).errHostTools(gd); err == nil || !strings.Contains(err.Error(), "restic") {
		t.Fatalf("alat host: %v", err)
	}
	c.TargetNamed("B2").Repo, c.TargetNamed("B2").Password = "s3:y", "p"
	for m, want := range map[time.Month]string{1: "R2", 2: "B2", 3: "GD", 4: "R2"} {
		if got := ujiAuto(c, m); got != want {
			t.Errorf("bulan %d: %s, mau %s", m, got, want)
		}
	}
}

func TestDriveErrDanKuotaOtomatis(t *testing.T) {
	err := driveErr(fmt.Errorf(`couldn't fetch token: invalid_grant: maybe token expired?`))
	if !strings.Contains(err.Error(), "tempel token baru") {
		t.Fatal(err)
	}
	if e := driveErr(fmt.Errorf("network down")); e.Error() != "network down" {
		t.Fatal(e)
	}
	d := t.TempDir()
	p := filepath.Join(d, "backup.env")
	for env, auto := range map[string]bool{"GD_REPOSITORY='rclone:issboard-gd:x'\n": true, "GD_REPOSITORY='rclone:issboard-gd:x'\nGD_QUOTA_GB='100'\n": false} {
		_ = os.WriteFile(p, []byte(env), 0o600)
		c, _ := Load(p)
		if c.TargetNamed("GD").QuotaAuto != auto || c.TargetNamed("R2").QuotaAuto {
			t.Errorf("%q: auto %v", env, c.TargetNamed("GD").QuotaAuto)
		}
	}
}
