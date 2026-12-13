package catalog

// Rak App (fase 12B): templat compose pilihan. Tiap app dipasang sebagai
// stack Docker biasa — satu atau beberapa container — dan sesudahnya bisa
// diperbarui, dilihat log, disunting, atau dilepas seperti stack lain.
// Katalog hanya cara membuatnya.
//
// Sumber tiap templat: contoh compose / instalasi Docker resmi proyeknya
// (tertulis di kepala compose.yaml), dengan versi image dipin dan port
// diambil dari .env. Tag image diperiksa ada di registry saat ditambahkan.

import (
	"crypto/rand"
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/legendia93/issboard/internal/ops"
)

//go:embed apps
var appFS embed.FS

// Port: satu port host. Env kosong = port tetap (DNS 53, jaringan host, …)
// — tidak bisa diubah di formulir, tapi tetap dicek bentrok.
type Port struct {
	Env   string `json:"env,omitempty"`
	Port  int    `json:"port"`
	Proto string `json:"proto"` // tcp | udp | tcp+udp
	Label Text   `json:"label"`
	// Web: port antarmuka web — tautan "Buka" sesudah dipasang.
	Web bool `json:"web,omitempty"`
	// HTTPS: antarmukanya https (sertifikat buatan sendiri), bukan http.
	HTTPS bool `json:"https,omitempty"`
}

// Input: isian formulir pasang yang masuk ke .env sebagai {{ENV}} — mis.
// token tunnel Cloudflare. Secret: tidak pernah dikembalikan ke peramban
// dan tidak dicatat; nilainya hanya lewat sekali ke helper.
type Input struct {
	Env    string `json:"env"`
	Label  Text   `json:"label"`
	Hint   Text   `json:"hint"`
	Secret bool   `json:"secret,omitempty"`
	// Pattern: bentuk nilai yang diterima (regexp penuh).
	Pattern string `json:"-"`
}

// App: satu kartu rak App. Version = tag image yang dipin di templat.
type App struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Cat     string `json:"cat"`
	Desc    Text   `json:"desc"`
	More    Text   `json:"more"`
	Version string `json:"version"`
	Ports   []Port `json:"ports"`
	// Subs: folder data di dalam stack — dataset anak bila di pool
	// ("postgres:16K" = recordsize 16K untuk database).
	Subs []string `json:"subs"`
	// Notes: hal yang harus diketahui sebelum memasang.
	Notes []Text `json:"notes,omitempty"`
	// Login: cara masuk pertama kali.
	Login Text `json:"login"`
	// Release: catatan rilis versi ini — dibaca sebelum Perbarui.
	Release string `json:"release"`
	// Source: asal templat (contoh compose resmi).
	Source string `json:"source"`
	Size   string `json:"size,omitempty"`

	// Diisi dari compose.yaml saat paket dimuat — selalu cocok dengan
	// templatnya: container yang dibuat, dan hak istimewa yang diminta.
	Services   []string `json:"services"`
	HostNet    bool     `json:"host_net,omitempty"`
	Privileged bool     `json:"privileged,omitempty"`
	// NeedsHost: templat memakai alamat host (domain tepercaya dsb.).
	NeedsHost bool `json:"needs_host,omitempty"`
	// Logo: apps/<id>/logo.svg atau logo.png ada (lihat apps/LOGO.md),
	// disajikan /api/v1/catalog/logo/<id>.
	Logo bool `json:"logo,omitempty"`
	// Images: repo image milik app sendiri (yang tag-nya {{VERSION}} di
	// templat) — untuk mengenali app yang dipasang di luar katalog. Own:
	// repo → tag versi katalog ("35.0.4-apache"), tujuan pembaruan manual.
	Images []string          `json:"-"`
	Own    map[string]string `json:"-"`
	// Checks: diperiksa sebelum memperbarui app yang dipasang manual.
	Checks []UpgradeCheck `json:"-"`
	// MajorStep: hanya boleh naik satu versi mayor sekali jalan (Nextcloud).
	MajorStep bool `json:"major_step,omitempty"`
	// Upgrade: panduan resmi untuk lompat versi mayor.
	Upgrade string `json:"upgrade,omitempty"`
	// DockerSock: templat memasang socket Docker (Portainer) — siapa pun
	// yang masuk ke app itu setara root di host. Harus dinyatakan di sini;
	// tes menolak docker.sock di templat lain.
	DockerSock bool `json:"docker_sock,omitempty"`
	// Inputs: isian wajib di formulir pasang (lihat Input).
	Inputs []Input `json:"inputs,omitempty"`
}

var AppCategories = []Category{
	{"media", Text{"Foto & media", "Photos & media"}},
	{"files", Text{"Berkas & dokumen", "Files & documents"}},
	{"network", Text{"Jaringan & DNS", "Network & DNS"}},
	{"monitor", Text{"Pemantauan & dasbor", "Monitoring & dashboards"}},
	{"security", Text{"Keamanan", "Security"}},
	{"home", Text{"Rumah", "Home"}},
	{"dev", Text{"Pengembang", "Developer"}},
}

func web(env string, port int) Port {
	return Port{Env: env, Port: port, Proto: "tcp", Label: Text{"web", "web"}, Web: true}
}

var dns53 = Port{Port: 53, Proto: "tcp+udp", Label: Text{"DNS", "DNS"}}

