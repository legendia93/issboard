// Package version: versi issboard yang sedang berjalan.
//
// Version diisi saat build oleh packaging/build-*.sh lewat
//
//	-ldflags "-X github.com/legendia93/issboard/internal/version.Version=$VERSION"
//
// — VERSION yang sama dengan nama paket .deb. Build biasa (`go build .`)
// tetap "dev"; commit dan waktunya diambil dari info VCS yang ditanam Go
// sendiri, jadi build lokal pun masih bisa dilacak asalnya.
package version

import (
	"runtime/debug"
	"sync"
)

// Version: diisi -X saat build. Jangan diubah di kode.
var Version = "dev"

// Info: yang dikirim ke halaman dan dicetak oleh -version.
type Info struct {
	Version string `json:"version"`
	Commit  string `json:"commit,omitempty"` // 12 karakter pertama
	Built   string `json:"built,omitempty"`  // waktu commit (RFC 3339), dari VCS
	Dirty   bool   `json:"dirty,omitempty"`  // ada perubahan belum di-commit saat build
}

var (
	once sync.Once
	info Info
)

// Get membaca info build sekali saja.
func Get() Info {
	once.Do(func() {
		info.Version = Version
		bi, ok := debug.ReadBuildInfo()
		if !ok {
			return
		}
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				info.Commit = s.Value
				if len(info.Commit) > 12 {
					info.Commit = info.Commit[:12]
				}
			case "vcs.time":
				info.Built = s.Value
			case "vcs.modified":
				info.Dirty = s.Value == "true"
			}
		}
	})
	return info
}

// String: "0.14.2 (abc123def456, 2026-12-13T10:00:00Z)".
func String() string {
	i := Get()
	s := i.Version
	if i.Commit != "" {
		s += " (" + i.Commit
		if i.Dirty {
			s += "+dirty"
		}
		if i.Built != "" {
			s += ", " + i.Built
		}
		s += ")"
	}
	return s
}
