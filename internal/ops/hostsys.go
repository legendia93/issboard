package ops

// Fase 10D — jaringan & dasar host. Tiga perubahan yang bisa memutus jalan
// masuk (IP, SSH, firewall) selalu lewat CHECKPOINT:
//
//  1. berkas yang akan diubah disalin ke /etc/issboard/checkpoint;
//  2. timer `issboard-revert` dipasang (systemd-run --on-active=120s);
//  3. perubahan diterapkan;
//  4. halaman menampilkan tombol Pertahankan — yang mematikan timer.
//
// Tidak ada yang menekan dalam 2 menit (karena memang tidak terjangkau lagi)
// = config lama kembali sendiri. Satu checkpoint pada satu waktu; perubahan
// baru ditolak selama masih ada yang menunggu.
//
// Penerapan berjalan sebagai job "net" (di luar sandbox, namespace host).
// Membaca /home (kunci SSH) dan menulis /etc/hosts lewat `issboard-helper
// host …` dengan systemd-run --pipe: helper sendiri ProtectHome & /etc
// hanya-baca.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	SysStatus     = "sys.status"
	SysIdentity   = "sys.identity"
	SysNet        = "sys.net"
	SysSSH        = "sys.ssh"
	SysFirewall   = "sys.firewall"
	SysKeyAdd     = "sys.key.add"
	SysKeyDel     = "sys.key.del"
	SysKeep       = "sys.keep"
	SysRevertNow  = "sys.revert"
	NetJob        = "net"
	RevertUnit    = "issboard-revert"
	RevertSeconds = 120
)

// Lokasi yang bisa diganti di test.
var (
	CheckpointDir  = "/etc/issboard/checkpoint"
	InterfacesFile = "/etc/network/interfaces"
	ResolvFile     = "/etc/resolv.conf"
	SSHDropinFile  = "/etc/ssh/sshd_config.d/00-issboard.conf"
	SSHDConfig     = "/etc/ssh/sshd_config"
	FirewallFile   = "/etc/issboard/firewall.nft"
	NftConf        = "/etc/nftables.conf"
	PasswdFile     = "/etc/passwd"
	GroupFile      = "/etc/group"
	SysClassNet    = "/sys/class/net"
)

// ---------- checkpoint ----------

type CkFile struct {
	Path    string `json:"path"`
	Existed bool   `json:"existed"`
	Backup  string `json:"backup,omitempty"`
	Mode    uint32 `json:"mode,omitempty"`
}

type Checkpoint struct {
	Kind     string    `json:"kind"` // net | ssh | fw
	What     string    `json:"what"`
	Created  time.Time `json:"created"`
	Deadline time.Time `json:"deadline"`
	Iface    string    `json:"iface,omitempty"`
	// Backend (kind net): ifupdown (bawaan) | NetworkManager | netplan.
	// Conn: UUID koneksi NetworkManager.
	Backend string `json:"backend,omitempty"`
	Conn    string `json:"conn,omitempty"`
	// NewAddr: alamat baru bila IP berubah — halaman menautnya.
	NewAddr string   `json:"new_addr,omitempty"`
	Files   []CkFile `json:"files"`
}

func manifestPath() string { return filepath.Join(CheckpointDir, "manifest.json") }