var adminFromEnv = func(key string) Text {
	return Text{"Akun admin dibuat otomatis: pengguna admin, kata sandinya " + key + " di .env stack (Stack → .env).",
		"An admin account is created automatically: user admin, password " + key + " in the stack's .env (Stack → .env)."}
}

var wizard = Text{"Buka alamatnya; halaman penyiapan pertama meminta Anda membuat akun admin.", "Open its address; the first-run page asks you to create an admin account."}

// Apps: rak App. Immich dan Vaultwarden dipilih pemilik 13 Desember 2026;
// sisanya app homelab populer yang ditambahkan hari yang sama.
var Apps = []App{
	{ID: "immich", Name: "Immich", Cat: "media", Version: "v3.4.2", Size: "± 3 GB",
		Upgrade: "https://immich.app/blog/v3-migration",
		// Dari panduan migrasi v3 (immich.app/blog/v3-migration).
		Checks: []UpgradeCheck{
			{Major: 3, Env: "DB_VECTOR_EXTENSION", Value: "pgvecto.rs", Block: true,
				Msg: Text{"v3 tidak mendukung pgvecto.rs lagi — pindah ke VectorChord dulu (docs.immich.app/install/upgrading).", "v3 no longer supports pgvecto.rs — migrate to VectorChord first (docs.immich.app/install/upgrading)."}},
			{Major: 3, ImageHas: "pgvecto-rs", Block: true,
				Msg: Text{"Database memakai image pgvecto-rs, yang tidak didukung v3 — pindah ke image VectorChord dulu.", "The database uses a pgvecto-rs image, which v3 does not support — move to a VectorChord image first."}},
			{Major: 3, Env: "MACHINE_LEARNING_PRELOAD__CLIP",
				Msg: Text{"MACHINE_LEARNING_PRELOAD__CLIP dihapus di v3: ganti dengan …__CLIP__TEXTUAL dan …__CLIP__VISUAL.", "MACHINE_LEARNING_PRELOAD__CLIP is removed in v3: use …__CLIP__TEXTUAL and …__CLIP__VISUAL."}},
			{Major: 3, Env: "MACHINE_LEARNING_PRELOAD__FACIAL_RECOGNITION",
				Msg: Text{"MACHINE_LEARNING_PRELOAD__FACIAL_RECOGNITION dihapus di v3: ganti dengan …__DETECTION dan …__RECOGNITION.", "MACHINE_LEARNING_PRELOAD__FACIAL_RECOGNITION is removed in v3: use …__DETECTION and …__RECOGNITION."}},
			{Major: 3, Env: "IMMICH_MACHINE_LEARNING_PING_TIMEOUT",
				Msg: Text{"IMMICH_MACHINE_LEARNING_PING_TIMEOUT dihapus di v3: atur lewat Admin → Machine learning.", "IMMICH_MACHINE_LEARNING_PING_TIMEOUT is removed in v3: set it under Admin → Machine learning."}},
		},
		Ports: []Port{web("APP_PORT", 2283)}, Subs: []string{"library:1M", "postgres:16K"},
		Release: "https://github.com/immich-app/immich/releases/tag/v3.4.2",
		Source:  "https://github.com/immich-app/immich/releases/download/v3.4.2/docker-compose.yml",
		Desc:    Text{"Galeri foto dan video pribadi, pengganti Google Photos.", "Self-hosted photo and video library, a Google Photos alternative."},
		More: Text{"Backup otomatis dari HP (aplikasi Immich), pencarian wajah dan isi foto, album bersama. Foto disimpan di dataset library, database di dataset postgres (recordsize 16K).",
			"Automatic backup from phones (Immich app), face and content search, shared albums. Photos live in the library dataset, the database in the postgres dataset (recordsize 16K)."},
		Notes: []Text{{"Butuh RAM minimal 4 GB (6 GB lebih nyaman) — pencarian wajah dan isi foto berjalan di server.", "Needs at least 4 GB of RAM (6 GB is more comfortable) — face and content search run on the server."}},
		Login: wizard},
	{ID: "jellyfin", Name: "Jellyfin", Cat: "media", Version: "12.4", Size: "± 1 GB",
		Upgrade: "https://github.com/jellyfin/jellyfin/releases/tag/v12.0",
		// Dari "Notes on Updating" rilis 12.0: 10.10.7 dan 10.11.x boleh
		// langsung; database berubah dan tidak bisa turun tanpa restore penuh
		// (snapshot sebelum pembaruan menutup itu).
		Checks: []UpgradeCheck{
			{Major: 12, Msg: Text{"Hapus plugin non-bawaan sebelum memperbarui (Dasbor → Plugin); pasang lagi sesudahnya, dan pastikan repo plugin kembali ke yang stabil.", "Remove non-built-in plugins before updating (Dashboard → Plugins); reinstall them afterwards, and make sure the plugin repository is back on stable."}},
			{Major: 12, Msg: Text{"Nama pengguna yang hanya beda huruf besar/kecil harus dibetulkan dulu — 12 menyimpannya dengan indeks unik.", "Usernames that differ only by letter case must be fixed first — 12 stores them with a unique index."}},
			{Major: 12, Msg: Text{"Sesudah pembaruan wajib pindai ulang seluruh pustaka (Dasbor → Pustaka → Pindai). Pindaian pertama lama.", "After updating, a full library scan is required (Dashboard → Libraries → Scan). The first scan takes a while."}},
			{Major: 12, Msg: Text{"Klien lama yang memakai alamat /emby/* berhenti bekerja; perbarui aplikasi Jellyfin di TV/HP.", "Old clients using /emby/* addresses stop working; update the Jellyfin apps on TVs and phones."}},
		},
		Ports:   []Port{web("APP_PORT", 8096), {Port: 7359, Proto: "udp", Label: Text{"penemuan lokal", "local discovery"}}},
		Subs:    []string{"config", "cache", "media:1M"},
		Release: "https://github.com/jellyfin/jellyfin/releases/tag/v12.4",
		Source:  "https://jellyfin.org/docs/general/installation/container",
		Desc:    Text{"Server film, serial, dan musik untuk TV, HP, dan peramban.", "Movie, TV and music server for TVs, phones and browsers."},
		More: Text{"Pengganti Plex tanpa akun awan. Taruh media di dataset media, atau tambahkan folder media yang sudah ada di compose (Stack → sunting).",
			"A Plex alternative without a cloud account. Put media in the media dataset, or add your existing media folders to the compose file (Stack → edit)."},
		Login: wizard},
	{ID: "navidrome", Name: "Navidrome", Cat: "media", Version: "0.65.0", Size: "± 100 MB",
		Ports: []Port{web("APP_PORT", 4533)}, Subs: []string{"data", "music:1M"},
		Release: "https://github.com/navidrome/navidrome/releases/tag/v0.65.0",
		Source:  "https://www.navidrome.org/docs/installation/docker/",
		Desc:    Text{"Server streaming musik pribadi, cocok dengan aplikasi Subsonic.", "Personal music streaming server, works with Subsonic apps."},
		More:    Text{"Koleksi musik dibaca dari dataset music (hanya baca).", "Your music collection is read from the music dataset (read-only)."},
		Login:   wizard},
	{ID: "audiobookshelf", Name: "Audiobookshelf", Cat: "media", Version: "2.39.0", Size: "± 300 MB",
		Ports: []Port{web("APP_PORT", 13378)}, Subs: []string{"audiobooks:1M", "podcasts:1M", "metadata", "config"},
		Release: "https://github.com/advplyr/audiobookshelf/releases/tag/v2.39.0",
		Source:  "https://github.com/advplyr/audiobookshelf/blob/v2.39.0/docker-compose.yml",
		Desc:    Text{"Server buku audio dan podcast, dengan aplikasi HP.", "Audiobook and podcast server, with phone apps."},
		More:    Text{"Melanjutkan posisi dengar antar-perangkat, mengunduh podcast otomatis.", "Keeps your listening position across devices and downloads podcasts automatically."},
		Login:   wizard},
	{ID: "nextcloud", Name: "Nextcloud", Cat: "files", Version: "35.0.4", Size: "± 1.5 GB",
		MajorStep: true, Upgrade: "https://docs.nextcloud.com/server/latest/admin_manual/maintenance/upgrade.html",
		Ports: []Port{web("APP_PORT", 8080)}, Subs: []string{"html", "postgres:16K"},
		Release: "https://github.com/nextcloud/server/releases/tag/v35.0.4",
		Source:  "https://github.com/nextcloud/docker#auto-configuration-via-environment-variables",
		Desc:    Text{"Awan pribadi: berkas, kalender, kontak, dan kolaborasi.", "Personal cloud: files, calendar, contacts and collaboration."},
		More: Text{"Dipasang otomatis dengan PostgreSQL, Redis, dan container cron untuk tugas latar. Berkas pengguna di dataset html.",
			"Installed automatically with PostgreSQL, Redis and a cron container for background jobs. User files live in the html dataset."},
		Notes: []Text{{"Untuk diakses dari luar rumah, pasang di belakang reverse proxy HTTPS dan tambahkan domainnya ke TRUSTED_DOMAINS di .env.", "To reach it from outside your home, put it behind an HTTPS reverse proxy and add the domain to TRUSTED_DOMAINS in .env."}},
		Login: adminFromEnv("ADMIN_PASSWORD")},
	{ID: "paperless", Name: "Paperless-ngx", Cat: "files", Version: "3.6.0", Size: "± 1.5 GB",
		Ports: []Port{web("APP_PORT", 8000)}, Subs: []string{"data", "media:1M", "consume", "export", "postgres:16K"},
		Release: "https://github.com/paperless-ngx/paperless-ngx/releases/tag/v3.6.0",
		Source:  "https://github.com/paperless-ngx/paperless-ngx/blob/v3.6.0/docker/compose/docker-compose.postgres.yml",
		Desc:    Text{"Arsip dokumen: pindai, OCR, cari, dan beri label.", "Document archive: scan, OCR, search and tag."},
		More: Text{"Berkas yang ditaruh di dataset consume dipindai otomatis. OCR bahasa Indonesia + Inggris sudah disetel.",
			"Files dropped into the consume dataset are processed automatically. Indonesian + English OCR is preconfigured."},
		Login: adminFromEnv("PAPERLESS_ADMIN_PASSWORD")},
	{ID: "opencloud", Name: "OpenCloud", Cat: "files", Version: "9.1.2", Size: "± 300 MB",
		Ports: []Port{{Env: "APP_PORT", Port: 9200, Proto: "tcp", Label: Text{"web", "web"}, Web: true, HTTPS: true}},
		// Image berjalan sebagai uid 1000: folder datanya dibuat milik uid itu.
		Subs:    []string{"config@1000", "data:1M@1000"},
		Release: "https://github.com/opencloud-eu/opencloud/releases/tag/v9.1.2",
		Source:  "https://github.com/opencloud-eu/opencloud-compose/tree/stable-9.1",
		Desc:    Text{"Awan berkas pribadi yang ringan, penerus ownCloud Infinite Scale.", "Lightweight personal file cloud, the successor of ownCloud Infinite Scale."},
		More: Text{"Satu container tanpa database terpisah: berkas dan metadata di dataset data, konfigurasi di dataset config. Aplikasi desktop dan HP tersedia.",
			"One container with no separate database: files and metadata in the data dataset, configuration in the config dataset. Desktop and phone apps are available."},
		Notes: []Text{
			{"Login terikat ke alamat OC_URL di .env (bawaan https://<alamat-ini>:<port>, sertifikat buatan sendiri — peramban akan memperingatkan). Buka OpenCloud persis lewat alamat itu.", "Sign-in is tied to OC_URL in .env (by default https://<this-address>:<port>, self-signed certificate — the browser will warn). Open OpenCloud at exactly that address."},
			{"Untuk domain sendiri di belakang reverse proxy atau Cloudflare Tunnel: ubah OC_URL, PROXY_TLS=false, OC_INSECURE=false di .env, lalu jalankan ulang stack.", "For your own domain behind a reverse proxy or Cloudflare Tunnel: change OC_URL, PROXY_TLS=false and OC_INSECURE=false in .env, then restart the stack."},
		},
		Login: adminFromEnv("IDM_ADMIN_PASSWORD")},
	{ID: "syncthing", Name: "Syncthing", Cat: "files", Version: "2.2.0", Size: "± 50 MB",
		Ports: []Port{
			{Port: 8384, Proto: "tcp", Label: Text{"web", "web"}, Web: true},
			{Port: 22000, Proto: "tcp+udp", Label: Text{"sinkron", "sync"}},
			{Port: 21027, Proto: "udp", Label: Text{"penemuan lokal", "local discovery"}},
		},
		Subs:    []string{"data"},
		Release: "https://github.com/syncthing/syncthing/releases/tag/v2.2.0",
		Source:  "https://github.com/syncthing/syncthing/blob/v2.2.0/README-Docker.md",
		Desc:    Text{"Sinkronkan folder antar-perangkat tanpa awan.", "Sync folders between devices without a cloud."},
		More:    Text{"Langsung antar-perangkat, terenkripsi. Folder yang disinkron ada di dataset data.", "Device to device, encrypted. Synced folders live in the data dataset."},
		Notes:   []Text{{"Antarmuka web terbuka tanpa kata sandi sampai Anda mengaturnya (Actions → Settings → GUI) — lakukan segera.", "The web interface has no password until you set one (Actions → Settings → GUI) — do it right away."}},
		Login:   Text{"Buka alamatnya, lalu atur kata sandi GUI.", "Open its address, then set a GUI password."}},
	{ID: "pihole", Name: "Pi-hole", Cat: "network", Version: "2026.11.0", Size: "± 100 MB",
		Ports: []Port{dns53, web("APP_PORT", 8053)}, Subs: []string{"etc-pihole"},
		Release: "https://github.com/pi-hole/docker-pi-hole/releases/tag/2026.11.0",
		Source:  "https://github.com/pi-hole/docker-pi-hole#quick-start",
		Desc:    Text{"Pemblokir iklan dan pelacak untuk seluruh jaringan rumah (DNS).", "Network-wide ad and tracker blocker (DNS)."},
		More: Text{"Arahkan DNS router ke alamat server ini; semua perangkat ikut terlindungi. Antarmuka web di /admin.",
			"Point your router's DNS at this server; every device is covered. The web interface is at /admin."},
		Notes: []Text{{"Memakai port 53. Bila port itu sudah dipakai (systemd-resolved, dnsmasq, atau AdGuard Home), pemasangan ditolak.", "Uses port 53. If it is already taken (systemd-resolved, dnsmasq or AdGuard Home), the install is refused."}},
		Login: Text{"Buka /admin di alamatnya. Kata sandinya WEB_PASSWORD di .env stack (Stack → .env).", "Open /admin at its address. The password is WEB_PASSWORD in the stack's .env (Stack → .env)."}},
	{ID: "adguardhome", Name: "AdGuard Home", Cat: "network", Version: "v1.0.2", Size: "± 50 MB",
		Ports: []Port{dns53,
			{Env: "SETUP_PORT", Port: 3002, Proto: "tcp", Label: Text{"penyiapan", "setup"}, Web: true},
			{Env: "APP_PORT", Port: 8054, Proto: "tcp", Label: Text{"web", "web"}}},
		Subs:    []string{"work", "conf"},
		Release: "https://github.com/AdguardTeam/AdGuardHome/releases/tag/v1.0.2",
		Source:  "https://github.com/AdguardTeam/AdGuardHome/wiki/Docker",
		Desc:    Text{"Pemblokir iklan dan pelacak lewat DNS, dengan DNS terenkripsi.", "DNS-based ad and tracker blocker, with encrypted DNS."},
		More:    Text{"Alternatif Pi-hole dengan DNS-over-HTTPS/TLS bawaan.", "A Pi-hole alternative with built-in DNS-over-HTTPS/TLS."},
		Notes: []Text{{"Memakai port 53 — tidak bisa berdampingan dengan Pi-hole.", "Uses port 53 — cannot run alongside Pi-hole."},
			{"Di wizard, biarkan port antarmuka web 80; sesudahnya buka port web (bukan port penyiapan).", "In the wizard, keep the web interface port at 80; afterwards open the web port (not the setup port)."}},
		Login: wizard},
	{ID: "nginx-proxy-manager", Name: "Nginx Proxy Manager", Cat: "network", Version: "2.17.1", Size: "± 400 MB",
		Ports: []Port{
			{Port: 80, Proto: "tcp", Label: Text{"HTTP", "HTTP"}}, {Port: 443, Proto: "tcp", Label: Text{"HTTPS", "HTTPS"}},
			{Env: "APP_PORT", Port: 81, Proto: "tcp", Label: Text{"admin", "admin"}, Web: true}},
		Subs:    []string{"data", "letsencrypt"},
		Release: "https://github.com/NginxProxyManager/nginx-proxy-manager/releases/tag/v2.17.1",
		Source:  "https://github.com/NginxProxyManager/nginx-proxy-manager#quick-setup",
		Desc:    Text{"Reverse proxy dengan sertifikat HTTPS otomatis, lewat antarmuka web.", "Reverse proxy with automatic HTTPS certificates, through a web interface."},
		More: Text{"Pasang domain ke app lain (mis. foto.rumah.id → Immich) dengan sertifikat Let's Encrypt.",
			"Map domains to your other apps (e.g. photos.home.example → Immich) with Let's Encrypt certificates."},
		Notes: []Text{{"Memakai port 80 dan 443 — pastikan tidak ada web server lain di host.", "Uses ports 80 and 443 — make sure no other web server runs on the host."}},
		Login: Text{"Buka port admin; ikuti petunjuk masuk pertama di layar.", "Open the admin port; follow the first sign-in instructions on screen."}},
	{ID: "cloudflared", Name: "Cloudflare Tunnel", Cat: "network", Version: "2026.12.0", Size: "± 40 MB",
		Ports: []Port{}, Subs: []string{},
		Inputs: []Input{{Env: "TUNNEL_TOKEN", Secret: true, Pattern: `[A-Za-z0-9+/_-]{40,}={0,2}`,
			Label: Text{"Token tunnel", "Tunnel token"},
			Hint: Text{"Dari dasbor Cloudflare Zero Trust → Networks → Tunnels → buat tunnel (Cloudflared) → salin token panjang di perintah pemasangannya (diawali eyJ).",
				"From the Cloudflare Zero Trust dashboard → Networks → Tunnels → create a tunnel (Cloudflared) → copy the long token in its install command (starting with eyJ)."}}},
		Release: "https://github.com/cloudflare/cloudflared/releases/tag/2026.12.0",
		Source:  "https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/",
		Desc:    Text{"Buka app di server ke internet lewat Cloudflare, tanpa membuka port router.", "Expose apps on this server to the internet through Cloudflare, without opening router ports."},
		More: Text{"cloudflared hanya menyambung keluar ke Cloudflare; HTTPS dipegang Cloudflare. Rute domain → app diatur di dasbor Cloudflare, ke http://localhost:<port app>.",
			"cloudflared only connects out to Cloudflare; Cloudflare handles HTTPS. Domain → app routes are set in the Cloudflare dashboard, to http://localhost:<app port>."},
		Notes: []Text{{"Butuh akun Cloudflare dan domain yang DNS-nya di Cloudflare. Apa pun yang Anda rutekan bisa dijangkau dari internet — lindungi dengan login app atau Cloudflare Access.", "Needs a Cloudflare account and a domain whose DNS is on Cloudflare. Anything you route becomes reachable from the internet — protect it with the app's login or Cloudflare Access."}},
		Login: Text{"Tanpa antarmuka web. Tunnel tampil \"Healthy\" di dasbor Cloudflare; tambahkan Public Hostname di sana.", "No web interface. The tunnel shows \"Healthy\" in the Cloudflare dashboard; add Public Hostnames there."}},
	{ID: "uptime-kuma", Name: "Uptime Kuma", Cat: "monitor", Version: "2.5.13", Size: "± 200 MB",
		Ports: []Port{web("APP_PORT", 3001)}, Subs: []string{"data"},
		Release: "https://github.com/louislam/uptime-kuma/releases/tag/2.5.13",
		Source:  "https://github.com/louislam/uptime-kuma/blob/2.5.13/compose.yaml",
		Desc:    Text{"Pantau situs dan layanan, dengan notifikasi saat mati.", "Monitor websites and services, with alerts when they go down."},
		More:    Text{"HTTP, ping, port, DNS; notifikasi ke Telegram, ntfy, email, dan lainnya; halaman status.", "HTTP, ping, port, DNS; alerts to Telegram, ntfy, email and more; status pages."},
		Login:   wizard},
	{ID: "homepage", Name: "Homepage", Cat: "monitor", Version: "v2.10.0", Size: "± 200 MB",
		Ports: []Port{web("APP_PORT", 3080)}, Subs: []string{"config"},
		Release: "https://github.com/gethomepage/homepage/releases/tag/v2.10.0",
		Source:  "https://gethomepage.dev/installation/docker/",
		Desc:    Text{"Halaman awal berisi semua app di server, dengan widget.", "A start page with all your server's apps, with widgets."},
		More: Text{"Diatur lewat berkas YAML di dataset config (services.yaml, widgets.yaml).",
			"Configured with YAML files in the config dataset (services.yaml, widgets.yaml)."},
		Login: Text{"Tanpa akun — buka alamatnya.", "No account — just open its address."}},
	{ID: "vaultwarden", Name: "Vaultwarden", Cat: "security", Version: "1.37.5", Size: "± 100 MB",
		Ports: []Port{web("APP_PORT", 8222)}, Subs: []string{"data"},
		Release: "https://github.com/dani-garcia/vaultwarden/releases/tag/1.37.5",
		Source:  "https://github.com/dani-garcia/vaultwarden/wiki/Using-Docker-Compose",
		Desc:    Text{"Pengelola kata sandi, cocok dengan aplikasi Bitwarden.", "Password manager, compatible with the Bitwarden apps."},
		More: Text{"Server Bitwarden yang ringan: satu container, data SQLite di dataset data. Aplikasi Bitwarden di HP, peramban, dan desktop tinggal diarahkan ke alamat server ini.",
			"A lightweight Bitwarden server: one container, SQLite data in the data dataset. Point the Bitwarden phone, browser and desktop apps at this server's address."},
		Notes: []Text{
			{"Hanya bisa dipakai lewat HTTPS — peramban menolaknya di http biasa. Siapkan reverse proxy (mis. Nginx Proxy Manager) atau Tailscale, lalu isi DOMAIN di .env stack.", "Only works over HTTPS — browsers refuse it over plain http. Set up a reverse proxy (e.g. Nginx Proxy Manager) or Tailscale, then fill in DOMAIN in the stack's .env."},
			{"Pendaftaran terbuka sampai Anda mengubah SIGNUPS_ALLOWED=false di .env — lakukan sesudah akun Anda dibuat.", "Sign-ups stay open until you set SIGNUPS_ALLOWED=false in .env — do it once your account exists."},
		},
		Login: Text{"Buka alamat HTTPS-nya dan buat akun.", "Open its HTTPS address and create an account."}},
	{ID: "homeassistant", Name: "Home Assistant", Cat: "home", Version: "2026.12.2", Size: "± 2 GB",
		Ports:   []Port{{Port: 8123, Proto: "tcp", Label: Text{"web", "web"}, Web: true}},
		Subs:    []string{"config"},
		Release: "https://github.com/home-assistant/core/releases/tag/2026.12.2",
		Source:  "https://www.home-assistant.io/installation/linux#docker-compose",
		Desc:    Text{"Pusat rumah pintar: lampu, sensor, kamera, otomasi.", "Smart home hub: lights, sensors, cameras, automations."},
		More: Text{"Versi Container (tanpa add-on). Konfigurasi di dataset config.",
			"The Container edition (no add-ons). Configuration lives in the config dataset."},
		Login: wizard},
	{ID: "mealie", Name: "Mealie", Cat: "home", Version: "v3.33.0", Size: "± 600 MB",
		Ports: []Port{web("APP_PORT", 9925)}, Subs: []string{"data"},
		Release: "https://github.com/mealie-recipes/mealie/releases/tag/v3.33.0",
		Source:  "https://docs.mealie.io/documentation/getting-started/installation/sqlite/",
		Desc:    Text{"Koleksi resep, rencana menu, dan daftar belanja.", "Recipe collection, meal planner and shopping list."},
		More:    Text{"Impor resep dari situs mana pun lewat tautannya.", "Import recipes from any website by their link."},
		Login: Text{"Masuk dengan akun bawaan changeme@example.com / MyPassword, lalu segera ganti.",
			"Sign in with the default account changeme@example.com / MyPassword, then change it right away."}},
	{ID: "freshrss", Name: "FreshRSS", Cat: "home", Version: "1.31.0", Size: "± 100 MB",
		Ports: []Port{web("APP_PORT", 8085)}, Subs: []string{"data", "extensions"},
		Release: "https://github.com/FreshRSS/FreshRSS/releases/tag/1.31.0",
		Source:  "https://github.com/FreshRSS/FreshRSS/blob/1.31.0/Docker/freshrss/docker-compose.yml",
		Desc:    Text{"Pembaca RSS: ikuti situs dan blog di satu tempat.", "RSS reader: follow sites and blogs in one place."},
		More:    Text{"Cocok dengan aplikasi pembaca di HP (API Google Reader/Fever).", "Works with phone reader apps (Google Reader/Fever API)."},
		Login:   wizard},
	{ID: "portainer", Name: "Portainer CE", Cat: "dev", Version: "2.45.5", Size: "± 200 MB",
		DockerSock: true,
		Ports:      []Port{{Env: "APP_PORT", Port: 9443, Proto: "tcp", Label: Text{"web", "web"}, Web: true, HTTPS: true}},
		Subs:       []string{"data"},
		Release:    "https://github.com/portainer/portainer/releases/tag/2.45.5",
		Source:     "https://docs.portainer.io/start/install-ce/server/docker/linux",
		Desc:       Text{"Kelola container, image, volume, dan stack Docker lewat web.", "Manage Docker containers, images, volumes and stacks from the web."},
		More: Text{"Rilis LTS. Data Portainer (pengguna, setelan) di dataset data.",
			"LTS release. Portainer's data (users, settings) lives in the data dataset."},
		Notes: []Text{
			{"Buat akun admin dalam 5 menit sesudah dipasang. Lewat dari itu Portainer mengunci penyiapan — jalankan ulang stack lalu coba lagi.", "Create the admin account within 5 minutes of installing. After that Portainer locks setup — restart the stack and try again."},
		},
		Login: Text{"Buka alamat https-nya (sertifikat buatan sendiri) dan buat akun admin.", "Open its https address (self-signed certificate) and create an admin account."}},
	{ID: "forgejo", Name: "Forgejo", Cat: "dev", Version: "17.0.3", Size: "± 150 MB",
		Ports:   []Port{web("APP_PORT", 3000), {Env: "SSH_PORT", Port: 2222, Proto: "tcp", Label: Text{"git SSH", "git SSH"}}},
		Subs:    []string{"data"},
		Release: "https://codeberg.org/forgejo/forgejo/releases/tag/v17.0.3",
		Source:  "https://forgejo.org/docs/latest/admin/installation/docker/",
		Desc:    Text{"Server Git pribadi dengan issue, pull request, dan CI.", "Self-hosted Git server with issues, pull requests and CI."},
		More:    Text{"Pengganti GitHub/GitLab yang ringan. Database SQLite di dataset data.", "A lightweight GitHub/GitLab alternative. SQLite database in the data dataset."},
		Login:   wizard},
}

