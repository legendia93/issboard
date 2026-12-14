package alert

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/legendia93/issboard/internal/health"
)

// maxBody membatasi panjang pesan.
//
// ntfy dan Telegram sama-sama menolak badan pesan yang terlalu panjang, dan
// host yang baru dipasangi issboard bisa punya belasan temuan sekaligus.
// Alert yang gagal terkirim justru karena isinya terlalu banyak adalah
// kegagalan diam — persis jenis yang proyek ini ada untuk mencegahnya.
const maxBody = 3500

// Compose menyusun SATU pesan untuk seluruh siklus.
//
// Satu pesan, bukan satu per temuan: mengirim belasan notifikasi sekaligus
// membuat orang mematikan kanalnya, dan kanal yang dimatikan sama saja dengan
// tidak punya alert.
//
// Bentuknya meniru notifikasi panoto: baris pertama emoji status + judul
// pendek (cukup dibaca dari pratinjau notifikasi), lalu bagian berjudul
// dengan jumlahnya, satu temuan per baris berawalan bulatan warna, rinciannya
// menjorok di bawahnya, dan ditutup petunjuk ke mana harus bertindak.
// Tetap teks polos — lihat sendTelegram soal parse_mode.
func Compose(d Decision, host string, now time.Time) (title, body string) {
	var b strings.Builder
	if d.Note != "" {
		b.WriteString(d.Note + "\n")
	}

	newHead := "🆕 Baru"
	if d.FirstRun {
		// Pemasangan pertama: temuannya boleh sudah berbulan-bulan umurnya,
		// jadi jangan menyebutnya "baru saja terjadi".
		newHead = "📋 Kondisi saat ini"
	}

	var skipped int
	for _, s := range []struct {
		head  string
		items []Item
	}{
		{newHead, d.New},
		{"⏫ Memburuk", d.Worse},
		{"⏳ Masih berlangsung", d.Reminder},
		{"✅ Pulih", d.Recovered},
	} {
		skipped += section(&b, s.head, s.items, now, s.head == "✅ Pulih")
	}
	if skipped > 0 {
		fmt.Fprintf(&b, "\n… %d temuan lagi tidak dimuat\n", skipped)
	}
	b.WriteString("\nRincian penuh: dashboard issboard")

	return composeTitle(d, host), b.String()
}

func composeTitle(d Decision, host string) string {
	if host == "" {
		host = "host"
	}
	icon := worstIcon(d)
	if d.FirstRun && len(d.New) > 0 {
		return fmt.Sprintf("%s issboard %s — ringkasan awal, %d temuan", icon, host, len(d.New))
	}

	var parts []string
	add := func(n int, label string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, label))
		}
	}
	add(len(d.New), "baru")
	add(len(d.Worse), "memburuk")
	add(len(d.Reminder), "masih berlangsung")
	add(len(d.Recovered), "pulih")
	if len(parts) == 0 {
		return icon + " issboard " + host
	}
	return icon + " issboard " + host + " — " + strings.Join(parts, ", ")
}

// worstIcon memilih emoji judul dari temuan terburuk yang MASIH ada. Kabar
// yang isinya cuma pulih mendapat centang hijau, bukan bulatan merah.
func worstIcon(d Decision) string {
	worst := health.OK
	seen := false
	for _, list := range [][]Item{d.New, d.Worse, d.Reminder} {
		for _, it := range list {
			seen = true
			if rank(it.Level) > rank(worst) {
				worst = it.Level
			}
		}
	}
	if !seen {
		return "✅"
	}
	return tag(worst)
}

// section menulis satu bagian dan mengembalikan jumlah temuan yang tidak muat.
// Judul bagian ditulis belakangan supaya bagian yang seluruhnya tidak muat
// tidak meninggalkan judul kosong.
func section(b *strings.Builder, head string, items []Item, now time.Time, recovered bool) (skipped int) {
	// Kritis di atas: kalau pesannya terpotong, yang terbuang harus yang
	// paling ringan, dan mata yang membaca sekilas berhenti di baris teratas.
	items = slices.Clone(items)
	slices.SortStableFunc(items, func(a, b Item) int { return rank(b.Level) - rank(a.Level) })
	written := false
	for i, it := range items {
		block := itemBlock(it, now, recovered)
		lead := ""
		if !written {
			lead = sectionHead(head, items, recovered) + "\n"
			if b.Len() > 0 {
				lead = "\n" + lead
			}
		}
		if b.Len()+len(lead)+len(block) > maxBody {
			return len(items) - i
		}
		b.WriteString(lead)
		b.WriteString(block)
		written = true
	}
	return 0
}

// sectionHead: "🆕 Baru (3) — 1 kritis, 2 perhatian". Rincian tingkat hanya
// ditulis kalau bagiannya campuran; kalau semuanya satu tingkat, bulatan di
// tiap baris sudah mengatakannya.
func sectionHead(head string, items []Item, recovered bool) string {
	h := fmt.Sprintf("%s (%d)", head, len(items))
	if recovered {
		return h
	}
	var crit, warn int
	for _, it := range items {
		switch it.Level {
		case health.Crit:
			crit++
		case health.Warn:
			warn++
		}
	}
	if crit > 0 && warn > 0 {
		h += fmt.Sprintf(" — %d kritis, %d perhatian", crit, warn)
	}
	return h
}

func itemBlock(it Item, now time.Time, recovered bool) string {
	var b strings.Builder

	// Temuan yang sudah pulih tetap membawa tingkat LAMANYA, dan menuliskannya
	// apa adanya menghasilkan bulatan merah di bawah judul Pulih — persis
	// kebalikan dari kabar yang sedang disampaikan. Detailnya juga diberi
	// awalan "sebelumnya", karena "terpakai 92%" itu keadaan yang sudah lewat.
	if recovered {
		fmt.Fprintf(&b, "✅ %s\n", it.Title)
		if it.Detail != "" {
			fmt.Fprintf(&b, "    sebelumnya: %s\n", it.Detail)
		}
		return b.String()
	}

	fmt.Fprintf(&b, "%s %s\n", tag(it.Level), it.Title)
	detail := it.Detail
	// Umur hanya disebut kalau memang menambah sesuatu. Temuan yang muncul
	// siklus ini sudah jelas baru dari judul bagiannya.
	if !it.Since.IsZero() && now.Sub(it.Since) >= time.Hour {
		age := "sejak " + sejak(it.Since, now)
		if detail == "" {
			detail = age
		} else {
			detail += " · " + age
		}
	}
	if detail != "" {
		fmt.Fprintf(&b, "    %s\n", detail)
	}
	return b.String()
}

// tag: bulatan warna yang sama dengan notifikasi panoto. Emoji tampil di
// notifikasi ponsel, dan warnanya terbaca sebelum teksnya; judul bagian dan
// judul pesan tetap memakai kata supaya tidak bergantung pada warna saja.
func tag(l health.Level) string {
	switch l {
	case health.Crit:
		return "🔴"
	case health.Warn:
		return "🟠"
	default:
		return "🟢"
	}
}

// sejak menyebut umur secara kasar. Menit yang persis tidak menambah apa pun
// untuk kondisi yang memang bertahan lama.
func sejak(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < 24*time.Hour:
		return fmt.Sprintf("%d jam lalu", int(d.Hours()))
	default:
		return fmt.Sprintf("%d hari lalu", int(d.Hours()/24))
	}
}
