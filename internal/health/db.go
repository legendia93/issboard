package health

import (
	"fmt"
	"strings"
	"time"

	"github.com/legendia93/issboard/internal/collector"
)

// Aturan database & backup (fase 9C). Kunci berawalan `db.` dan `backup.`
// supaya UI menghitungnya ke bagian Database dan agent (9D) memakai aturan
// yang persis sama untuk notifikasi.
const (
	// Sama dengan alarm koneksi app pertama (70/90 %): alarm itu pindah ke
	// sini supaya berlaku untuk semua container, bukan hanya satu app.
	dbConnWarnPct = 70
	dbConnCritPct = 90
	// Query aktif selama ini hampir pasti macet (atau migrasi besar yang
	// memang perlu diketahui); transaksi idle selama ini menahan vacuum.
	dbLongQuery  = 5 * time.Minute
	dbLongIdleTx = 10 * time.Minute

	// Backup harian jam 01.00; 26 jam memberi kelonggaran satu malam yang
	// berjalan lama tanpa menunggu sampai dua malam terlewat.
	backupStaleAfter = 26 * time.Hour
	// Uji pulih bulanan; lewat 40 hari berarti jadwalnya terlewat.
	restoreStaleAfter = 40 * 24 * time.Hour
	repoLimitPct      = 75 // status lama tanpa limitPct
	repoQuotaWarnGap  = 10 // perhatian mulai 10 poin di bawah batas
)

func evalDB(r collector.DBReport, now time.Time) []Finding {
	// Cache tidak ada = fitur belum dipasang (host tanpa Postgres): diam.
	if !r.Present {
		return nil
	}
	var f []Finding
	if r.Stale {
		age, ageEN := "belum pernah terisi", "never written"
		if !r.WrittenAt.IsZero() {
			age = "terakhir " + roundAge(now.Sub(r.WrittenAt)) + " lalu"
			ageEN = "last written " + roundAgeEN(now.Sub(r.WrittenAt)) + " ago"
		}
		f = append(f, Finding{Warn, "db.stale", "Cache database basi",
			"angka koneksi & status backup tidak diperbarui; " + age + " — periksa issboard-db.timer", "",
			"Database cache is stale", "connection counts & backup status are not refreshed; " + ageEN + " — check issboard-db.timer"})
	}
	if r.Error != "" {
		f = append(f, Finding{Warn, "db.docker", "Container Postgres tidak terbaca", r.Error, "", "Postgres containers unreadable", r.Error})
	}

	for _, c := range r.Containers {
		switch {
		case !c.Running:
			f = append(f, Finding{Crit, "db.down." + c.Name, "Postgres mati",
				fmt.Sprintf("container %s berstatus %q", c.Name, c.State), c.Name,
				"Postgres down", fmt.Sprintf("container %s is %q", c.Name, c.State)})
			continue
		case c.Error != "":
			f = append(f, Finding{Crit, "db.query." + c.Name, "Postgres tidak menjawab",
				c.Name + ": " + c.Error, c.Name, "Postgres not responding", c.Name + ": " + c.Error})
			continue
		}
		if p := c.UsablePct(); p >= dbConnWarnPct {
			lv, t, tEN := Warn, "Koneksi Postgres hampir penuh", "Postgres connections almost full"
			if p >= dbConnCritPct {
				lv, t, tEN = Crit, "Koneksi Postgres penuh", "Postgres connections full"
			}
			f = append(f, Finding{lv, "db.conn." + c.Name, t,
				fmt.Sprintf("%s: %d dari %d slot terpakai (%d%%)%s", c.Name, c.Connections,
					c.MaxConnections-c.Reserved, p, topList(c.ByDB, " — terbanyak: ")), c.Name,
				tEN, fmt.Sprintf("%s: %d of %d slots used (%d%%)%s", c.Name, c.Connections, c.MaxConnections-c.Reserved, p, topList(c.ByDB, " — most: "))})
		}
		if d := time.Duration(c.LongestQueryS) * time.Second; d >= dbLongQuery {
			f = append(f, Finding{Warn, "db.longquery." + c.Name, "Query berjalan lama",
				fmt.Sprintf("%s: satu query aktif sudah %s", c.Name, roundAge(d)), c.Name,
				"Long-running query", fmt.Sprintf("%s: one active query has run for %s", c.Name, roundAgeEN(d))})
		}
		if d := time.Duration(c.LongestIdleTxS) * time.Second; d >= dbLongIdleTx {
			f = append(f, Finding{Warn, "db.idletx." + c.Name, "Transaksi menggantung",
				fmt.Sprintf("%s: transaksi idle terbuka %s — menahan vacuum & kunci tabel", c.Name, roundAge(d)), c.Name,
				"Idle transaction hanging", fmt.Sprintf("%s: an idle transaction has been open %s — it holds back vacuum & table locks", c.Name, roundAgeEN(d))})
		}
	}

	return append(f, evalBackup(r, now)...)
}