// ReadCheckpoint: nil bila tidak ada yang menunggu. Manifest 0640
// root:issboard — issboard membacanya langsung, tanpa helper, untuk banner.
func ReadCheckpoint() (*Checkpoint, error) {
	b, err := os.ReadFile(manifestPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c Checkpoint
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func writeManifest(c *Checkpoint) error {
	b, _ := json.MarshalIndent(c, "", "  ")
	if err := writeAtomic(manifestPath(), b, 0o640); err != nil {
		return err
	}
	if g, err := user.LookupGroup("issboard"); err == nil {
		gid, _ := strconv.Atoi(g.Gid)
		_ = os.Chown(manifestPath(), 0, gid)
		_ = os.Chown(CheckpointDir, 0, gid)
	}
	return nil
}

// beginCheckpoint menyalin berkas lalu memasang timer pemulih. Timer yang
// gagal dipasang = checkpoint dibatalkan dan TIDAK ada yang diubah.
func beginCheckpoint(c *Checkpoint, files []string, timer bool) error {
	if old, _ := ReadCheckpoint(); old != nil {
		return fmt.Errorf("perubahan sebelumnya (%s) belum dipertahankan atau dipulihkan", old.What)
	}
	_ = os.RemoveAll(CheckpointDir)
	if err := os.MkdirAll(CheckpointDir, 0o750); err != nil {
		return err
	}
	for i, f := range files {
		cf := CkFile{Path: f}
		if fi, err := os.Lstat(f); err == nil {
			if fi.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s adalah symlink — tidak diubah", f)
			}
			b, err := os.ReadFile(f)
			if err != nil {
				return err
			}
			cf.Existed, cf.Mode = true, uint32(fi.Mode().Perm())
			cf.Backup = filepath.Join(CheckpointDir, strconv.Itoa(i)+"-"+filepath.Base(f))
			if err := os.WriteFile(cf.Backup, b, 0o600); err != nil {
				return err
			}
		}
		c.Files = append(c.Files, cf)
	}
	c.Created = time.Now()
	c.Deadline = c.Created.Add(RevertSeconds * time.Second)
	if err := writeManifest(c); err != nil {
		return err
	}
	if timer {
		self, err := os.Executable()
		if err != nil {
			_ = os.RemoveAll(CheckpointDir)
			return err
		}
		_ = exec.Command("systemctl", "stop", RevertUnit+".timer", RevertUnit+".service").Run()
		_ = exec.Command("systemctl", "reset-failed", RevertUnit+".service").Run()
		out, err := exec.Command("systemd-run", "--quiet", "--unit="+RevertUnit, "--collect",
			"--on-active="+strconv.Itoa(RevertSeconds), "--timer-property=AccuracySec=1s",
			self, "revert").CombinedOutput()
		if err != nil {
			_ = os.RemoveAll(CheckpointDir)
			return fmt.Errorf("timer pemulih tidak bisa dipasang, tidak ada yang diubah: %v: %s", err, strings.TrimSpace(string(out)))
		}
	}
	fmt.Printf("checkpoint dibuat: %s — pulih sendiri %s kecuali dipertahankan\n", c.What, c.Deadline.Format("15:04:05"))
	return nil
}

// restoreFiles mengembalikan berkas dari checkpoint.
func restoreFiles(c *Checkpoint) error {
	var errs []string
	for _, f := range c.Files {
		if !f.Existed {
			if err := os.Remove(f.Path); err != nil && !os.IsNotExist(err) {
				errs = append(errs, err.Error())
			}
			continue
		}
		b, err := os.ReadFile(f.Backup)
		if err == nil {
			err = writeAtomic(f.Path, b, os.FileMode(f.Mode))
		}
		if err != nil {
			errs = append(errs, f.Path+": "+err.Error())
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return nil
}

// Revert: `issboard-helper revert` (dinyalakan timer, atau "Pulihkan
// sekarang"). Mengembalikan berkas lalu menerapkannya ulang.
func Revert() error {
	c, err := ReadCheckpoint()
	if err != nil {
		return err
	}
	if c == nil {
		fmt.Println("tidak ada checkpoint")
		return nil
	}
	fmt.Printf("memulihkan: %s\n", c.What)
	if c.Kind == "net" && (c.Backend == "" || c.Backend == "ifupdown") {
		_ = exec.Command("ifdown", "--force", c.Iface).Run()
	}
	rerr := restoreFiles(c)
	switch c.Kind {
	case "net":
		reapplyNet(c)
	case "ssh":
		reloadSSH()
	case "fw":
		applyFirewallFile()
	}
	_ = os.RemoveAll(CheckpointDir)
	_ = exec.Command("systemctl", "stop", RevertUnit+".timer").Run()
	if rerr != nil {
		return rerr
	}
	fmt.Println("dipulihkan")
	return nil
}

// sysKeep: matikan timer, buang checkpoint. Di helper (sandbox): /etc/issboard
// bisa ditulis, systemctl lewat D-Bus.
func (e *Executor) sysKeep(ctx context.Context) (string, error) {
	c, err := ReadCheckpoint()
	if err != nil {
		return "", err
	}
	if c == nil {
		return "", fmt.Errorf("tidak ada perubahan yang menunggu")
	}
	if out, _ := e.Run(ctx, "systemctl", "is-active", RevertUnit+".service"); strings.TrimSpace(out) == "active" ||
		strings.TrimSpace(out) == "activating" {
		return "", fmt.Errorf("terlambat — pemulihan sedang berjalan")
	}
	if _, err := e.Run(ctx, "systemctl", "stop", RevertUnit+".timer"); err != nil {
		return "", fmt.Errorf("timer pemulih tidak bisa dimatikan — checkpoint dibiarkan: %w", err)
	}
	if err := os.RemoveAll(CheckpointDir); err != nil {
		return "", err
	}
	return "dipertahankan: " + c.What, nil
}

func (e *Executor) sysRevertNow(ctx context.Context) (string, error) {
	c, err := ReadCheckpoint()
	if err != nil || c == nil {
		return "", fmt.Errorf("tidak ada perubahan yang menunggu")
	}
	if _, err := e.Run(ctx, "systemctl", "start", "--no-block", RevertUnit+".service"); err != nil {
		return "", err
	}
	return "memulihkan: " + c.What, nil
}

// ---------- status ----------

type NetIface struct {
	Name    string   `json:"name"`
	State   string   `json:"state"`
	MAC     string   `json:"mac,omitempty"`
	Addrs   []string `json:"addrs"`
	Dynamic bool     `json:"dynamic"` // ada alamat IPv4 dari DHCP
	// Backend: ifupdown | NetworkManager | netplan | systemd-networkd | "".
	Backend string `json:"backend"`
	Method  string `json:"method,omitempty"` // dhcp | static | … (ifupdown)
	// Writable: bisa diubah dari halaman (ifupdown, stanza di berkas utama).
	Writable bool   `json:"writable"`
	Note     string `json:"note,omitempty"`
}

type SSHUser struct {
	Name string   `json:"name"`
	Sudo bool     `json:"sudo"`
	Keys []SSHKey `json:"keys"`
}

type SSHKey struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment,omitempty"`
	Options     bool   `json:"options,omitempty"`
}

type SysState struct {
	Hostname   string      `json:"hostname"`
	Timezone   string      `json:"timezone"`
	NTP        bool        `json:"ntp"`
	NTPSynced  bool        `json:"ntp_synced"`
	CanNTP     bool        `json:"can_ntp"`
	Timezones  []string    `json:"timezones,omitempty"`
	Ifaces     []NetIface  `json:"ifaces"`
	Gateway    string      `json:"gateway,omitempty"`
	GatewayDev string      `json:"gateway_dev,omitempty"`
	DNS        []string    `json:"dns"`
	DNSManaged string      `json:"dns_managed,omitempty"` // symlink resolv.conf → siapa yang mengatur
	SSH        SSHState    `json:"ssh"`
	Firewall   FwState     `json:"firewall"`
	Checkpoint *Checkpoint `json:"checkpoint,omitempty"`
	// Sudo: perintah sudo terpasang, dan nama grupnya (sudo / wheel).
	SudoInstalled bool     `json:"sudo_installed"`
	SudoGroup     string   `json:"sudo_group,omitempty"`
	Errors        []string `json:"errors,omitempty"`
}

type SSHState struct {
	Installed bool      `json:"installed"`
	Password  bool      `json:"password"`
	RootLogin string    `json:"root_login"`
	Ports     []int     `json:"ports"`
	Dropin    bool      `json:"dropin"` // sshd_config.d di-include
	Ours      bool      `json:"ours"`   // 00-issboard.conf ada
	Users     []SSHUser `json:"users"`
}

type FwState struct {
	Installed bool     `json:"installed"`
	Active    bool     `json:"active"` // tabel inet issboard termuat
	Config    FwConfig `json:"config"`
	Must      []FwPort `json:"must"`
	// Other: firewall lain yang aktif (ufw, firewalld) — issboard menahan diri.
	Other string `json:"other,omitempty"`
}

func (e *Executor) sysStatus(ctx context.Context) (string, error) {
	st := SysState{Ifaces: []NetIface{}, DNS: []string{}}
	fail := func(what string, err error) { st.Errors = append(st.Errors, what+": "+err.Error()) }

	if h, err := os.Hostname(); err == nil {
		st.Hostname = h
	}
	if out, err := e.Run(ctx, "timedatectl", "show", "-p", "Timezone", "-p", "NTP", "-p", "NTPSynchronized", "-p", "CanNTP"); err == nil {
		kv := keyValues(out)
		st.Timezone, st.NTP, st.NTPSynced, st.CanNTP = kv["Timezone"], kv["NTP"] == "yes", kv["NTPSynchronized"] == "yes", kv["CanNTP"] == "yes"
	} else {
		fail("timedatectl", err)
	}
	if out, err := e.Run(ctx, "timedatectl", "list-timezones"); err == nil {
		st.Timezones = strings.Fields(out)
	}

	ifs, err := e.netIfaces(ctx)
	if err != nil {
		fail("antarmuka", err)
	}
	st.Ifaces = ifs
	if out, err := e.Run(ctx, "ip", "-j", "route", "show", "default"); err == nil {
		var rs []struct {
			Gateway string `json:"gateway"`
			Dev     string `json:"dev"`
		}
		if json.Unmarshal([]byte(out), &rs) == nil && len(rs) > 0 {
			st.Gateway, st.GatewayDev = rs[0].Gateway, rs[0].Dev
		}
	}
	if b, err := os.ReadFile(ResolvFile); err == nil {
		st.DNS = append(st.DNS, ResolvNameservers(string(b))...)
	}
	if t, err := os.Readlink(ResolvFile); err == nil {
		st.DNSManaged = t
	}

	st.SSH = e.sshState(ctx)
	st.Firewall = e.fwState(ctx)
	st.Checkpoint, _ = ReadCheckpoint()
	st.SudoInstalled = fileExists("/usr/bin/sudo")
	st.SudoGroup = sudoGroup()
	b, _ := json.Marshal(st)
	return string(b), nil
}

func keyValues(out string) map[string]string {
	m := map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok {
			m[k] = v
		}
	}
	return m
}

// netIfaces: antarmuka fisik (punya /sys/class/net/X/device) atau yang
// punya stanza ifupdown. Bridge Docker, veth, tailscale0 tidak ditampilkan.
func (e *Executor) netIfaces(ctx context.Context) ([]NetIface, error) {
	out, err := e.Run(ctx, "ip", "-j", "addr", "show")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Name     string `json:"ifname"`
		State    string `json:"operstate"`
		Link     string `json:"link_type"`
		Address  string `json:"address"`
		AddrInfo []struct {
			Family  string `json:"family"`
			Local   string `json:"local"`
			Prefix  int    `json:"prefixlen"`
			Dynamic bool   `json:"dynamic"`
			Scope   string `json:"scope"`
		} `json:"addr_info"`
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		return nil, err
	}
	ifupdown, _ := os.ReadFile(InterfacesFile)
	nm := map[string]bool{}
	nmConn := map[string]nmConnInfo{}
	if o, _ := e.Run(ctx, "systemctl", "is-active", "NetworkManager.service"); strings.TrimSpace(o) == "active" {
		if o, err := e.Run(ctx, "nmcli", "-t", "-f", "DEVICE,STATE", "device"); err == nil {
			for _, l := range strings.Split(o, "\n") {
				f := SplitNMTerse(l)
				if len(f) == 2 && f[0] != "" && !strings.Contains(f[1], "unmanaged") {
					nm[f[0]] = true
				}
			}
		}
		nmConn = e.nmActive(ctx)
	}
	_, nplErr := exec.LookPath("netplan")
	netplan := ""
	if fs, _ := filepath.Glob("/etc/netplan/*.yaml"); len(fs) > 0 {
		for _, f := range fs {
			b, _ := os.ReadFile(f)
			netplan += string(b)
		}
	}
	networkd := ""
	if fs, _ := filepath.Glob("/etc/systemd/network/*.network"); len(fs) > 0 {
		for _, f := range fs {
			b, _ := os.ReadFile(f)
			networkd += string(b)
		}
	}
	elsewhere := ifupdownElsewhere()

	var res []NetIface
	for _, r := range raw {
		if r.Link == "loopback" {
			continue
		}
		method := IfupdownMethod(string(ifupdown), r.Name)
		_, physErr := os.Stat(filepath.Join(SysClassNet, r.Name, "device"))
		if physErr != nil && method == "" {
			continue
		}
		n := NetIface{Name: r.Name, State: strings.ToLower(r.State), MAC: r.Address, Addrs: []string{}, Method: method}
		for _, a := range r.AddrInfo {
			if a.Scope == "link" {
				continue
			}
			n.Addrs = append(n.Addrs, a.Local+"/"+strconv.Itoa(a.Prefix))
			if a.Family == "inet" && a.Dynamic {
				n.Dynamic = true
			}
		}
		switch {
		case method != "":
			n.Backend, n.Writable = "ifupdown", true
		case elsewhere[r.Name] != "":
			n.Backend, n.Note = "ifupdown", "diatur di "+elsewhere[r.Name]+" — ubah di sana"
		case nm[r.Name] && strings.HasPrefix(nmConn[r.Name].File, NMKeyfileDir):
			n.Backend, n.Writable, n.Method = "NetworkManager", true, nmConn[r.Name].Method
		case strings.Contains(netplan, r.Name+":") && nplErr == nil && !strings.Contains(r.Name, "."):
			n.Backend, n.Writable = "netplan", true
		case nm[r.Name]:
			n.Backend, n.Note = "NetworkManager", "profil koneksinya bukan berkas di "+NMKeyfileDir+" — ubah lewat nmcli"
		case strings.Contains(netplan, r.Name+":"):
			n.Backend, n.Note = "netplan", "diatur netplan, tapi perintah netplan tidak ditemukan"
		case strings.Contains(networkd, "Name="+r.Name):
			n.Backend, n.Note = "systemd-networkd", "diatur systemd-networkd — belum didukung"
		default:
			n.Writable, n.Note = fileExists(InterfacesFile), "belum diatur di /etc/network/interfaces"
			if n.Writable {
				n.Backend = "ifupdown"
			}
		}
		res = append(res, n)
	}
	return res, nil
}