func init() {
	for i := range Apps {
		a := &Apps[i]
		c, err := a.Compose()
		if err != nil {
			panic("katalog: " + a.ID + ": " + err.Error())
		}
		a.Services = composeServices(c)
		a.HostNet = strings.Contains(c, "network_mode: host")
		a.Privileged = strings.Contains(c, "privileged: true")
		e, _ := appFS.ReadFile("apps/" + a.ID + "/env")
		a.NeedsHost = strings.Contains(string(e), "{{HOST}}")
		_, _, a.Logo = LogoOf(a.ID)
		raw, _ := appFS.ReadFile("apps/" + a.ID + "/compose.yaml")
		a.Own = map[string]string{}
		for _, m := range ownImageRe.FindAllStringSubmatch(string(raw), -1) {
			if r := NormRepo(m[1]); !contains(a.Images, r) {
				a.Images = append(a.Images, r)
				a.Own[r] = strings.ReplaceAll(m[2], "{{VERSION}}", a.Version)
			}
		}
	}
}

var ownImageRe = regexp.MustCompile(`(?m)^\s+image:\s*([^\s:@]+):(\S*\{\{VERSION\}\}[^\s@]*)`)

// NormRepo dan SplitImage: sama dengan yang dipakai helper.
func NormRepo(r string) string                 { return ops.NormRepo(r) }
func SplitImage(img string) (repo, tag string) { return ops.SplitImage(img) }

