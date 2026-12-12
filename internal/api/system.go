package api

// Fase 10D — jaringan & dasar host. Kelas aksi:
//   - nama host, zona waktu, NTP: B (mutate)
//   - IP, SSH (pengaturan & kunci), firewall: S (mutateS); IP, SSH, dan
//     firewall juga lewat checkpoint pulih-otomatis di helper.
//   - Pertahankan / Pulihkan sekarang: B — hanya menjawab checkpoint.

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/legendia93/issboard/internal/ops"
)

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, demoSystem())
		return
	}
	s.helperJSON(w, r, ops.Request{Action: ops.SysStatus})
}

// handleCheckpoint dibaca langsung dari manifest (0640 root:issboard), tanpa
// helper: banner "Pertahankan" mempollnya tiap beberapa detik.
func (s *Server) handleCheckpoint(w http.ResponseWriter, r *http.Request) {
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, map[string]any{"checkpoint": nil})
		return
	}
	c, err := ops.ReadCheckpoint()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"checkpoint": nil, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checkpoint": c, "now": time.Now()})
}

func (s *Server) actSysIdentity(r *http.Request, actor string) (string, error) {
	var b struct {
		What  string `json:"what"`
		Value string `json:"value"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	switch b.What {
	case "hostname":
		if err := ops.ValidHostname(b.Value); err != nil {
			return "", bad("%v", err)
		}
	case "timezone":
		if err := ops.ValidTimezone(b.Value); err != nil {
			return "", bad("%v", err)
		}
	case "ntp":
		if b.Value != "on" && b.Value != "off" {
			return "", bad("ntp: on atau off")
		}
	default:
		return "", bad("pengaturan tidak dikenal: %q", b.What)
	}
	if s.conf().Demo {
		return demoOut(ops.SysIdentity, b.What+" "+b.Value), nil
	}
	return s.helper(r, ops.Request{Action: ops.SysIdentity, Target: b.What, Name: b.Value, Actor: actor})
}

func (s *Server) actSysNet(r *http.Request, actor string) (string, error) {
	var b struct {
		Iface    string `json:"iface"`
		Mode     string `json:"mode"`
		Address  string `json:"address"`
		Gateway  string `json:"gateway"`
		DNS      string `json:"dns"`
		Mode6    string `json:"mode6"`
		Address6 string `json:"address6"`
		Gateway6 string `json:"gateway6"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if err := ops.ValidIface(b.Iface); err != nil {
		return "", bad("%v", err)
	}
	props := map[string]string{"mode": b.Mode, "address": b.Address, "gateway": b.Gateway, "dns": strings.Join(splitList(b.DNS), " "),
		"mode6": b.Mode6, "address6": b.Address6, "gateway6": b.Gateway6}
	if _, err := ops.ParseNetWant(props); err != nil {
		return "", bad("%v", err)
	}
	if s.conf().Demo {
		return demoOut(ops.SysNet, b.Iface+" "+b.Mode+" "+b.Mode6), nil
	}
	return s.helper(r, ops.Request{Action: ops.SysNet, Target: b.Iface, Actor: actor, Props: props})
}

// splitList: "1.1.1.1, 9.9.9.9" → [1.1.1.1 9.9.9.9].
func splitList(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
}

func (s *Server) actSysSSH(r *http.Request, actor string) (string, error) {
	var b struct {
		Password  bool   `json:"password"`
		RootLogin string `json:"root_login"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if !ops.ValidRootLogin(b.RootLogin) {
		return "", bad("root_login: yes, prohibit-password, atau no")
	}
	if s.conf().Demo {
		return demoOut(ops.SysSSH, b.RootLogin), nil
	}
	pw := "no"
	if b.Password {
		pw = "yes"
	}
	return s.helper(r, ops.Request{Action: ops.SysSSH, Actor: actor, Props: map[string]string{"password": pw, "root_login": b.RootLogin}})
}

func (s *Server) actSysKey(add bool) func(r *http.Request, actor string) (string, error) {
	return func(r *http.Request, actor string) (string, error) {
		var b struct {
			User        string `json:"user"`
			Key         string `json:"key"`
			Fingerprint string `json:"fingerprint"`
		}
		if err := decode(r, &b); err != nil {
			return "", err
		}
		if b.User == "" || len(b.User) > 32 {
			return "", bad("pilih penggunanya")
		}
		action, val := ops.SysKeyDel, b.Fingerprint
		if add {
			k, err := ops.ParseSSHKey(b.Key)
			if err != nil {
				return "", bad("%v", err)
			}
			action, val = ops.SysKeyAdd, k
		}
		if s.conf().Demo {
			return demoOut(action, b.User), nil
		}
		return s.helper(r, ops.Request{Action: action, Target: b.User, Name: val, Actor: actor})
	}
}

func (s *Server) actSysFirewall(r *http.Request, actor string) (string, error) {
	var b struct {
		Enabled bool     `json:"enabled"`
		Tailnet bool     `json:"tailnet"`
		Ports   []string `json:"ports"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if len(b.Ports) > 40 {
		return "", bad("paling banyak 40 port")
	}
	for _, p := range b.Ports {
		if _, err := ops.ParseFwPort(p); err != nil {
			return "", bad("%v", err)
		}
	}
	if s.conf().Demo {
		return demoOut(ops.SysFirewall, ""), nil
	}
	yes := map[bool]string{true: "yes", false: "no"}
	return s.helper(r, ops.Request{Action: ops.SysFirewall, Actor: actor, Ports: b.Ports,
		Props: map[string]string{"enabled": yes[b.Enabled], "tailnet": yes[b.Tailnet]}})
}

func (s *Server) actSysKeep(r *http.Request, actor string) (string, error) {
	return s.sysCheckpoint(r, ops.SysKeep, actor)
}

func (s *Server) actSysRevert(r *http.Request, actor string) (string, error) {
	return s.sysCheckpoint(r, ops.SysRevertNow, actor)
}

func (s *Server) sysCheckpoint(r *http.Request, action, actor string) (string, error) {
	if s.conf().Demo {
		return demoOut(action, ""), nil
	}
	return s.helper(r, ops.Request{Action: action, Actor: actor})
}

func demoSystem() ops.SysState {
	return ops.SysState{
		Hostname: "demo-host", Timezone: "Asia/Jakarta", NTP: true, NTPSynced: true, CanNTP: true,
		Timezones: []string{"Asia/Jakarta", "Asia/Makassar", "Asia/Jayapura", "UTC"},
		Ifaces: []ops.NetIface{
			{Name: "enp1s0", State: "up", MAC: "52:54:00:12:34:56", Addrs: []string{"192.168.1.20/24", "2001:db8::20/64"}, Dynamic: true,
				Backend: "ifupdown", Method: "dhcp", Writable: true},
			{Name: "enp2s0", State: "down", MAC: "52:54:00:ab:cd:ef", Addrs: []string{}, Backend: "NetworkManager",
				Method: "dhcp", Writable: true},
		},
		Gateway: "192.168.1.1", GatewayDev: "enp1s0", DNS: []string{"192.168.1.1"},
		SSH: ops.SSHState{Installed: true, Password: true, RootLogin: "prohibit-password", Ports: []int{22}, Dropin: true,
			Users: []ops.SSHUser{
				{Name: "admin", Sudo: true, Keys: []ops.SSHKey{{Type: "ssh-ed25519", Fingerprint: "SHA256:LAuQXJ+RH95F8pDi4y6YYOP6zIsp9hFvXGXIKTUw4qg", Comment: "admin@laptop"}}},
				{Name: "root", Sudo: true, Keys: []ops.SSHKey{}},
			}},
		SudoInstalled: true, SudoGroup: "sudo",
		Firewall: ops.FwState{Installed: true, Config: ops.FwConfig{Ports: []ops.FwPort{}},
			Must: []ops.FwPort{{Proto: "tcp", Port: 22}, {Proto: "tcp", Port: 9955}}},
	}
}

// ---------- swap & locale (B) ----------

func (s *Server) handleSystemBase(w http.ResponseWriter, r *http.Request) {
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, demoBase())
		return
	}
	s.helperJSON(w, r, ops.Request{Action: ops.SysBase})
}