type nmConnInfo struct{ UUID, File, Method string }

// nmActive: koneksi aktif per perangkat (UUID + berkas profil + metode IPv4).
func (e *Executor) nmActive(ctx context.Context) map[string]nmConnInfo {
	m := map[string]nmConnInfo{}
	o, err := e.Run(ctx, "nmcli", "-t", "-f", "DEVICE,UUID,FILENAME", "connection", "show", "--active")
	if err != nil {
		return m
	}
	for _, l := range strings.Split(o, "\n") {
		f := SplitNMTerse(l)
		if len(f) == 3 && f[0] != "" {
			ci := nmConnInfo{UUID: f[1], File: f[2]}
			if mo, err := e.Run(ctx, "nmcli", "-g", "ipv4.method", "connection", "show", f[1]); err == nil {
				ci.Method = map[string]string{"auto": "dhcp", "manual": "static"}[strings.TrimSpace(mo)]
			}
			m[f[0]] = ci
		}
	}
	return m
}

// ifupdownElsewhere: antarmuka yang stanza-nya ada di interfaces.d/* —
// RewriteIfupdown hanya menyunting berkas utama, jadi yang ini tidak disentuh.
func ifupdownElsewhere() map[string]string {
	m := map[string]string{}
	fs, _ := filepath.Glob(filepath.Join(filepath.Dir(InterfacesFile), "interfaces.d", "*"))
	for _, f := range fs {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			w := strings.Fields(l)
			if len(w) >= 3 && w[0] == "iface" && w[2] == "inet" {
				m[w[1]] = f
			}
		}
	}
	return m
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (e *Executor) sshState(ctx context.Context) (s SSHState) {
	s = SSHState{Users: []SSHUser{}, Ports: []int{}}
	// /home tidak terlihat dari sandbox helper: dibaca lewat host ssh-keys.
	// Daftar pengguna dibaca walau sshd tidak ada (bagian Pengguna memakainya).
	defer func() {
		if self, err := os.Executable(); err == nil {
			if o, err := e.host(ctx, "ssh-keys", self, "host", "ssh-keys"); err == nil {
				_ = json.Unmarshal([]byte(o), &s.Users)
			}
		}
	}()
	out, err := e.Run(ctx, "sshd", "-T")
	if err != nil {
		return s
	}
	s.Installed = true
	eff := SSHEffective(out)
	s.Password = eff["passwordauthentication"] == "yes"
	s.RootLogin = eff["permitrootlogin"]
	if s.RootLogin == "without-password" {
		s.RootLogin = "prohibit-password"
	}
	for _, p := range strings.Fields(eff["port"]) {
		if n, err := strconv.Atoi(p); err == nil {
			s.Ports = append(s.Ports, n)
		}
	}
	if b, err := os.ReadFile(SSHDConfig); err == nil {
		s.Dropin = sshdIncludesDropins(string(b))
	}
	s.Ours = fileExists(SSHDropinFile)
	return s
}