func evalBackup(r collector.DBReport, now time.Time) []Finding {
	var f []Finding
	b := r.Backup
	if b.Off {
		return nil
	}

	// Cakupan: setiap container Postgres yang ada harus ada di daftar backup.
	// Hanya bila daftar container dan daftar backup sama-sama terbaca —
	// tanpa salah satunya, "tidak ada di daftar" tidak bisa dibuktikan.
	if b.LibError != "" {
		f = append(f, Finding{Warn, "backup.list", "Daftar backup tidak terbaca",
			b.LibError + " — container tanpa backup tidak bisa diperiksa", "",
			"Backup list unreadable", b.LibError + " — containers without backup cannot be checked"})
	}
	if b.PGStacks != nil && r.Error == "" {
		listed := map[string]bool{}
		for _, s := range b.PGStacks {
			listed[s.Container] = true
		}
		found := map[string]bool{}
		for _, c := range r.Containers {
			found[c.Name] = true
			if !listed[c.Name] {
				f = append(f, Finding{Crit, "backup.missing." + c.Name, "Postgres tanpa backup",
					c.Name + " tidak ada di PG_STACKS skrip backup host — datanya tidak dibackup ke luar mesin", c.Name,
					"Postgres without backup", c.Name + " is not in the host backup script's PG_STACKS — its data is not backed up off the machine"})
			}
		}
		for _, s := range b.PGStacks {
			if !found[s.Container] {
				f = append(f, Finding{Warn, "backup.orphan." + s.Name, "Daftar backup basi",
					fmt.Sprintf("PG_STACKS memuat %s (container %s) yang tidak ada lagi — backup stack ini akan gagal tiap malam", s.Name, s.Container), "",
					"Backup list out of date", fmt.Sprintf("PG_STACKS lists %s (container %s) which no longer exists — this stack's backup will fail every night", s.Name, s.Container)})
			}
		}
	}

	if b.Error != "" {
		return append(f, Finding{Crit, "backup.status", "Status backup tidak terbaca", b.Error, "", "Backup status unreadable", b.Error})
	}
	st := b.Status
	if st == nil {
		return f
	}
	run := st.LastRun
	if run == nil {
		return append(f, Finding{Crit, "backup.never", "Backup belum pernah tercatat", b.Source, "", "No backup recorded yet", b.Source})
	}
	if age := now.Sub(run.FinishedAt); age > backupStaleAfter {
		f = append(f, Finding{Crit, "backup.stale", "Backup basi",
			"backup terakhir selesai " + roundAge(age) + " lalu — jadwal malam tidak berjalan?", "",
			"Backup is stale", "the last backup finished " + roundAgeEN(age) + " ago — is the nightly schedule not running?"})
	}
	if !run.OK {
		var bad []string
		for _, s := range run.Stacks {
			if !s.OK {
				bad = append(bad, strings.TrimSpace(s.Name+" "+s.Message))
			}
		}
		detail, detailEN := "malam "+run.Date, "night of "+run.Date
		if len(bad) > 0 {
			detail += ": " + strings.Join(bad, "; ")
			detailEN += ": " + strings.Join(bad, "; ")
		}
		f = append(f, Finding{Crit, "backup.failed", "Backup terakhir gagal", detail, "", "Last backup failed", detailEN})
	}
	for _, t := range run.Targets {
		switch t.State {
		case "ok":
		case "skip":
			f = append(f, Finding{Warn, "backup.target." + t.Name, "Tujuan backup dilewati",
				strings.TrimSpace(t.Name + " " + t.Message), "",
				"Backup target skipped", strings.TrimSpace(t.Name + " " + t.Message)})
		default:
			f = append(f, Finding{Crit, "backup.target." + t.Name, "Kirim backup ke luar mesin gagal",
				strings.TrimSpace(fmt.Sprintf("%s (%s) %s", t.Name, t.State, t.Message)), "",
				"Off-site backup upload failed", strings.TrimSpace(fmt.Sprintf("%s (%s) %s", t.Name, t.State, t.Message))})
		}
	}
	for _, rp := range st.Repos {
		if rp.Bytes == nil || rp.QuotaBytes <= 0 {
			continue
		}
		lim := int64(rp.LimitPct)
		if lim <= 0 {
			lim = repoLimitPct
		}
		if p := *rp.Bytes * 100 / rp.QuotaBytes; p >= lim-repoQuotaWarnGap {
			lv := Warn
			if p >= lim {
				lv = Crit
			}
			f = append(f, Finding{lv, "backup.quota." + rp.Name, "Kuota tujuan backup hampir habis",
				fmt.Sprintf("%s: %s dari %s (%d%%)", rp.Name, humanBytes(*rp.Bytes), humanBytes(rp.QuotaBytes), p), "",
				"Backup target quota almost used up", fmt.Sprintf("%s: %s of %s (%d%%)", rp.Name, humanBytes(*rp.Bytes), humanBytes(rp.QuotaBytes), p)})
		}
	}

	switch t := st.RestoreTest; {
	case t == nil:
		f = append(f, Finding{Warn, "backup.restore", "Uji pulih belum pernah dijalankan",
			"backup yang belum pernah dipulihkan belum terbukti bisa dipakai", "",
			"Restore test never run", "a backup that was never restored is not proven usable"})
	case !t.OK:
		var bad []string
		for _, it := range t.Items {
			if !it.OK {
				bad = append(bad, it.Name)
			}
		}
		f = append(f, Finding{Crit, "backup.restore", "Uji pulih gagal",
			fmt.Sprintf("%s dari %s: %s", t.At.Format("2 Jan"), t.Source, strings.Join(bad, ", ")), "",
			"Restore test failed", fmt.Sprintf("%s from %s: %s", t.At.Format("2 Jan"), t.Source, strings.Join(bad, ", "))})
	case now.Sub(t.At) > restoreStaleAfter:
		f = append(f, Finding{Warn, "backup.restore", "Uji pulih sudah lama",
			"terakhir " + roundAge(now.Sub(t.At)) + " lalu — jadwal bulanan terlewat?", "",
			"Restore test is old", "last one " + roundAgeEN(now.Sub(t.At)) + " ago — missed the monthly schedule?"})
	}
	return f
}

func topList(xs []collector.NameCount, prefix string) string {
	if len(xs) == 0 {
		return ""
	}
	var p []string
	for i, x := range xs {
		if i == 3 {
			break
		}
		name := x.Name
		if name == "" {
			name = "(tanpa db)"
		}
		p = append(p, fmt.Sprintf("%s %d", name, x.N))
	}
	return prefix + strings.Join(p, ", ")
}
