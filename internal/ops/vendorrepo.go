package ops

// Repo vendor: repo APT resmi di luar Debian/Ubuntu (Docker, Tailscale).
//
// Daftar tertutup, bukan URL bebas: tiap repo punya sidik jari kunci yang
// ditulis di sini dan ditinjau tiap rilis. Kunci yang diunduh dicocokkan
// dengan sidik jari itu sebelum ditulis — HTTPS saja tidak cukup jadi akar
// kepercayaan, karena repo ini bisa memasang apa pun sebagai root.

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// VendorRepo: satu repo vendor. URL berisi {distro} (debian|ubuntu) dan
// {code} (codename dari /etc/os-release).
type VendorRepo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	KeyURL      string `json:"-"`
	URI         string `json:"uri"`
	Component   string `json:"-"`
	Fingerprint string `json:"fingerprint"`
	// Host: penanda repo ini sudah ada di sumber APT, walau ditulis orang
	// lain dengan nama berkas atau kunci lain (mis. skrip pasang vendor).
	Host string `json:"-"`
}

var VendorRepos = []VendorRepo{
	{
		ID: "docker", Name: "Docker",
		KeyURL:    "https://download.docker.com/linux/{distro}/gpg",
		URI:       "https://download.docker.com/linux/{distro}",
		Component: "stable",
		// docs.docker.com/engine/install/debian
		Fingerprint: "9DC858229FC7DD38854AE2D88D81803C0EBFCD88",
		Host:        "download.docker.com",
	},
	{
		ID: "tailscale", Name: "Tailscale",
		KeyURL:    "https://pkgs.tailscale.com/stable/{distro}/{code}.gpg",
		URI:       "https://pkgs.tailscale.com/stable/{distro}",
		Component: "main",
		// "Tailscale Inc. (Package repository signing key)", dicocokkan
		// dengan keyring yang dipasang skrip resmi di iss, 14 Des 2026.
		Fingerprint: "2596A99EAAB33821893C0A79458CA832957F5868",
		Host:        "pkgs.tailscale.com",
	},
}

// VendorRepoByID: nil kalau tidak ada di daftar.
func VendorRepoByID(id string) *VendorRepo {
	for i := range VendorRepos {
		if VendorRepos[i].ID == id {
			return &VendorRepos[i]
		}
	}
	return nil
}

// vendorRepoPresent: ada berkas sumber APT yang menyebut host repo ini.
func vendorRepoPresent(r VendorRepo) bool {
	files := []string{aptPath("etc/apt/sources.list")}
	for _, pat := range []string{"etc/apt/sources.list.d/*.list", "etc/apt/sources.list.d/*.sources"} {
		m, _ := filepath.Glob(aptPath(pat))
		files = append(files, m...)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			l = strings.TrimSpace(l)
			if !strings.HasPrefix(l, "#") && strings.Contains(l, r.Host) {
				return true
			}
		}
	}
	return false
}

var codenameRe = regexp.MustCompile(`^[a-z]+$`)

// addVendorRepo: unduh kunci, cocokkan sidik jari, tulis keyring dan
// berkas .sources. Tidak menjalankan apt update — pemanggil yang memutuskan.
func addVendorRepo(r VendorRepo, osr map[string]string) error {
	distro := "debian"
	if isUbuntu(osr) {
		distro = "ubuntu"
	}
	code := osr["VERSION_CODENAME"]
	if code == "" {
		code = osr["UBUNTU_CODENAME"]
	}
	if code == "" || !codenameRe.MatchString(code) {
		return fmt.Errorf("codename distro tidak terbaca dari /etc/os-release")
	}
	sub := strings.NewReplacer("{distro}", distro, "{code}", code)
	url := sub.Replace(r.KeyURL)
	step("mengunduh kunci repo " + r.Name + ": " + url)
	cl := &http.Client{Timeout: 30 * time.Second}
	resp, err := cl.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("repo %s belum menyediakan paket untuk %s %s", r.Name, distro, code)
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("unduh kunci: HTTP %d", resp.StatusCode)
	}
	key, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return err
	}
	fp, err := armoredFingerprint(key)
	if err != nil {
		return fmt.Errorf("kunci %s tidak terbaca: %w", r.Name, err)
	}
	if fp != r.Fingerprint {
		return fmt.Errorf("sidik jari kunci %s TIDAK cocok dengan kunci resmi %s %s — dibatalkan", fp, r.Name, r.Fingerprint)
	}
	fmt.Printf("sidik jari cocok: %s\n", fp)
	arch, err := exec.Command("dpkg", "--print-architecture").Output()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(aptPath("etc/apt/keyrings"), 0o755); err != nil {
		return err
	}
	keyring := "/etc/apt/keyrings/" + r.ID + ".asc"
	if err := writeAtomic(aptPath(keyring), key, 0o644); err != nil {
		return err
	}
	src := fmt.Sprintf("# Ditulis issboard.\nTypes: deb\nURIs: %s\nSuites: %s\nComponents: %s\nArchitectures: %s\nSigned-By: %s\n",
		sub.Replace(r.URI), code, r.Component, strings.TrimSpace(string(arch)), keyring)
	fmt.Print(src)
	return writeAtomic(aptPath("etc/apt/sources.list.d/"+r.ID+".sources"), []byte(src), 0o644)
}