func sshdIncludesDropins(src string) bool {
	for _, l := range strings.Split(src, "\n") {
		w := strings.Fields(l)
		if len(w) >= 2 && strings.EqualFold(w[0], "Include") && strings.Contains(w[1], "sshd_config.d/") {
			return true
		}
	}
	return false
}

func (e *Executor) fwState(ctx context.Context) FwState {
	f := FwState{Config: FwConfig{Ports: []FwPort{}}}
	if _, err := e.Run(ctx, "nft", "--version"); err == nil {
		f.Installed = true
	}
	if b, err := os.ReadFile(FirewallFile); err == nil {
		f.Config = ParseFirewall(string(b))
	}
	if _, err := e.Run(ctx, "nft", "list", "chain", "inet", "issboard", "input"); err == nil {
		f.Active = true
	}
	f.Must = e.mustPorts(ctx)
	// Port wajib tidak ditampilkan sebagai pilihan.
	var extra []FwPort
	for _, p := range f.Config.Ports {
		keep := true
		for _, m := range f.Must {
			keep = keep && m != p
		}
		if keep {
			extra = append(extra, p)
		}
	}
	f.Config.Ports = extra
	if f.Config.Ports == nil {
		f.Config.Ports = []FwPort{}
	}
	for _, u := range []string{"ufw.service", "firewalld.service"} {
		if o, _ := e.Run(ctx, "systemctl", "is-active", u); strings.TrimSpace(o) == "active" {
			f.Other = strings.TrimSuffix(u, ".service")
		}
	}
	return f
}

// mustPorts: SELALU terbuka — port SSH (dari sshd -T) dan port issboard
// (dari unit socket-nya). Firewall yang menutup keduanya ditolak di sini,
// bukan cuma diperingatkan di halaman.
func (e *Executor) mustPorts(ctx context.Context) []FwPort {
	var ps []FwPort
	if out, err := e.Run(ctx, "sshd", "-T"); err == nil {
		for _, p := range strings.Fields(SSHEffective(out)["port"]) {
			if n, err := strconv.Atoi(p); err == nil {
				ps = append(ps, FwPort{"tcp", n})
			}
		}
	}
	if len(ps) == 0 {
		ps = append(ps, FwPort{"tcp", 22})
	}
	if out, err := e.Run(ctx, "systemctl", "show", "issboard.socket", "-p", "Listen"); err == nil {
		for _, p := range ListenPorts(out) {
			dup := false
			for _, x := range ps {
				dup = dup || x == p
			}
			if !dup {
				ps = append(ps, p)
			}
		}
	}
	return ps
}

// ---------- aksi (helper) ----------

func (e *Executor) netBusy(ctx context.Context) error {
	if c, _ := ReadCheckpoint(); c != nil {
		return fmt.Errorf("perubahan sebelumnya (%s) belum dipertahankan atau dipulihkan", c.What)
	}
	if st, _ := e.jobState(ctx, JobPrefix+NetJob); st.State == "running" {
		return fmt.Errorf("perubahan jaringan sebelumnya masih berjalan")
	}
	return nil
}

func (e *Executor) sysIdentity(ctx context.Context, req Request) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	switch req.Target {
	case "hostname":
		if err := ValidHostname(req.Name); err != nil {
			return "", err
		}
		return e.host(ctx, "hostname", self, "host", "hostname", req.Name)
	case "timezone":
		if err := ValidTimezone(req.Name); err != nil {
			return "", err
		}
		out, err := e.Run(ctx, "timedatectl", "list-timezones")
		if err != nil {
			return "", err
		}
		if !contains(strings.Fields(out), req.Name) {
			return "", fmt.Errorf("zona waktu %q tidak dikenal", req.Name)
		}
		if _, err := e.Run(ctx, "timedatectl", "set-timezone", req.Name); err != nil {
			return "", err
		}
		return "zona waktu " + req.Name, nil
	case "ntp":
		on := req.Name == "on"
		if !on && req.Name != "off" {
			return "", fmt.Errorf("ntp: on atau off")
		}
		if _, err := e.Run(ctx, "timedatectl", "set-ntp", strconv.FormatBool(on)); err != nil {
			return "", fmt.Errorf("%w — sinkron waktu butuh paket systemd-timesyncd (pasang lewat Paket)", err)
		}
		return "sinkron waktu " + map[bool]string{true: "nyala", false: "mati"}[on], nil
	}
	return "", fmt.Errorf("pengaturan tidak dikenal: %q", req.Target)
}

func (e *Executor) sysNet(ctx context.Context, req Request) (string, error) {
	if err := ValidIface(req.Target); err != nil {
		return "", err
	}
	if err := e.netBusy(ctx); err != nil {
		return "", err
	}
	ifs, err := e.netIfaces(ctx)
	if err != nil {
		return "", err
	}
	var ifc *NetIface
	for i := range ifs {
		if ifs[i].Name == req.Target {
			ifc = &ifs[i]
		}
	}
	if ifc == nil {
		return "", fmt.Errorf("antarmuka %q tidak ada", req.Target)
	}
	if !ifc.Writable {
		return "", fmt.Errorf("%s: %s", ifc.Name, ifc.Note)
	}
	w, err := ParseNetWant(req.Props)
	if err != nil {
		return "", err
	}
	args := append([]string{"addr", ifc.Name, ifc.Backend}, w.Args()...)
	if _, err := e.startJob(ctx, NetJob, args...); err != nil {
		return "", err
	}
	return "perubahan jaringan diterapkan — tekan Pertahankan dalam 2 menit", nil
}

