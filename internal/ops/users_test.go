package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidUser(t *testing.T) {
	for _, ok := range []string{"admin", "edi", "ops-1", "_svc"} {
		if ValidUnixName(ok) != nil {
			t.Errorf("%s ditolak", ok)
		}
	}
	for _, bad := range []string{"", "Root", "root", "issboard", "1abc", "a b", "a;rm", strings.Repeat("a", 33), "-x"} {
		if ValidUnixName(bad) == nil {
			t.Errorf("lolos: %q", bad)
		}
	}
	if ValidUserPassword("pendek") == nil || ValidUserPassword("cukup-panjang\nroot") == nil || ValidUserPassword("cukup-panjang:boleh") != nil {
		t.Fatal("kata sandi")
	}
}

func TestSudoTerakhirDitolak(t *testing.T) {
	dir := t.TempDir()
	oldP, oldG := PasswdFile, GroupFile
	PasswdFile, GroupFile = filepath.Join(dir, "passwd"), filepath.Join(dir, "group")
	defer func() { PasswdFile, GroupFile = oldP, oldG }()
	os.WriteFile(PasswdFile, []byte("root:x:0:0::/root:/bin/bash\nedi:x:1000:1000::/home/edi:/bin/bash\nana:x:1001:1001::/home/ana:/bin/bash\n"), 0o644)
	os.WriteFile(GroupFile, []byte("root:x:0:\nsudo:x:27:edi\n"), 0o644)
	_, e := newFake()
	ctx := context.Background()
	if _, err := e.sysSudo(ctx, Request{Target: "edi", Name: "off"}); err == nil || !strings.Contains(err.Error(), "satu-satunya") {
		t.Fatalf("sudo terakhir dicabut: %v", err)
	}
	for _, r := range []Request{{Target: "root", Name: "off"}, {Target: "nobody", Name: "on"}, {Target: "ana", Name: "mungkin"}} {
		if _, err := e.sysSudo(ctx, r); err == nil {
			t.Errorf("lolos: %+v", r)
		}
	}
	if _, err := e.sysSudo(ctx, Request{Target: "ana", Name: "on"}); err != nil {
		t.Fatalf("ana jadi admin: %v", err)
	}
	// pengguna baru: nama yang ada / kata sandi pendek / kunci rusak ditolak sebelum apa pun ditulis
	for _, r := range []Request{
		{Target: "edi", Secret: "kata-sandi-cukup", Name: "nosudo"},
		{Target: "baru", Secret: "pendek", Name: "nosudo"},
		{Target: "baru", Secret: "kata-sandi-cukup", Name: "nosudo", Props: map[string]string{"key": "bukan kunci"}},
	} {
		if _, err := e.sysUserAdd(ctx, r); err == nil {
			t.Errorf("lolos: %+v", r)
		}
	}
}
