package ops

import (
	"context"
	"reflect"
	"testing"
)

func TestParseSwaps(t *testing.T) {
	src := "Filename\t\t\t\tType\t\tSize\t\tUsed\t\tPriority\n" +
		"/dev/zram0                              partition\t4194300\t\t0\t\t100\n" +
		"/swapfile                               file\t\t2097148\t\t1024\t\t-2\n"
	got := ParseSwaps(src)
	if len(got) != 2 || got[0].Kind != "zram" || got[1].Kind != "file" || got[1].Used != 1024*1024 || got[1].Prio != -2 {
		t.Fatalf("%+v", got)
	}
	if len(ParseSwaps("Filename Type Size Used Priority\n")) != 0 {
		t.Fatal("tanpa swap harus kosong")
	}
}

func TestFstabSwap(t *testing.T) {
	src := "UUID=abc / ext4 errors=remount-ro 0 1\n#/swapfile none swap sw 0 0\n"
	if FstabHasSwap(src, "/swapfile") {
		t.Fatal("baris berkomentar dianggap aktif")
	}
	out, ch := AddFstabSwap(src, "/swapfile")
	if !ch || !FstabHasSwap(out, "/swapfile") {
		t.Fatalf("tidak ditambah:\n%s", out)
	}
	if _, ch := AddFstabSwap(out, "/swapfile"); ch {
		t.Fatal("ditambah dua kali")
	}
	back, ch := RemoveFstabSwap(out+"/dev/sdb2 none swap sw 0 0\n", "/swapfile")
	if !ch || FstabHasSwap(back, "/swapfile") || !FstabHasSwap(back, "/dev/sdb2") {
		t.Fatalf("hapus salah:\n%s", back)
	}
	if back[:len(src)] != src {
		t.Fatalf("baris lain berubah:\n%s", back)
	}
}

func TestEnableLocaleGen(t *testing.T) {
	src := "# en_US.UTF-8 UTF-8\n#  id_ID.UTF-8 UTF-8\nen_GB.UTF-8 UTF-8\n"
	out, ch := EnableLocaleGen(src, "id_ID.UTF-8")
	if !ch || out != "# en_US.UTF-8 UTF-8\nid_ID.UTF-8 UTF-8\nen_GB.UTF-8 UTF-8\n" {
		t.Fatalf("%q", out)
	}
	if _, ch := EnableLocaleGen(out, "en_GB.UTF-8"); ch {
		t.Fatal("yang sudah aktif diubah")
	}
	out, ch = EnableLocaleGen("", "ms_MY.UTF-8")
	if !ch || out != "ms_MY.UTF-8 UTF-8\n" {
		t.Fatalf("%q", out)
	}
}

func TestLocaleList(t *testing.T) {
	sup := ParseSupported("id_ID.UTF-8 UTF-8\nid_ID ISO-8859-1\nen_US.UTF-8 UTF-8\nsr_RS.UTF-8@latin UTF-8\nbad;x.UTF-8 UTF-8\n")
	if !reflect.DeepEqual(sup, []string{"C.UTF-8", "en_US.UTF-8", "id_ID.UTF-8", "sr_RS.UTF-8@latin"}) {
		t.Fatalf("%v", sup)
	}
	gen := GeneratedUTF8("C\nC.utf8\nPOSIX\nid_ID.utf8\nen_US\nsr_RS.utf8@latin\n")
	if !reflect.DeepEqual(gen, []string{"C.UTF-8", "id_ID.UTF-8", "sr_RS.UTF-8@latin"}) {
		t.Fatalf("%v", gen)
	}
	for _, bad := range []string{"", "id_ID", "id_ID.UTF-8 UTF-8", "../x.UTF-8", "ID_id.UTF-8", "id_ID.UTF-8;reboot"} {
		if ValidLocale(bad) {
			t.Errorf("lolos: %q", bad)
		}
	}
}

func TestSwapFileWhy(t *testing.T) {
	if swapFileWhy("ext4") != "" || swapFileWhy("xfs") != "" {
		t.Fatal("ext4/xfs harus boleh")
	}
	for _, fs := range []string{"zfs", "btrfs", "tmpfs", ""} {
		if swapFileWhy(fs) == "" {
			t.Errorf("%s harus ditolak", fs)
		}
	}
}

func TestSwapLocaleDisaring(t *testing.T) {
	_, e := newFake()
	ctx := context.Background()
	for _, r := range []Request{
		{Action: SysSwap, Target: "file", Name: "0"},
		{Action: SysSwap, Target: "file", Name: "65"},
		{Action: SysSwap, Target: "file", Name: "4; reboot"},
		{Action: SysSwap, Target: "file", Name: "off"}, // tidak ada swapfile
		{Action: SysSwap, Target: "zram", Name: "mungkin"},
		{Action: SysSwap, Target: "zram", Name: "off"}, // bukan milik issboard
		{Action: SysSwap, Target: "partisi", Name: "on"},
		{Action: SysLocale, Target: "id_ID.UTF-8", Name: "hapus"},
		{Action: SysLocale, Target: "xx_YY.UTF-8", Name: "add"},
		{Action: SysLocale, Target: "../etc", Name: "add"},
	} {
		if e.Handle(ctx, r).OK {
			t.Errorf("lolos: %+v", r)
		}
	}
}