func (e *Executor) sysSSH(ctx context.Context, req Request) (string, error) {
	pw, root := req.Props["password"], req.Props["root_login"]
	if (pw != "yes" && pw != "no") || !ValidRootLogin(root) {
		return "", fmt.Errorf("pengaturan SSH tidak sah")
	}
	if err := e.netBusy(ctx); err != nil {
		return "", err
	}
	st := e.sshState(ctx)
	if !st.Installed {
		return "", fmt.Errorf("openssh-server tidak terpasang")
	}
	if !st.Dropin {
		return "", fmt.Errorf("%s tidak meng-include sshd_config.d — atur di berkas itu langsung", SSHDConfig)
	}
	if err := sshGuard(st.Users, pw == "yes", root); err != nil {
		return "", err
	}
	if _, err := e.startJob(ctx, NetJob, "ssh", pw, root); err != nil {
		return "", err
	}
	return "pengaturan SSH diterapkan — coba masuk dari terminal baru, lalu tekan Pertahankan dalam 2 menit", nil
}

// sshGuard: jangan sampai tidak ada lagi yang bisa masuk.
//   - sandi dimatikan → harus ada pengguna yang boleh masuk DAN punya kunci;
//   - root dilarang → harus ada pengguna biasa yang bisa masuk (kunci, atau
//     sandi yang tetap menyala) dan anggota grup sudo.
func sshGuard(users []SSHUser, password bool, root string) error {
	canLogin := func(u SSHUser) bool {
		if u.Name == "root" {
			if root == "no" {
				return false
			}
			return len(u.Keys) > 0 || (password && root == "yes")
		}
		return len(u.Keys) > 0 || password
	}
	if !password {
		ok := false
		for _, u := range users {
			ok = ok || (len(u.Keys) > 0 && canLogin(u))
		}
		if !ok {
			return fmt.Errorf("belum ada kunci SSH untuk pengguna yang boleh masuk — tambahkan kunci dulu, baru matikan login sandi")
		}
	}
	if root == "no" {
		ok := false
		for _, u := range users {
			ok = ok || (u.Name != "root" && u.Sudo && canLogin(u))
		}
		if !ok {
			return fmt.Errorf("belum ada pengguna anggota grup sudo yang bisa masuk — tanpa itu, root tidak terjangkau lagi")
		}
	}
	return nil
}

func (e *Executor) sysFirewall(ctx context.Context, req Request) (string, error) {
	c := FwConfig{Enabled: req.Props["enabled"] == "yes", Tailnet: req.Props["tailnet"] == "yes"}
	if len(req.Ports) > 40 {
		return "", fmt.Errorf("paling banyak 40 port")
	}
	for _, p := range req.Ports {
		fp, err := ParseFwPort(p)
		if err != nil {
			return "", err
		}
		c.Ports = append(c.Ports, fp)
	}
	if err := e.netBusy(ctx); err != nil {
		return "", err
	}
	f := e.fwState(ctx)
	if !f.Installed {
		return "", fmt.Errorf("nftables tidak terpasang — pasang paket nftables lewat Paket (APT)")
	}
	if f.Other != "" {
		return "", fmt.Errorf("%s aktif — atur firewall di sana, issboard tidak menimpanya", f.Other)
	}
	args := []string{"fw", map[bool]string{true: "on", false: "off"}[c.Enabled], map[bool]string{true: "tailnet", false: "-"}[c.Tailnet]}
	for _, p := range c.Ports {
		args = append(args, p.String())
	}
	if _, err := e.startJob(ctx, NetJob, args...); err != nil {
		return "", err
	}
	return "firewall diterapkan — tekan Pertahankan dalam 2 menit", nil
}

func (e *Executor) sysKey(ctx context.Context, req Request, add bool) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if add {
		k, err := ParseSSHKey(req.Name)
		if err != nil {
			return "", err
		}
		return e.host(ctx, "ssh-key", self, "host", "ssh-key-add", req.Target, k)
	}
	if !strings.HasPrefix(req.Name, "SHA256:") || len(req.Name) > 60 {
		return "", fmt.Errorf("sidik jari kunci tidak sah")
	}
	return e.host(ctx, "ssh-key", self, "host", "ssh-key-del", req.Target, req.Name)
}

// ---------- job "net" (namespace host, root) ----------

func runNetJob(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("argumen job net kosong")
	}
	switch args[0] {
	case "addr":
		return netJobAddr(args[1:])
	case "ssh":
		return netJobSSH(args[1:])
	case "fw":
		return netJobFW(args[1:])
	}
	return fmt.Errorf("job net tidak dikenal: %q", args[0])
}

func netJobAddr(a []string) error {
	if len(a) != 2+netWantArgs || ValidIface(a[0]) != nil {
		return fmt.Errorf("argumen tidak sah: %v", a)
	}
	iface, backend := a[0], a[1]
	w, err := NetWantFromArgs(a[2:])
	if err != nil {
		return err
	}
	what := iface + " → DHCP"
	if w.S4 != nil {
		what = iface + " → " + w.S4.Prefix.String() + " via " + w.S4.Gateway.String()
	}
	switch w.Mode6 {
	case "auto":
		what += ", IPv6 otomatis"
	case "static":
		what += ", " + w.S6.Prefix.String()
	}
	c := &Checkpoint{Kind: "net", What: what, Iface: iface, Backend: backend}
	if w.S4 != nil {
		c.NewAddr = w.S4.Prefix.Addr().String()
	}
	switch backend {
	case "ifupdown":
		return netAddrIfupdown(c, w)
	case "NetworkManager":
		return netAddrNM(c, w)
	case "netplan":
		return netAddrNetplan(c, w)
	}
	return fmt.Errorf("backend jaringan %q tidak didukung", backend)
}

