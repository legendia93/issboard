package alert

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/legendia93/issboard/internal/collector"
)

func TestBackupReport(t *testing.T) {
	r2, b2 := int64(209_300_000), int64(199_800_000)
	t0 := time.Date(2026, 12, 13, 1, 0, 0, 0, time.Local)
	st := &collector.BackupStatus{
		LastRun: &collector.BackupRun{StartedAt: t0, FinishedAt: t0.Add(2 * time.Minute), OK: true,
			Stacks: []collector.BackupStack{
				{Name: "immich", OK: true, Databases: 1, Bytes: 49_900_000, Rows: 293218},
				{Name: "panoto-files", OK: true, Bytes: 41_100_000},
			},
			Targets: []collector.BackupTarget{{Name: "R2", State: "ok"}, {Name: "B2", State: "ok"}},
			Info:    []string{"panoto: jumlah database 32 → 33"}},
		Repos:       []collector.BackupRepo{{Name: "R2", Bytes: &r2, QuotaBytes: 10e9}, {Name: "B2", Bytes: &b2, QuotaBytes: 10e9}},
		RestoreTest: &collector.RestoreTest{At: time.Date(2026, 12, 1, 3, 0, 0, 0, time.Local), Source: "B2", OK: true},
	}

	// Pertama kali: hanya dicatat.
	title, _, seen := BackupReport(st, BackupSeen{}, "iss")
	if title != "" || !seen.Run.Equal(st.LastRun.FinishedAt) {
		t.Fatalf("pertama: %q %+v", title, seen)
	}
	// Tidak ada yang baru.
	if title, _, _ := BackupReport(st, seen, "iss"); title != "" {
		t.Fatalf("diulang: %q", title)
	}
	// Malam baru yang lolos.
	t1 := t0.Add(24 * time.Hour)
	st.LastRun.StartedAt, st.LastRun.FinishedAt = t1, t1.Add(2*time.Minute)
	title, body, next := BackupReport(st, seen, "iss")
	if title != "✅ Backup iss 14-12 lolos · 2 mnt" {
		t.Fatalf("judul: %q", title)
	}
	for _, w := range []string{"🗃 2 sumber · 1 DB · 91.0 MB", "• immich: 1 DB · 49.9 MB · 293.218 baris",
		"• panoto-files: 41.1 MB", "☁️ R2 209.3 MB (2% kuota) · B2 199.8 MB (1% kuota)",
		"ℹ️ panoto: jumlah database 32 → 33", "🧪 Uji pulih terakhir 01-12 (B2) OK"} {
		if !strings.Contains(body, w) {
			t.Errorf("tidak ada %q di:\n%s", w, body)
		}
	}
	// Malam gagal: tidak dikabari di sini (sudah jadi temuan), tapi dicatat.
	t2 := t1.Add(24 * time.Hour)
	st.LastRun.FinishedAt, st.LastRun.OK = t2, false
	if title, _, n := BackupReport(st, next, "iss"); title != "" || !n.Run.Equal(t2) {
		t.Fatalf("gagal: %q", title)
	}
	// Uji pulih baru saja.
	st.RestoreTest.At = t2
	title, body, _ = BackupReport(st, BackupSeen{Run: t2, Restore: next.Restore}, "iss")
	if title != "🧪 Uji pulih backup iss lolos" || !strings.Contains(body, "Uji pulih baru") {
		t.Fatalf("uji pulih: %q\n%s", title, body)
	}
	// Belum ada status sama sekali → malam pertama nanti tetap dikabari.
	_, _, s0 := BackupReport(&collector.BackupStatus{}, BackupSeen{}, "iss")
	st.LastRun.OK = true
	if title, _, _ := BackupReport(st, s0, "iss"); !strings.HasPrefix(title, "✅") {
		t.Fatalf("malam pertama: %q", title)
	}
}

func TestWeekLine(t *testing.T) {
	now := time.Date(2026, 12, 14, 2, 40, 0, 0, time.Local) // Senin
	var h []collector.BackupDay
	for d := 14; d >= 6; d-- {
		if d == 10 {
			continue // malam yang hilang
		}
		h = append(h, collector.BackupDay{Date: fmt.Sprintf("2026-12-%02d", d), OK: d != 12})
	}
	got := weekLine(h, now)
	want := "🗓 7 hari: 5/6 malam OK · gagal 12-12 · ⚠️ hanya 6 dari 7 malam tercatat\n"
	if got != want {
		t.Fatalf("%q\nmau %q", got, want)
	}
}
