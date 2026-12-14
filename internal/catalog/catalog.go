// Package catalog: katalog alat sistem (fase 12A) — paket APT pilihan yang
// tinggal dipasang dari halaman Katalog.
//
// Daftarnya ikut di dalam binary (keputusan A2, usul bawaan): berubah hanya
// saat issboard di-upgrade, tidak pernah mengambil apa pun dari internet,
// dan ditinjau tiap rilis. Memasang tetap lewat job APT yang sama dengan
// menu Paket: simulasi → rencana → jalankan, dengan pagar yang sama.
package catalog

// Text: satu kalimat dua bahasa.
type Text struct {
	ID string `json:"id"`
	EN string `json:"en"`
}

// Category: rak di halaman. Urutan slice = urutan tampil.
type Category struct {
	ID    string `json:"id"`
	Title Text   `json:"title"`
}

// Tool: satu kartu. Pkg: nama paket Debian/Ubuntu (satu saja — yang ikut
// terpasang terlihat di rencana simulasi). Hint: kapan disarankan, dibaca
// halaman dari keadaan host ("zfs", "disks", "backup"); kosong = tidak
// pernah masuk rak "Disarankan".
type Tool struct {
	ID   string `json:"id"`
	Pkg  string `json:"pkg"`
	Name string `json:"name"`
	Cat  string `json:"cat"`
	Desc Text   `json:"desc"`
	// More: satu-dua kalimat untuk lembar rincian.
	More Text   `json:"more"`
	Hint string `json:"hint,omitempty"`
	// Svc: perangkat lunak ini memasang layanan yang langsung menyala
	// (mis. samba membuka port). Ditampilkan di rincian sebelum Pasang.
	Svc Text `json:"svc,omitempty"`
	// Image: repo image Docker yang setara (restic/restic) — dipakai bila
	// alatnya jalan lewat Docker, bukan paket (mis. backup issboard).
	Image string `json:"image,omitempty"`
	// Repo: paketnya dari repo vendor resmi (ops.VendorRepos), bukan dari
	// repo distro. Bila belum ada di sumber APT, halaman menawarkan
	// menambahkannya — kunci dicocokkan dengan sidik jari yang tertulis.
	Repo string `json:"repo,omitempty"`
}

var Categories = []Category{
	{"backup", Text{"Backup", "Backup"}},
	{"monitor", Text{"Pemantauan", "Monitoring"}},
	{"files", Text{"Berkas & sinkron", "Files & sync"}},
	{"network", Text{"Jaringan", "Network"}},
	{"security", Text{"Keamanan", "Security"}},
	{"dev", Text{"Pengembang & terminal", "Developer & terminal"}},
}