func netAddrIfupdown(c *Checkpoint, w NetWant) error {
	iface := c.Iface
	src, err := os.ReadFile(InterfacesFile)
	if err != nil {
		return err
	}
	if f := ifupdownElsewhere()[iface]; f != "" {
		return fmt.Errorf("%s diatur di %s — tidak diubah", iface, f)
	}
	files := []string{InterfacesFile}
	writeResolv := false
	if w.S4 != nil && len(w.S4.DNS) > 0 {
		if _, err := exec.LookPath("resolvconf"); err != nil {
			if fi, err := os.Lstat(ResolvFile); err == nil && fi.Mode().IsRegular() {
				writeResolv = true
				files = append(files, ResolvFile)
			}
		}
	}
	if err := beginCheckpoint(c, files, true); err != nil {
		return err
	}
	step("melepas " + iface + " (config lama)")
	_ = sh("ifdown", "--force", iface)
	step("menulis " + InterfacesFile)
	out := RewriteIfupdown(string(src), iface, w.S4)
	fmt.Print(ifupdownBlock(iface, w.S4))
	if w.Mode6 != "" {
		out = RewriteIfupdown6(out, iface, w.Mode6, w.S6)
		fmt.Print(ifupdownBlock6(iface, w.Mode6, w.S6))
	}
	if err := writeAtomic(InterfacesFile, []byte(out), 0o644); err != nil {
		return failRevert(err)
	}
	if writeResolv {
		b, _ := os.ReadFile(ResolvFile)
		if err := writeAtomic(ResolvFile, []byte(RewriteResolv(string(b), w.S4.DNS)), 0o644); err != nil {
			return failRevert(err)
		}
	}
	step("menyalakan " + iface)
	if err := sh("ifup", iface); err != nil {
		return failRevert(err)
	}
	return netDone(iface)
}

func netDone(iface string) error {
	_ = sh("ip", "addr", "show", iface)
	fmt.Println("\nhalaman ini harus menekan Pertahankan dalam 2 menit, kalau tidak config lama kembali")
	return nil
}

// netAddrNM: nmcli connection modify pada profil di system-connections,
// lalu device reapply (tanpa memutus koneksi bila bisa).
func netAddrNM(c *Checkpoint, w NetWant) error {
	ci, ok := (&Executor{Run: RunOut}).nmActive(context.Background())[c.Iface]
	if !ok || !strings.HasPrefix(ci.File, NMKeyfileDir) {
		return fmt.Errorf("profil NetworkManager %s tidak ditemukan di %s", c.Iface, NMKeyfileDir)
	}
	c.Conn = ci.UUID
	if err := beginCheckpoint(c, []string{ci.File}, true); err != nil {
		return err
	}
	step("mengubah profil " + ci.File)
	if err := sh("nmcli", NMModifyArgs(ci.UUID, w)...); err != nil {
		return failRevert(err)
	}
	step("menerapkan ke " + c.Iface)
	if err := sh("nmcli", "device", "reapply", c.Iface); err != nil {
		if err := sh("nmcli", "connection", "up", ci.UUID); err != nil {
			return failRevert(err)
		}
	}
	return netDone(c.Iface)
}

// netAddrNetplan: `netplan set` (menyunting berkas tempat antarmuka itu
// didefinisikan) lalu `netplan apply`. Semua berkas /etc/netplan dicadangkan.
func netAddrNetplan(c *Checkpoint, w NetWant) error {
	section := ""
	for _, s := range NetplanSections {
		if out, err := exec.Command("netplan", "get", s+"."+c.Iface).Output(); err == nil && strings.TrimSpace(string(out)) != "null" && strings.TrimSpace(string(out)) != "" {
			section = s
			break
		}
	}
	if section == "" {
		return fmt.Errorf("%s tidak ditemukan di konfigurasi netplan", c.Iface)
	}
	p := section + "." + c.Iface
	ao, _ := exec.Command("netplan", "get", p+".addresses").Output()
	ro, _ := exec.Command("netplan", "get", p+".routes").Output()
	routes, ok := NetplanRoutes(string(ro))
	if !ok {
		return fmt.Errorf("rute %s memakai pengaturan lanjutan — ubah di berkas netplan langsung", c.Iface)
	}
	sets, err := NetplanSets(section, c.Iface, w, NetplanList(string(ao)), routes)
	if err != nil {
		return err
	}
	files, _ := filepath.Glob("/etc/netplan/*.yaml")
	if !contains(files, "/etc/netplan/70-netplan-set.yaml") {
		files = append(files, "/etc/netplan/70-netplan-set.yaml")
	}
	if err := beginCheckpoint(c, files, true); err != nil {
		return err
	}
	step("netplan set")
	for _, s := range sets {
		if err := sh("netplan", "set", s); err != nil {
			return failRevert(err)
		}
	}
	step("netplan apply")
	if err := sh("netplan", "apply"); err != nil {
		return failRevert(err)
	}
	return netDone(c.Iface)
}

// reapplyNet: terapkan ulang berkas jaringan yang baru dipulihkan.
func reapplyNet(c *Checkpoint) {
	var cmds [][]string
	switch c.Backend {
	case "NetworkManager":
		cmds = [][]string{{"nmcli", "connection", "reload"}, {"nmcli", "connection", "up", c.Conn}}
	case "netplan":
		cmds = [][]string{{"netplan", "apply"}}
	default:
		cmds = [][]string{{"ifup", c.Iface}}
	}
	for _, cm := range cmds {
		if out, err := exec.Command(cm[0], cm[1:]...).CombinedOutput(); err != nil {
			fmt.Printf("%s: %v: %s\n", strings.Join(cm, " "), err, out)
		}
	}
}

// failRevert: penerapan gagal di tengah jalan — pulihkan SEKARANG, jangan
// menunggu timer.
func failRevert(err error) error {
	fmt.Printf("\n✗ gagal: %v — memulihkan config lama sekarang\n", err)
	if rerr := Revert(); rerr != nil {
		return fmt.Errorf("%v; pemulihan juga gagal: %v", err, rerr)
	}
	return fmt.Errorf("%v (config lama sudah dipulihkan)", err)
}

func reloadSSH() {
	for _, u := range []string{"ssh.service", "sshd.service"} {
		if exec.Command("systemctl", "reload", u).Run() == nil {
			fmt.Println("sshd dimuat ulang (" + u + ")")
			return
		}
	}
	fmt.Println("⚠ sshd tidak bisa dimuat ulang")
}

func netJobSSH(a []string) error {
	if len(a) != 2 || (a[0] != "yes" && a[0] != "no") || !ValidRootLogin(a[1]) {
		return fmt.Errorf("argumen tidak sah: %v", a)
	}
	users, err := sshUsers()
	if err != nil {
		return err
	}
	if err := sshGuard(users, a[0] == "yes", a[1]); err != nil {
		return err
	}
	c := &Checkpoint{Kind: "ssh", What: "SSH: login sandi " + map[string]string{"yes": "nyala", "no": "mati"}[a[0]] + ", root " + a[1]}
	if err := beginCheckpoint(c, []string{SSHDropinFile}, true); err != nil {
		return err
	}
	body := SSHDropin(a[0] == "yes", a[1])
	fmt.Print(body)
	if err := writeAtomic(SSHDropinFile, []byte(body), 0o644); err != nil {
		return failRevert(err)
	}
	step("sshd -t")
	if err := sh("sshd", "-t"); err != nil {
		return failRevert(err)
	}
	reloadSSH()
	fmt.Println("\ncoba masuk lewat SSH dari terminal BARU (jangan tutup yang lama), lalu tekan Pertahankan")
	return nil
}

