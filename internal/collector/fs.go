package collector

// Filesystem biasa (ext4, xfs, btrfs, …): ukuran, terpakai, sisa, inode.
// Murah — satu statfs per mount, tanpa root, tanpa menyentuh isi disk —
// jadi dibaca langsung tiap pengambilan, seperti pool ZFS.

import (
	"os"
	"sort"
	"strings"
	"syscall"
)

type Filesystem struct {
	Mount      string `json:"mount"`
	Device     string `json:"device"`
	Type       string `json:"type"`
	Size       int64  `json:"size"`
	Used       int64  `json:"used"`
	Avail      int64  `json:"avail"`
	Inodes     int64  `json:"inodes,omitempty"`
	InodesUsed int64  `json:"inodes_used,omitempty"`
}

// UsedPct seperti kolom Use% di df: terpakai dibanding yang boleh dipakai
// pengguna biasa (blok cadangan root tidak dihitung sebagai ruang).
func (f Filesystem) UsedPct() int {
	if f.Used+f.Avail <= 0 {
		return 0
	}
	return int((f.Used*100 + f.Used + f.Avail - 1) / (f.Used + f.Avail))
}

// realFS: filesystem yang menyimpan data di disk. ZFS sengaja tidak ada —
// dataset sudah tampil sebagai pool & dataset.
var realFS = map[string]bool{
	"ext2": true, "ext3": true, "ext4": true, "xfs": true, "btrfs": true, "f2fs": true,
	"vfat": true, "exfat": true, "ntfs": true, "ntfs3": true, "fuseblk": true,
}

var MountsFile = "/proc/self/mounts"

type mountEntry struct{ Device, Mount, Type string }

// ParseMounts menyaring /proc/self/mounts ke filesystem disk sungguhan, satu
// per device: bind mount (Docker memasang banyak) memakai device yang sama,
// dan yang dipertahankan adalah mountpoint terpendek.
func ParseMounts(src string) []mountEntry {
	byDev := map[string]mountEntry{}
	for _, l := range strings.Split(src, "\n") {
		f := strings.Fields(l)
		if len(f) < 3 || !realFS[f[2]] {
			continue
		}
		m := mountEntry{Device: unescapeMount(f[0]), Mount: unescapeMount(f[1]), Type: f[2]}
		if cur, ok := byDev[m.Device]; ok && len(cur.Mount) <= len(m.Mount) {
			continue
		}
		byDev[m.Device] = m
	}
	out := make([]mountEntry, 0, len(byDev))
	for _, m := range byDev {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mount < out[j].Mount })
	return out
}

// unescapeMount: /proc/mounts menulis spasi sebagai \040, tab \011, dst.
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && isOct(s[i+1]) && isOct(s[i+2]) && isOct(s[i+3]) {
			b.WriteByte((s[i+1]-'0')<<6 | (s[i+2]-'0')<<3 | (s[i+3] - '0'))
			i += 3
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isOct(c byte) bool { return c >= '0' && c <= '7' }

func CollectFilesystems() ([]Filesystem, error) {
	b, err := os.ReadFile(MountsFile)
	if err != nil {
		return nil, err
	}
	var out []Filesystem
	for _, m := range ParseMounts(string(b)) {
		var st syscall.Statfs_t
		if syscall.Statfs(m.Mount, &st) != nil || st.Blocks == 0 {
			continue
		}
		bs := int64(st.Bsize)
		out = append(out, Filesystem{
			Mount: m.Mount, Device: m.Device, Type: m.Type,
			Size:  int64(st.Blocks) * bs,
			Used:  int64(st.Blocks-st.Bfree) * bs,
			Avail: int64(st.Bavail) * bs,
			// btrfs dan vfat tidak punya batas inode tetap (Files = 0).
			Inodes: int64(st.Files), InodesUsed: int64(st.Files - st.Ffree),
		})
	}
	return out, nil
}
