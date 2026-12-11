package ops

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestParseCleanOutputs(t *testing.T) {
	pk, freed := parseAutoremove(`NOTE: This is only a simulation!
Reading package lists...
The following packages will be REMOVED:
  libllvm18* linux-image-6.12.104+deb13-amd64*
0 upgraded, 0 newly installed, 2 to remove and 0 not upgraded.
After this operation, 498 MB disk space will be freed.
Purg libllvm18 [1:18.1.8-18]
Purg linux-image-6.12.104+deb13-amd64 [6.12.104-1]
`)
	if strings.Join(pk, ",") != "libllvm18,linux-image-6.12.104+deb13-amd64" || freed != 498_000_000 {
		t.Errorf("autoremove: %v %d", pk, freed)
	}

	rc, k := parseDpkg("ii  bash\nrc  snapd\nii  linux-image-6.12.9+deb13-amd64\nii  linux-image-6.12.121+deb13-amd64\nii  linux-image-amd64\nii  linux-image-6.12.113+deb13-amd64\nrc  linux-image-6.12.1+deb13-amd64\n")
	if strings.Join(rc, ",") != "snapd,linux-image-6.12.1+deb13-amd64" {
		t.Errorf("rc: %v", rc)
	}
	if strings.Join(k, ",") != "6.12.9+deb13-amd64,6.12.113+deb13-amd64,6.12.121+deb13-amd64" {
		t.Errorf("kernel tidak urut versi: %v", k)
	}

	if b := parseJournal("Archived and active journals take up 623.0M in the file system.\n"); b != 623<<20 {
		t.Errorf("journal: %d", b)
	}
}

func TestCleanStatusDanAksi(t *testing.T) {
	f, e := newFake()
	run := e.Run
	e.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		switch name {
		case "uname":
			run(ctx, name, args...)
			return "6.12.113+deb13-amd64\n", nil
		case "dpkg-query":
			run(ctx, name, args...)
			return "rc  snapd\nrc  -jahat\nii  linux-image-6.12.121+deb13-amd64\nii  linux-image-6.12.113+deb13-amd64\n", nil
		}
		return run(ctx, name, args...)
	}
	r := e.Handle(context.Background(), Request{Action: CleanStatus})
	var h HostClean
	if !r.OK || json.Unmarshal([]byte(r.Output), &h) != nil || !h.Kernel.Reboot {
		t.Fatalf("status: %+v %s", h, r.Error)
	}

	// Nama paket aneh dari dpkg → tolak, jangan jadikan argumen.
	if r := e.Handle(context.Background(), Request{Action: AptPurge}); r.OK {
		t.Error("paket berawalan '-' tidak ditolak")
	}

	if r := e.Handle(context.Background(), Request{Action: AptAutoremove}); !r.OK {
		t.Fatal(r.Error)
	}
	if !strings.Contains(f.last(), "--unit=issboard-clean-apt") || !strings.HasSuffix(f.last(), "apt-get -y autoremove --purge") {
		t.Errorf("autoremove: %s", f.last())
	}

	for _, v := range []int64{0, 1 << 20, 20 << 30} {
		if r := e.Handle(context.Background(), Request{Action: JournalVacuum, Value: v}); r.OK {
			t.Errorf("vacuum %d tidak ditolak", v)
		}
	}
	if r := e.Handle(context.Background(), Request{Action: JournalVacuum, Value: 200 << 20}); !r.OK ||
		!strings.HasSuffix(f.last(), "journalctl --vacuum-size=200M") {
		t.Errorf("vacuum: %s %s", f.last(), r.Error)
	}
}

func TestReboot(t *testing.T) {
	f, e := newFake()
	for _, m := range []int64{0, -5, RebootMaxMinutes + 1} {
		if r := e.Handle(context.Background(), Request{Action: RebootSchedule, Value: m}); r.OK {
			t.Errorf("menit %d tidak ditolak", m)
		}
	}
	if r := e.Handle(context.Background(), Request{Action: RebootSchedule, Value: 90}); !r.OK ||
		!strings.HasPrefix(f.last(), "shutdown -r +90 ") {
		t.Errorf("jadwal: %s %s", f.last(), r.Error)
	}
	if r := e.Handle(context.Background(), Request{Action: RebootCancel}); !r.OK || !strings.HasPrefix(f.last(), "shutdown -c") {
		t.Errorf("batal: %s", f.last())
	}
	// apt sedang jalan → tolak
	run := e.Run
	e.Run = func(ctx context.Context, name string, args ...string) (string, error) {
		if name == "systemctl" && args[0] == "is-active" {
			return "active\n", nil
		}
		return run(ctx, name, args...)
	}
	if r := e.Handle(context.Background(), Request{Action: RebootSchedule, Value: 5}); r.OK {
		t.Error("reboot saat apt jalan tidak ditolak")
	}
	at, mode := parseScheduled("USEC=1765454400000000\nWARN_WALL=1\nMODE=reboot\n")
	if at == nil || at.Unix() != 1765454400 || mode != "reboot" {
		t.Errorf("scheduled: %v %s", at, mode)
	}
}
