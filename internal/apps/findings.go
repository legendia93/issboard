package apps

import (
	"fmt"
	"strings"

	"github.com/legendia93/issboard/internal/health"
)

// HoldPrefix: awalan Key semua temuan app. Agent menahan temuan berawalan ini
// sebentar sebelum dikabari (lihat alert.Options.Hold): app yang di-deploy
// ulang memang tidak menjawab beberapa detik, dan "KRITIS app mati" disusul
// "PULIH" semenit kemudian tiap kali deploy hanya mengajari orang untuk
// mengabaikan kanal ini.
const HoldPrefix = "app."

// Findings mengubah kartu app jadi temuan yang dikabari issboard-agent (9D).
//
// Yang dikabari hanya yang perlu ditindak, sama dengan dashboard:
//   - app tidak menjawab                       → app.down.<id>        (kritis)
//   - cek berstatus warn/crit                  → app.check.<id>.<cek>
//   - todo dengan severity warn/crit, jumlah>0 → app.todo.<id>.<todo>
//   - vonis app lebih buruk dari semua cek & todo (app menaikkan sendiri)
//     → app.status.<id>
//
// Todo bertingkat "ok" (mis. email belum dibaca) sengaja tidak dikabari:
// app sendiri yang menyatakan itu bukan hal yang mendesak.
//
// Key per jenis todo, bukan per butir: "todo baru" berarti jenis yang tadinya
// kosong sekarang berisi. Butir kedua di jenis yang sama tidak mengirim pesan
// lagi — pengingatnya ikut aturan ulang yang sama dengan alert host.
func Findings(cards []Card) []health.Finding {
	var out []health.Finding
	for _, c := range cards {
		name := c.Name
		if name == "" {
			name = c.ID
		}
		if c.Error != "" {
			out = append(out, health.Finding{
				Level: health.Crit, Key: "app.down." + c.ID,
				Title:   name + " tidak menjawab",
				Detail:  c.Error,
				Subject: "app:" + c.ID,
			})
			continue
		}
		explained := "ok"
		for _, ch := range c.Checks {
			lv := toLevel(ch.Status)
			if lv == health.OK {
				continue
			}
			explained = worse(explained, ch.Status)
			detail := ch.Detail
			if detail == "" {
				detail = "status " + ch.Status
			}
			out = append(out, health.Finding{
				Level: lv, Key: "app.check." + c.ID + "." + ch.ID,
				Title:   name + ": " + ch.Label,
				Detail:  detail,
				Subject: "app:" + c.ID,
			})
		}
		for _, t := range c.Todo {
			lv := toLevel(t.Severity)
			if lv == health.OK || t.Count <= 0 {
				continue
			}
			explained = worse(explained, t.Severity)
			out = append(out, health.Finding{
				Level: lv, Key: "app.todo." + c.ID + "." + t.ID,
				Title:   name + ": " + t.Label,
				Detail:  todoDetail(t),
				Subject: "app:" + c.ID,
			})
		}
		if rank[c.Status] > rank[explained] {
			out = append(out, health.Finding{
				Level: toLevel(c.Status), Key: "app.status." + c.ID,
				Title:   name + " melaporkan masalah",
				Detail:  "vonis " + c.Status + " tanpa cek yang menjelaskan — buka master-nya",
				Subject: "app:" + c.ID,
			})
		}
	}
	return out
}

// todoDetail: jumlah, beberapa nama butir, lalu tautan. Pesannya dibaca di
// ponsel; tautan ke master membuat orang bisa langsung menindak.
func todoDetail(t Todo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d menunggu", t.Count)
	var names []string
	for i, it := range t.Items {
		if i >= 3 {
			break
		}
		if it.Title != "" {
			names = append(names, it.Title)
		}
	}
	if len(names) > 0 {
		b.WriteString(" — " + strings.Join(names, ", "))
		if t.Count > len(names) {
			b.WriteString(", …")
		}
	}
	if t.URL != "" {
		b.WriteString(" · " + t.URL)
	}
	return b.String()
}

func toLevel(s string) health.Level {
	switch level(s) {
	case "crit":
		return health.Crit
	case "warn":
		return health.Warn
	default:
		return health.OK
	}
}