// Tools: daftar awal (A3). Menambah di sini = tampil di rilis berikutnya.
var Tools = []Tool{
	{ID: "restic", Pkg: "restic", Name: "restic", Cat: "backup", Hint: "backup", Image: "restic/restic",
		Desc: Text{"Backup terenkripsi dan terdeduplikasi ke disk, SFTP, atau S3.", "Encrypted, deduplicated backups to disk, SFTP or S3."},
		More: Text{"Mesin backup bawaan issboard (Database & backup): biner ini bila terpasang, selain itu image Docker restic/restic. Memasangnya juga memberi perintah restic di terminal.", "The engine behind issboard's built-in backup (Database & backup): this binary when installed, otherwise the restic/restic Docker image. Installing it also gives you the restic command in the terminal."}},
	{ID: "rclone", Pkg: "rclone", Name: "rclone", Cat: "backup",
		Desc: Text{"Salin dan sinkronkan berkas ke puluhan penyimpanan awan.", "Copy and sync files to dozens of cloud storage providers."},
		More: Text{"Google Drive, S3, B2, OneDrive, WebDAV, dan lainnya. Bisa juga jadi backend restic.", "Google Drive, S3, B2, OneDrive, WebDAV and more. Can also serve as a restic backend."}},
	{ID: "sanoid", Pkg: "sanoid", Name: "sanoid", Cat: "backup", Hint: "zfs",
		Desc: Text{"Snapshot ZFS terjadwal dengan aturan simpan, plus syncoid untuk replikasi.", "Scheduled ZFS snapshots with retention rules, plus syncoid for replication."},
		More: Text{"Sesudah terpasang, kebijakannya diatur di menu Sanoid dan Dataset & snapshot.", "Once installed, its policy is managed under Sanoid and Dataset & snapshot."}},
	{ID: "rsync", Pkg: "rsync", Name: "rsync", Cat: "files",
		Desc: Text{"Salin folder dengan cepat, hanya bagian yang berubah.", "Fast folder copies that only transfer what changed."},
		More: Text{"Alat dasar untuk memindahkan data antar disk atau server.", "The basic tool for moving data between disks or servers."}},
	{ID: "samba", Pkg: "samba", Name: "Samba", Cat: "files",
		Desc: Text{"Berbagi folder ke Windows, macOS, dan HP lewat jaringan (SMB).", "Share folders with Windows, macOS and phones over the network (SMB)."},
		More: Text{"Folder yang dibagikan diatur di /etc/samba/smb.conf.", "Shared folders are configured in /etc/samba/smb.conf."},
		Svc:  Text{"Layanan smbd langsung menyala dan membuka port 139/445 — buka juga di Firewall bila perlu.", "The smbd service starts right away and listens on ports 139/445 — open them in Firewall if needed."}},
	{ID: "nfs", Pkg: "nfs-kernel-server", Name: "NFS server", Cat: "files",
		Desc: Text{"Berbagi folder ke mesin Linux lain lewat NFS.", "Share folders with other Linux machines over NFS."},
		More: Text{"Ekspor diatur di /etc/exports. Di ZFS juga bisa lewat properti sharenfs.", "Exports are configured in /etc/exports. On ZFS the sharenfs property works too."},
		Svc:  Text{"Layanan nfs-server langsung menyala (port 2049).", "The nfs-server service starts right away (port 2049)."}},
	{ID: "smartmontools", Pkg: "smartmontools", Name: "smartmontools", Cat: "monitor", Hint: "disks",
		Desc: Text{"Membaca kesehatan disk (SMART) dan menjalankan tes disk.", "Reads disk health (SMART) and runs disk self-tests."},
		More: Text{"Dibutuhkan kartu Disk SMART di dashboard. Tanpanya, disk yang mulai rusak tidak terlihat.", "Needed by the Disk SMART card on the dashboard. Without it, a failing disk goes unnoticed."}},
	{ID: "btop", Pkg: "btop", Name: "btop", Cat: "monitor",
		Desc: Text{"Pemantau CPU, memori, disk, dan proses yang enak dilihat di terminal.", "A good-looking terminal monitor for CPU, memory, disks and processes."},
		More: Text{"Pengganti htop yang lebih lengkap. Jalankan btop lewat SSH.", "A fuller replacement for htop. Run btop over SSH."}},
	{ID: "ncdu", Pkg: "ncdu", Name: "ncdu", Cat: "monitor",
		Desc: Text{"Cari folder yang memakan ruang disk, dari terminal.", "Find what is eating disk space, from the terminal."},
		More: Text{"Telusuri folder dengan panah, hapus dengan d. Jalankan ncdu / lewat SSH.", "Browse with arrow keys, delete with d. Run ncdu / over SSH."}},
	{ID: "iperf3", Pkg: "iperf3", Name: "iperf3", Cat: "network",
		Desc: Text{"Ukur kecepatan jaringan antara dua mesin.", "Measure network speed between two machines."},
		More: Text{"Satu sisi menjalankan iperf3 -s, sisi lain iperf3 -c <alamat>.", "One side runs iperf3 -s, the other iperf3 -c <address>."}},
	{ID: "tailscale", Pkg: "tailscale", Name: "Tailscale", Cat: "network", Repo: "tailscale",
		Desc: Text{"Jaringan pribadi (VPN mesh) untuk masuk ke server dari mana saja tanpa membuka port.", "A private mesh VPN to reach this server from anywhere without opening ports."},
		More: Text{"Paket dari repo resmi Tailscale. Sesudah terpasang, jalankan sudo tailscale up di terminal lalu buka tautan masuknya; issboard tidak menyimpan akun Tailscale.", "Package from the official Tailscale repo. Once installed, run sudo tailscale up in a terminal and open the login link; issboard never stores your Tailscale account."},
		Svc:  Text{"Layanan tailscaled langsung menyala, tapi belum tersambung sampai tailscale up dijalankan.", "The tailscaled service starts right away, but stays disconnected until tailscale up is run."}},
	{ID: "fail2ban", Pkg: "fail2ban", Name: "fail2ban", Cat: "security",
		Desc: Text{"Blokir alamat yang berulang kali gagal masuk SSH.", "Ban addresses that keep failing SSH logins."},
		More: Text{"Aturan bawaannya sudah menjaga SSH. Berguna bila SSH terbuka ke internet.", "Its default rules already guard SSH. Useful when SSH is open to the internet."},
		Svc:  Text{"Layanan fail2ban langsung menyala dengan aturan SSH bawaan.", "The fail2ban service starts right away with the default SSH rules."}},
	{ID: "tmux", Pkg: "tmux", Name: "tmux", Cat: "dev",
		Desc: Text{"Sesi terminal yang tetap hidup saat SSH terputus.", "Terminal sessions that survive a dropped SSH connection."},
		More: Text{"Penting saat bekerja dari HP: pekerjaan panjang tidak ikut mati bila sinyal putus.", "Handy when working from a phone: long jobs keep running when the signal drops."}},
}

// Pkgs: nama paket semua alat, untuk apt.info.
func Pkgs() []string {
	out := make([]string, 0, len(Tools))
	for _, t := range Tools {
		out = append(out, t.Pkg)
	}
	return out
}