// UpgradeCheck: satu pemeriksaan sebelum memperbarui app manual, berlaku
// bila pembaruannya melewati versi mayor Major (dari < Major ke >= Major).
// Env+Value: variabel .env bernilai itu (Value kosong = asal ada); ImageHas:
// ada image (pendamping) yang memuat teks ini; keduanya kosong = selalu
// ditampilkan (langkah manual dari catatan rilis). Block: menolak, selain
// itu hanya peringatan.
type UpgradeCheck struct {
	Major    int
	Env      string
	Value    string
	ImageHas string
	Block    bool
	Msg      Text
}

// MajorOf: angka depan versi ("v3.4.2" → 3, "35.0.4-apache" → 35); -1 bila tidak terbaca.
func MajorOf(v string) int {
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	n, i := 0, 0
	for ; i < len(v) && v[i] >= '0' && v[i] <= '9'; i++ {
		n = n*10 + int(v[i]-'0')
	}
	if i == 0 {
		return -1
	}
	return n
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// LogoOf: berkas logo app dan jenisnya. SVG diutamakan.
func LogoOf(id string) ([]byte, string, bool) {
	for _, f := range []struct{ name, typ string }{{"logo.svg", "image/svg+xml"}, {"logo.png", "image/png"}} {
		if b, err := appFS.ReadFile("apps/" + id + "/" + f.name); err == nil {
			return b, f.typ, true
		}
	}
	return nil, "", false
}

// composeServices: nama service di bawah "services:" (indentasi 2 spasi).
func composeServices(c string) []string {
	var out []string
	in := false
	for _, l := range strings.Split(c, "\n") {
		switch {
		case l == "services:":
			in = true
		case in && len(l) > 0 && l[0] != ' ' && l[0] != '#':
			in = false
		case in && strings.HasPrefix(l, "  ") && !strings.HasPrefix(l, "   ") && strings.HasSuffix(l, ":") && !strings.HasPrefix(strings.TrimSpace(l), "#"):
			out = append(out, strings.TrimSuffix(strings.TrimSpace(l), ":"))
		}
	}
	return out
}

// FindApp: app menurut id.
func FindApp(id string) (App, bool) {
	for _, a := range Apps {
		if a.ID == id {
			return a, true
		}
	}
	return App{}, false
}

// Compose: compose.yaml app dengan versi templat sekarang.
func (a App) Compose() (string, error) {
	b, err := appFS.ReadFile("apps/" + a.ID + "/compose.yaml")
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(string(b), "{{VERSION}}", a.Version), nil
}

// EnvInput: isian formulir untuk .env.
type EnvInput struct {
	Ports map[string]int // Env port → nilai
	Host  string         // alamat host seperti di peramban (tanpa port)
	TZ    string
	// Values: nilai Inputs, menurut Env.
	Values map[string]string
	// DBDir: path absolut database bila dipisah ke <akar>/db/<nama>.
	// Kosong = folder data 16K di dalam stack (./postgres).
	DBDir string
}

// DBSub: folder data database app — satu-satunya yang 16K.
func (a App) DBSub() string { return ops.StackDBSub(a.Subs) }

// Check: nilai isian — wajib, satu baris tanpa spasi, cocok Pattern.
func (x Input) Check(v string) error {
	if v == "" {
		return fmt.Errorf("%s belum diisi", x.Label.ID)
	}
	if len(v) > 4096 || strings.ContainsAny(v, " \t\r\n\"'`$\\#") {
		return fmt.Errorf("%s tidak sah (satu baris, tanpa spasi atau tanda kutip)", x.Label.ID)
	}
	if x.Pattern != "" && !regexp.MustCompile("^(?:"+x.Pattern+")$").MatchString(v) {
		return fmt.Errorf("%s tidak berbentuk seperti seharusnya", x.Label.ID)
	}
	return nil
}

var placeholderRe = regexp.MustCompile(`\{\{[A-Z_]+\}\}`)

// Env: .env untuk pemasangan baru — port, zona waktu, alamat host, dan
// rahasia acak. Rahasia tidak pernah dikirim ke peramban: dibangkitkan di
// sini, langsung ke helper.
func (a App) Env(in EnvInput) (string, error) {
	b, err := appFS.ReadFile("apps/" + a.ID + "/env")
	if err != nil {
		return "", err
	}
	s := string(b)
	for _, p := range a.Ports {
		if p.Env == "" {
			continue
		}
		v, ok := in.Ports[p.Env]
		if !ok {
			v = p.Port
		}
		s = strings.ReplaceAll(s, "{{"+p.Env+"}}", strconv.Itoa(v))
	}
	if strings.Contains(s, "{{HOST}}") {
		if in.Host == "" {
			return "", fmt.Errorf("%s butuh alamat host", a.Name)
		}
		s = strings.ReplaceAll(s, "{{HOST}}", in.Host)
	}
	for _, x := range a.Inputs {
		v := in.Values[x.Env]
		if err := x.Check(v); err != nil {
			return "", err
		}
		s = strings.ReplaceAll(s, "{{"+x.Env+"}}", v)
	}
	tz := in.TZ
	if tz == "" {
		tz = "UTC"
	}
	s = strings.ReplaceAll(s, "{{TZ}}", tz)
	if strings.Contains(s, "{{DB_DIR}}") {
		d := in.DBDir
		if d == "" {
			if a.DBSub() == "" {
				return "", fmt.Errorf("templat %s: DB_DIR tanpa folder data 16K", a.ID)
			}
			d = "./" + a.DBSub()
		}
		s = strings.ReplaceAll(s, "{{DB_DIR}}", d)
	}
	for strings.Contains(s, "{{SECRET}}") {
		sec, err := Secret(32)
		if err != nil {
			return "", err
		}
		s = strings.Replace(s, "{{SECRET}}", sec, 1)
	}
	if m := placeholderRe.FindString(s); m != "" {
		return "", fmt.Errorf("templat %s: %s tidak terisi", a.ID, m)
	}
	return s, nil
}

var hostRe = regexp.MustCompile(`^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*|\[[0-9A-Fa-f:.]{2,45}\])$`)

// ValidHost: nama host atau alamat IP (IPv6 dalam kurung siku), seperti
// location.hostname di peramban.
func ValidHost(h string) bool { return len(h) <= 253 && hostRe.MatchString(h) }

var tzRe = regexp.MustCompile(`^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+){0,2}$`)

// HostTZ: zona waktu host (Area/Kota) dari /etc/timezone atau tautan
// /etc/localtime; "UTC" bila tidak terbaca.
func HostTZ() string {
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		if tz := strings.TrimSpace(string(b)); tzRe.MatchString(tz) {
			return tz
		}
	}
	if l, err := os.Readlink("/etc/localtime"); err == nil {
		if _, tz, ok := strings.Cut(filepath.Clean(l), "zoneinfo/"); ok && tzRe.MatchString(tz) {
			return tz
		}
	}
	return "UTC"
}

const alnum = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// Secret: n karakter A-Za-z0-9 dari crypto/rand, tanpa bias modulo.
func Secret(n int) (string, error) {
	out := make([]byte, 0, n)
	buf := make([]byte, n*2)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			return "", fmt.Errorf("pembangkit acak: %w", err)
		}
		for _, c := range buf {
			// 62*4 = 248: byte ≥ 248 dibuang supaya tiap huruf sama peluangnya.
			if c < 248 && len(out) < n {
				out = append(out, alnum[c%62])
			}
		}
	}
	return string(out), nil
}

// ParseMark: "immich@v3.4.2" → (immich, v3.4.2).
func ParseMark(m string) (id, version string, ok bool) {
	return strings.Cut(m, "@")
}
