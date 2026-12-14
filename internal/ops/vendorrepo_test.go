package ops

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func TestVendorReposSah(t *testing.T) {
	fpRe := regexp.MustCompile(`^[0-9A-F]{40}$`)
	seen := map[string]bool{}
	for _, r := range VendorRepos {
		if seen[r.ID] || !codenameRe.MatchString(r.ID) {
			t.Errorf("id repo %q dobel atau tidak sah", r.ID)
		}
		seen[r.ID] = true
		if !fpRe.MatchString(r.Fingerprint) {
			t.Errorf("%s: sidik jari harus 40 heksa huruf besar", r.ID)
		}
		for _, u := range []string{r.KeyURL, r.URI} {
			if len(u) < 9 || u[:8] != "https://" {
				t.Errorf("%s: %q harus https", r.ID, u)
			}
		}
		if r.Host == "" || r.Component == "" {
			t.Errorf("%s: host/komponen kosong", r.ID)
		}
	}
	if VendorRepoByID("tailscale") == nil || VendorRepoByID("docker") == nil || VendorRepoByID("x") != nil {
		t.Error("VendorRepoByID salah")
	}
}

func TestVendorRepoPresent(t *testing.T) {
	old := AptRoot
	AptRoot = t.TempDir()
	defer func() { AptRoot = old }()
	d := filepath.Join(AptRoot, "etc/apt/sources.list.d")
	os.MkdirAll(d, 0o755)
	ts := *VendorRepoByID("tailscale")
	if vendorRepoPresent(ts) {
		t.Fatal("belum ada berkas, tapi terbaca ada")
	}
	// Baris yang dikomentari tidak dihitung.
	os.WriteFile(filepath.Join(d, "x.list"), []byte("# deb https://pkgs.tailscale.com/stable/debian trixie main\n"), 0o644)
	if vendorRepoPresent(ts) {
		t.Fatal("baris komentar terhitung")
	}
	// Ditulis skrip resmi Tailscale (seperti di iss).
	os.WriteFile(filepath.Join(d, "tailscale.list"), []byte("deb [signed-by=/usr/share/keyrings/tailscale-archive-keyring.gpg] https://pkgs.tailscale.com/stable/debian trixie main\n"), 0o644)
	if !vendorRepoPresent(ts) {
		t.Fatal("repo dari skrip resmi tidak dikenali")
	}
	if vendorRepoPresent(*VendorRepoByID("docker")) {
		t.Fatal("repo lain ikut terbaca")
	}
}