func (s *Server) actSysSwap(r *http.Request, actor string) (string, error) {
	var b struct {
		Kind  string `json:"kind"`  // zram | file
		Value string `json:"value"` // on|off (zram), GiB|off (file)
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	switch b.Kind {
	case "zram":
		if b.Value != "on" && b.Value != "off" {
			return "", bad("zram: on atau off")
		}
	case "file":
		if b.Value != "off" {
			n, err := strconv.Atoi(b.Value)
			if err != nil || n < ops.SwapMinGiB || n > ops.SwapMaxGiB {
				return "", bad("ukuran swapfile %d–%d GiB", ops.SwapMinGiB, ops.SwapMaxGiB)
			}
		}
	default:
		return "", bad("jenis swap: zram atau file")
	}
	if s.conf().Demo {
		return demoOut(ops.SysSwap, b.Kind+" "+b.Value), nil
	}
	return s.helper(r, ops.Request{Action: ops.SysSwap, Target: b.Kind, Name: b.Value, Actor: actor})
}

func (s *Server) actSysLocale(r *http.Request, actor string) (string, error) {
	var b struct {
		Locale string `json:"locale"`
		Mode   string `json:"mode"` // add | default
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if !ops.ValidLocale(b.Locale) {
		return "", bad("locale tidak sah: %q (contoh id_ID.UTF-8)", b.Locale)
	}
	if b.Mode != "add" && b.Mode != "default" {
		return "", bad("mode: add atau default")
	}
	if s.conf().Demo {
		return demoOut(ops.SysLocale, b.Locale+" "+b.Mode), nil
	}
	return s.helper(r, ops.Request{Action: ops.SysLocale, Target: b.Locale, Name: b.Mode, Actor: actor})
}

func demoBase() ops.BaseState {
	return ops.BaseState{
		MemTotal: 8 << 30,
		Swaps:    []ops.SwapDev{},
		RootFS:   "ext4", RootFree: 41 << 30, ZramInstalled: false,
		Lang:         "en_US.UTF-8",
		Generated:    []string{"C.UTF-8", "en_US.UTF-8"},
		Supported:    []string{"C.UTF-8", "en_GB.UTF-8", "en_US.UTF-8", "id_ID.UTF-8", "ms_MY.UTF-8"},
		LocaleGenBin: true,
	}
}

// ---------- pengguna & sudo (S) ----------

func (s *Server) actSysUserAdd(r *http.Request, actor string) (string, error) {
	var b struct {
		Name     string `json:"name"`
		Password string `json:"password"`
		Sudo     bool   `json:"sudo"`
		Key      string `json:"key"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if err := ops.ValidUnixName(b.Name); err != nil {
		return "", bad("%v", err)
	}
	if err := ops.ValidUserPassword(b.Password); err != nil {
		return "", bad("%v", err)
	}
	if strings.TrimSpace(b.Key) != "" {
		if _, err := ops.ParseSSHKey(b.Key); err != nil {
			return "", bad("%v", err)
		}
	}
	if s.conf().Demo {
		return demoOut(ops.SysUserAdd, b.Name), nil
	}
	mode := "nosudo"
	if b.Sudo {
		mode = "sudo"
	}
	return s.helper(r, ops.Request{Action: ops.SysUserAdd, Target: b.Name, Name: mode, Secret: b.Password,
		Props: map[string]string{"key": strings.TrimSpace(b.Key)}, Actor: actor})
}

func (s *Server) actSysSudo(r *http.Request, actor string) (string, error) {
	var b struct {
		User string `json:"user"`
		Sudo bool   `json:"sudo"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if b.User == "" || len(b.User) > 32 {
		return "", bad("pilih penggunanya")
	}
	if s.conf().Demo {
		return demoOut(ops.SysSudo, b.User), nil
	}
	return s.helper(r, ops.Request{Action: ops.SysSudo, Target: b.User, Name: map[bool]string{true: "on", false: "off"}[b.Sudo], Actor: actor})
}
