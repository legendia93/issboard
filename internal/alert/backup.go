package alert

// Kabar backup harian lewat kanal issboard. Skrip backup host cukup menulis
// status.json; yang mengabari adalah issboard-agent, supaya semua kabar
// server datang dari satu bot. Malam yang GAGAL tidak dikabari di sini —
// itu sudah jadi temuan (backup.*) dan lewat jalur alert biasa, lengkap
// dengan pengingat dan kabar pulih.

import (
	"fmt"
	"strings"
	"time"

	"github.com/legendia93/issboard/internal/collector"
)

// BackupSeen: apa yang sudah dikabari (atau sengaja dilewati).
type BackupSeen struct {
	Run     time.Time `json:"run,omitempty"`
	Restore time.Time `json:"restore,omitempty"`
}

// BackupReport: pesan untuk malam yang lolos dan/atau uji pulih yang baru.
// title kosong = tidak ada yang perlu dikirim. Pertama kali (seen kosong)
// keadaan sekarang hanya dicatat — backup kemarin bukan kabar baru.
func BackupReport(b *collector.BackupStatus, seen BackupSeen, host string) (title, body string, next BackupSeen) {
	next = seen
	if b == nil {
		return "", "", next
	}
	run := b.LastRun
	rt := b.RestoreTest
	first := seen.Run.IsZero() && seen.Restore.IsZero()
	if run != nil && run.FinishedAt.After(seen.Run) {
		next.Run = run.FinishedAt
	}
	if rt != nil && rt.At.After(seen.Restore) {
		next.Restore = rt.At
	}
	if first {
		if next.Run.IsZero() && next.Restore.IsZero() {
			// belum ada apa pun: tandai supaya malam pertama nanti tetap dikabari
			next.Run = time.Unix(1, 0)
		}
		return "", "", next
	}
	newRun := run != nil && run.OK && next.Run.After(seen.Run)
	newRestore := rt != nil && rt.OK && next.Restore.After(seen.Restore)
	if !newRun && !newRestore {
		return "", "", next
	}

	var sb strings.Builder
	if newRun {
		title = fmt.Sprintf("✅ Backup %s %s lolos", host, run.FinishedAt.Local().Format("02-01"))
		if d := run.FinishedAt.Sub(run.StartedAt); !run.StartedAt.IsZero() && d > 0 {
			title += " · " + durasi(d)
		}
		dbs, total := 0, int64(0)
		for _, s := range run.Stacks {
			dbs += s.Databases
			total += s.Bytes
		}
		fmt.Fprintf(&sb, "🗃 %d sumber · %d DB · %s\n", len(run.Stacks), dbs, decBytes(total))
		for _, s := range run.Stacks {
			if s.Databases > 0 {
				fmt.Fprintf(&sb, "• %s: %d DB · %s", s.Name, s.Databases, decBytes(s.Bytes))
				if s.Rows > 0 {
					fmt.Fprintf(&sb, " · %s baris", ribuan(s.Rows))
				}
				sb.WriteString("\n")
			} else {
				fmt.Fprintf(&sb, "• %s: %s\n", s.Name, decBytes(s.Bytes))
			}
		}
		var tj []string
		for _, t := range run.Targets {
			x := t.Name
			for _, r := range b.Repos {
				if r.Name == t.Name && r.Bytes != nil {
					x += " " + decBytes(*r.Bytes)
					if r.QuotaBytes > 0 {
						x += fmt.Sprintf(" (%d%% kuota)", *r.Bytes*100/r.QuotaBytes)
					}
				}
			}
			if t.State != "ok" {
				x += " " + t.State
			}
			tj = append(tj, x)
		}
		if len(tj) > 0 {
			sb.WriteString("☁️ " + strings.Join(tj, " · ") + "\n")
		}
		for _, in := range run.Info {
			sb.WriteString("ℹ️ " + in + "\n")
		}
		if run.FinishedAt.Local().Weekday() == time.Monday {
			sb.WriteString(weekLine(b.History, run.FinishedAt))
		}
	} else {
		title = fmt.Sprintf("🧪 Uji pulih backup %s lolos", host)
	}
	if rt != nil && rt.OK {
		mark := "terakhir"
		if newRestore {
			mark = "baru"
		}
		src := ""
		if rt.Source != "" {
			src = " (" + rt.Source + ")"
		}
		fmt.Fprintf(&sb, "🧪 Uji pulih %s %s%s OK\n", mark, rt.At.Local().Format("02-01"), src)
	}
	return title, strings.TrimRight(sb.String(), "\n"), next
}

// weekLine: ringkasan 7 hari (Senin) — pengganti pesan mingguan skrip lama.
// Malam yang tidak tercatat sama sekali hanya kelihatan di sini.
func weekLine(hist []collector.BackupDay, now time.Time) string {
	since := now.Local().AddDate(0, 0, -7).Format("2006-01-02")
	n, ok := 0, 0
	var bad []string
	for _, d := range hist {
		if d.Date <= since {
			continue
		}
		n++
		if d.OK {
			ok++
		} else {
			bad = append(bad, d.Date[8:10]+"-"+d.Date[5:7])
		}
	}
	l := fmt.Sprintf("🗓 7 hari: %d/%d malam OK", ok, n)
	if len(bad) > 0 {
		l += " · gagal " + strings.Join(bad, ", ")
	}
	if n < 7 {
		l += fmt.Sprintf(" · ⚠️ hanya %d dari 7 malam tercatat", n)
	}
	return l + "\n"
}

// decBytes: satuan desimal (MB = 10^6), sama dengan angka kuota penyedia.
func decBytes(n int64) string {
	switch {
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	case n >= 1e6:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	case n >= 1e3:
		return fmt.Sprintf("%.1f KB", float64(n)/1e3)
	}
	return fmt.Sprintf("%d B", n)
}

func ribuan(n int64) string {
	s := fmt.Sprint(n)
	var out []string
	for len(s) > 3 {
		out = append([]string{s[len(s)-3:]}, out...)
		s = s[:len(s)-3]
	}
	return strings.Join(append([]string{s}, out...), ".")
}

func durasi(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d dtk", int(d.Seconds()))
	}
	return fmt.Sprintf("%d mnt", int(d.Round(time.Minute).Minutes()))
}