func applyFirewallFile() {
	if _, err := os.Stat(FirewallFile); err != nil {
		_ = exec.Command("nft", "delete", "table", "inet", "issboard").Run()
		fmt.Println("tabel inet issboard dilepas")
		return
	}
	if out, err := exec.Command("nft", "-f", FirewallFile).CombinedOutput(); err != nil {
		fmt.Printf("⚠ nft -f: %v: %s\n", err, out)
	}
}

func netJobFW(a []string) error {
	if len(a) < 2 || (a[0] != "on" && a[0] != "off") || (a[1] != "tailnet" && a[1] != "-") {
		return fmt.Errorf("argumen tidak sah: %v", a)
	}
	c := FwConfig{Enabled: a[0] == "on", Tailnet: a[1] == "tailnet"}
	for _, p := range a[2:] {
		fp, err := ParseFwPort(p)
		if err != nil {
			return err
		}
		c.Ports = append(c.Ports, fp)
	}
	e := NewExecutor()
	must := e.mustPorts(context.Background())
	fmt.Printf("selalu terbuka: %v\n", must)
	body := RenderFirewall(c, must)
	ck := &Checkpoint{Kind: "fw", What: "firewall " + map[bool]string{true: "nyala", false: "mati"}[c.Enabled]}
	if err := beginCheckpoint(ck, []string{FirewallFile, NftConf}, c.Enabled); err != nil {
		return err
	}
	tmp := FirewallFile + ".baru"
	if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
		return failRevert(err)
	}
	defer os.Remove(tmp)
	step("nft -c (periksa tanpa menerapkan)")
	if err := sh("nft", "-c", "-f", tmp); err != nil {
		return failRevert(err)
	}
	fmt.Print(body)
	if err := os.Rename(tmp, FirewallFile); err != nil {
		return failRevert(err)
	}
	step("menerapkan")
	if err := sh("nft", "-f", FirewallFile); err != nil {
		return failRevert(err)
	}
	if c.Enabled {
		// Dimuat saat boot lewat nftables.service. Tidak di-start sekarang:
		// "flush ruleset" di nftables.conf akan ikut menghapus aturan Docker.
		src, _ := os.ReadFile(NftConf)
		if out, changed := AddNftInclude(string(src)); changed {
			if err := writeAtomic(NftConf, []byte(out), 0o755); err != nil {
				return failRevert(err)
			}
			fmt.Println("include ditambahkan ke " + NftConf)
		}
		_ = sh("systemctl", "enable", "nftables.service")
		fmt.Println("\nport yang diterbitkan container Docker TIDAK disaring aturan ini (Docker memakai rantai FORWARD)")
		fmt.Println("halaman ini harus menekan Pertahankan dalam 2 menit, kalau tidak aturan lama kembali")
	} else {
		// Mematikan tidak bisa memutus akses: tidak perlu menunggu.
		_ = os.RemoveAll(CheckpointDir)
	}
	return nil
}

// ---------- `issboard-helper host …` (namespace host, root) ----------

// HostCmd: subperintah kecil yang butuh /home atau /etc yang bisa ditulis.
// Dinyalakan helper lewat systemd-run --pipe --wait; argumen dicek ulang.
func HostCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("perintah host kosong")
	}
	switch {
	case args[0] == "ssh-keys" && len(args) == 1:
		us, err := sshUsers()
		if err != nil {
			return err
		}
		b, _ := json.Marshal(us)
		fmt.Println(string(b))
		return nil
	case args[0] == "ssh-key-add" && len(args) == 3:
		return sshKeyAdd(args[1], args[2])
	case args[0] == "ssh-key-del" && len(args) == 3:
		return sshKeyDel(args[1], args[2])
	case args[0] == "user-add" && len(args) == 3:
		return userAdd(args[1], args[2])
	case args[0] == "sudo" && len(args) == 3:
		return sudoSet(args[1], args[2] == "on")
	case args[0] == "hostname" && len(args) == 2:
		return setHostname(args[1])
	}
	return fmt.Errorf("perintah host tidak dikenal: %v", args)
}

type passwdEntry struct {
	Name, Home, Shell string
	UID, GID          int
}

// loginUsers: root + pengguna biasa (UID 1000–59999) dengan shell sungguhan.
func loginUsers() ([]passwdEntry, error) {
	b, err := os.ReadFile(PasswdFile)
	if err != nil {
		return nil, err
	}
	var us []passwdEntry
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Split(l, ":")
		if len(f) < 7 {
			continue
		}
		uid, _ := strconv.Atoi(f[2])
		gid, _ := strconv.Atoi(f[3])
		sh := f[6]
		if strings.HasSuffix(sh, "nologin") || strings.HasSuffix(sh, "/false") || sh == "" {
			continue
		}
		if uid == 0 && f[0] == "root" || uid >= 1000 && uid < 60000 {
			us = append(us, passwdEntry{f[0], f[5], sh, uid, gid})
		}
	}
	return us, nil
}

func sudoMembers() map[string]bool {
	m := map[string]bool{}
	b, _ := os.ReadFile(GroupFile)
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Split(l, ":")
		if len(f) == 4 && (f[0] == "sudo" || f[0] == "wheel") {
			for _, u := range strings.Split(f[3], ",") {
				if u != "" {
					m[u] = true
				}
			}
		}
	}
	return m
}

func keyFile(u passwdEntry) string { return filepath.Join(u.Home, ".ssh", "authorized_keys") }

// sshFingerprint: seperti `ssh-keygen -l` — SHA256 dari blob, base64 tanpa '='.
func sshFingerprint(blob64 string) string {
	b, err := base64.StdEncoding.DecodeString(blob64)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(h[:])
}

// parseAuthorizedKeys: baris kunci (opsi di depan dikenali, ditandai).
func parseAuthorizedKeys(src string) []SSHKey {
	var ks []SSHKey
	for _, l := range strings.Split(src, "\n") {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		w := strings.Fields(t)
		opts := false
		for len(w) > 1 && !sshKeyTypes[w[0]] && !strings.HasPrefix(w[0], "ssh-") && !strings.HasPrefix(w[0], "ecdsa-") {
			w, opts = w[1:], true
		}
		if len(w) < 2 {
			continue
		}
		ks = append(ks, SSHKey{Type: w[0], Fingerprint: sshFingerprint(w[1]), Comment: strings.Join(w[2:], " "), Options: opts})
	}
	return ks
}

