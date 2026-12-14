package ops

import (
	"strings"
	"testing"
)

const snapList = "tank/app@a\t100\t4096\t0\t-\n" +
	"tank/app@b\t200\t8192\t0\t-\n" +
	"tank/app@autosnap_1\t300\t1024\t1\t-\n" +
	"tank/app@c\t400\t2048\t0\ttank/klon\n"

func TestNewerThan(t *testing.T) {
	rows := parseSnapRows(snapList)
	if len(rows) != 4 || rows[3].clones != "tank/klon" || rows[0].clones != "" || rows[2].userrefs != 1 {
		t.Fatalf("baris: %+v", rows)
	}
	n, ok := newerThan(rows, "tank/app@b")
	if !ok || len(n) != 2 || n[0].name != "tank/app@autosnap_1" || n[1].name != "tank/app@c" {
		t.Fatalf("lebih baru dari b: %+v", n)
	}
	if n, ok := newerThan(rows, "tank/app@c"); !ok || len(n) != 0 {
		t.Fatalf("snapshot terbaru: %+v", n)
	}
	if _, ok := newerThan(rows, "tank/app@hilang"); ok {
		t.Fatal("snapshot yang tidak ada dianggap ada")
	}
}

func TestSystemMount(t *testing.T) {
	for _, mp := range []string{"/", "/var", "/usr", "/etc", "/boot", "/var/lib/docker", "/root"} {
		if !systemMount(mp) {
			t.Errorf("%s harus ditolak", mp)
		}
	}
	for _, mp := range []string{"/tank-main/prod/panoto", "/home", "/srv/stacks/x", "/var-data", "/opt"} {
		if systemMount(mp) {
			t.Errorf("%s bukan sistem", mp)
		}
	}
}

func TestRollbackOK(t *testing.T) {
	p := RollbackPlan{Newer: []string{"x@1", "x@2"}}
	if err := rollbackOK(p, 2); err != nil {
		t.Fatal(err)
	}
	// sanoid membuat snapshot baru setelah rencana ditampilkan
	if err := rollbackOK(p, 1); err == nil || !strings.Contains(err.Error(), "berubah") {
		t.Fatalf("jumlah berubah harus ditolak: %v", err)
	}
	p.Blocked = []string{"punya clone"}
	if err := rollbackOK(p, 2); err == nil {
		t.Fatal("rencana yang diblokir harus ditolak")
	}
}

func TestRollbackJobArgs(t *testing.T) {
	if !ValidJob(RollbackJob) {
		t.Fatal("job rollback belum terdaftar")
	}
	for _, a := range [][]string{nil, {"tank@x"}, {"tank@x", "-1"}, {"tank@x", "dua"}} {
		if err := runRollbackJob(a); err == nil {
			t.Errorf("argumen %v harus ditolak", a)
		}
	}
}
