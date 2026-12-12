package collector

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSecureBoot(t *testing.T) {
	root := t.TempDir()
	if got := SecureBoot(root); got != "off" {
		t.Fatalf("tanpa EFI: %q", got)
	}
	p := filepath.Join(root, secureBootVar)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if got := SecureBoot(root); got != "off" {
		t.Fatalf("EFI tanpa variabel: %q", got)
	}
	os.WriteFile(p, []byte{6, 0, 0, 0, 1}, 0o644)
	if got := SecureBoot(root); got != "on" {
		t.Fatalf("nyala: %q", got)
	}
	os.WriteFile(p, []byte{6, 0, 0, 0, 0}, 0o644)
	if got := SecureBoot(root); got != "off" {
		t.Fatalf("mati: %q", got)
	}
	os.WriteFile(p, []byte{6}, 0o644)
	if got := SecureBoot(root); got != "" {
		t.Fatalf("rusak: %q", got)
	}

	os.MkdirAll(filepath.Join(root, "etc"), 0o755)
	os.WriteFile(filepath.Join(root, "etc/os-release"), []byte("ID=debian\n"), 0o644)
	if SignedZFS(root) {
		t.Fatal("debian bukan modul bertanda tangan")
	}
	os.WriteFile(filepath.Join(root, "etc/os-release"), []byte("ID=pop\nID_LIKE=\"ubuntu debian\"\n"), 0o644)
	if !SignedZFS(root) {
		t.Fatal("turunan ubuntu")
	}
}