func sshUsers() ([]SSHUser, error) {
	us, err := loginUsers()
	if err != nil {
		return nil, err
	}
	sudo := sudoMembers()
	res := []SSHUser{}
	for _, u := range us {
		su := SSHUser{Name: u.Name, Sudo: sudo[u.Name] || u.UID == 0, Keys: []SSHKey{}}
		if b, err := os.ReadFile(keyFile(u)); err == nil {
			su.Keys = append(su.Keys, parseAuthorizedKeys(string(b))...)
		}
		res = append(res, su)
	}
	sort.SliceStable(res, func(i, j int) bool { return res[i].Name != "root" && res[j].Name == "root" })
	return res, nil
}

func findUser(name string) (passwdEntry, error) {
	us, err := loginUsers()
	if err != nil {
		return passwdEntry{}, err
	}
	for _, u := range us {
		if u.Name == name {
			return u, nil
		}
	}
	return passwdEntry{}, fmt.Errorf("pengguna %q bukan pengguna yang bisa masuk", name)
}

// safeSSHDir: ~/.ssh ada (dibuat bila perlu) dan BUKAN symlink — root yang
// menulis lewat symlink milik pengguna bisa diarahkan ke berkas mana saja.
func safeSSHDir(u passwdEntry) (string, error) {
	if fi, err := os.Lstat(u.Home); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("folder rumah %s tidak ada", u.Home)
	}
	dir := filepath.Join(u.Home, ".ssh")
	fi, err := os.Lstat(dir)
	switch {
	case os.IsNotExist(err):
		if err := os.Mkdir(dir, 0o700); err != nil {
			return "", err
		}
		if err := os.Lchown(dir, u.UID, u.GID); err != nil {
			return "", err
		}
	case err != nil:
		return "", err
	case !fi.IsDir():
		return "", fmt.Errorf("%s bukan folder biasa (symlink?) — tidak disentuh", dir)
	}
	if fi, err := os.Lstat(filepath.Join(dir, "authorized_keys")); err == nil && !fi.Mode().IsRegular() {
		return "", fmt.Errorf("authorized_keys %s bukan berkas biasa — tidak disentuh", u.Name)
	}
	return dir, nil
}

func sshKeyAdd(name, key string) error {
	k, err := ParseSSHKey(key)
	if err != nil {
		return err
	}
	u, err := findUser(name)
	if err != nil {
		return err
	}
	dir, err := safeSSHDir(u)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "authorized_keys")
	old, _ := os.ReadFile(path)
	fp := sshFingerprint(strings.Fields(k)[1])
	for _, x := range parseAuthorizedKeys(string(old)) {
		if x.Fingerprint == fp {
			return fmt.Errorf("kunci itu sudah ada untuk %s", name)
		}
	}
	body := string(old)
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	body += k + "\n"
	if err := writeAtomic(path, []byte(body), 0o600); err != nil {
		return err
	}
	if err := os.Lchown(path, u.UID, u.GID); err != nil {
		return err
	}
	fmt.Printf("kunci %s ditambahkan untuk %s\n", fp, name)
	return nil
}

func sshKeyDel(name, fp string) error {
	u, err := findUser(name)
	if err != nil {
		return err
	}
	dir, err := safeSSHDir(u)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "authorized_keys")
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// Penjaga: login sandi mati + ini kunci terakhir yang bisa dipakai masuk.
	users, err := sshUsers()
	if err != nil {
		return err
	}
	out, _ := exec.Command("sshd", "-T").Output()
	eff := SSHEffective(string(out))
	for i := range users {
		if users[i].Name != name {
			continue
		}
		var keep []SSHKey
		for _, k := range users[i].Keys {
			if k.Fingerprint != fp {
				keep = append(keep, k)
			}
		}
		users[i].Keys = keep
	}
	root := eff["permitrootlogin"]
	if root == "without-password" {
		root = "prohibit-password"
	}
	if eff["passwordauthentication"] == "no" {
		if err := sshGuard(users, false, root); err != nil {
			return fmt.Errorf("ini kunci terakhir yang bisa dipakai masuk selagi login sandi mati — tidak dihapus")
		}
	}
	var lines []string
	found := false
	for _, l := range strings.Split(strings.TrimRight(string(old), "\n"), "\n") {
		if ks := parseAuthorizedKeys(l); len(ks) == 1 && ks[0].Fingerprint == fp {
			found = true
			continue
		}
		lines = append(lines, l)
	}
	if !found {
		return fmt.Errorf("kunci %s tidak ada di %s", fp, name)
	}
	if err := writeAtomic(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	if err := os.Lchown(path, u.UID, u.GID); err != nil {
		return err
	}
	fmt.Printf("kunci %s dihapus dari %s\n", fp, name)
	return nil
}

// setHostname: hostnamectl + baris 127.0.1.1 di /etc/hosts (Debian),
// supaya sudo tidak mengeluh "unable to resolve host".
func setHostname(name string) error {
	if err := ValidHostname(name); err != nil {
		return err
	}
	old, _ := os.Hostname()
	if out, err := exec.Command("hostnamectl", "set-hostname", name).CombinedOutput(); err != nil {
		return fmt.Errorf("hostnamectl: %v: %s", err, out)
	}
	b, err := os.ReadFile("/etc/hosts")
	if err == nil {
		out, changed := RewriteHosts(string(b), old, name)
		if changed {
			if err := writeAtomic("/etc/hosts", []byte(out), 0o644); err != nil {
				return err
			}
		}
	}
	fmt.Printf("nama host %s → %s\n", old, name)
	return nil
}

// RewriteHosts mengganti nama lama di baris 127.0.1.1 (juga bentuk
// "lama.domain" → "baru.domain"), atau menambahkan baris itu.
func RewriteHosts(src, old, name string) (string, bool) {
	lines := strings.Split(strings.TrimRight(src, "\n"), "\n")
	for i, l := range lines {
		w := strings.Fields(l)
		if len(w) >= 1 && w[0] == "127.0.1.1" {
			hit := false
			for j := 1; j < len(w); j++ {
				if w[j] == old {
					w[j], hit = name, true
				} else if old != "" && strings.HasPrefix(w[j], old+".") {
					w[j], hit = name+strings.TrimPrefix(w[j], old), true
				}
			}
			if !hit {
				w = []string{"127.0.1.1", name}
			}
			lines[i] = w[0] + "\t" + strings.Join(w[1:], " ")
			return strings.Join(lines, "\n") + "\n", true
		}
	}
	// Disisipkan setelah baris localhost IPv4.
	for i, l := range lines {
		if w := strings.Fields(l); len(w) >= 1 && w[0] == "127.0.0.1" {
			lines = append(lines[:i+1], append([]string{"127.0.1.1\t" + name}, lines[i+1:]...)...)
			return strings.Join(lines, "\n") + "\n", true
		}
	}
	return strings.Join(append(lines, "127.0.1.1\t"+name), "\n") + "\n", true
}
