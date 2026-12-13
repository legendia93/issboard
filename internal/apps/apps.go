// Package apps membaca ringkasan app web di host lewat kontrak
// GET /api/ops/summary (docs/plan/done_09-hub-app.md, langkah 9B).
//
// issboard tidak tahu detail app mana pun: tiap app menjawab bentuk yang sama
// (vonis, cek, daftar yang perlu ditindak + tautan ke master-nya), dan issboard
// hanya menggambarnya. Tidak ada aksi bisnis di sini, dan tidak ada kredensial
// DB app — hanya token baca per app, dipanggil lewat loopback.
package apps

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// Timeout per app. App yang tidak menjawab dalam waktu ini = temuan merah,
// bukan ditunggu: halaman tidak boleh ikut lambat karena satu app macet.
const Timeout = 2 * time.Second

// MaxItems: rincian per todo yang ditampilkan; sisanya lewat tautan todo.
const MaxItems = 5

// maxBody: jawaban lebih besar dari ini bukan ringkasan lagi.
const maxBody = 256 << 10

// App adalah satu baris berkas daftar app.
type App struct {
	ID    string
	URL   string // endpoint summary, mis. http://127.0.0.1:3901/api/ops/summary
	Token string
}

// LoadFile membaca berkas daftar app. Formatnya satu app per baris:
//
//	<id>  <url summary>  <token>
//
// Berkas ini memuat token, jadi harus 0640 root:issboard — bukan di
// /etc/issboard.yaml yang boleh dibaca siapa saja. Berkas yang tidak ada
// bukan galat: host tanpa app web cukup tidak punya kartu app.
func LoadFile(path string) ([]App, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	return parse(f)
}

func parse(r io.Reader) ([]App, error) {
	var out []App
	seen := map[string]bool{}
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 3 {
			return nil, fmt.Errorf("baris %d: harus tiga kolom (id url token)", n)
		}
		a := App{ID: f[0], URL: f[1], Token: f[2]}
		if !validID(a.ID) {
			return nil, fmt.Errorf("baris %d: id %q hanya boleh huruf kecil, angka, dan '-'", n, a.ID)
		}
		if seen[a.ID] {
			return nil, fmt.Errorf("baris %d: id %q dobel", n, a.ID)
		}
		seen[a.ID] = true
		u, err := url.Parse(a.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("baris %d: url %q tidak sah", n, a.URL)
		}
		out = append(out, a)
	}
	return out, sc.Err()
}

func validID(s string) bool {
	if s == "" || len(s) > 32 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// ---------- bentuk kontrak ----------

type Check struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type Item struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	URL      string `json:"url,omitempty"`
}

type Todo struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Count    int    `json:"count"`
	Severity string `json:"severity"`
	Items    []Item `json:"items,omitempty"`
	URL      string `json:"url,omitempty"`
}

// Card adalah jawaban /api/ops/summary sesudah dibersihkan, ditambah apa yang
// issboard tahu sendiri: id dari berkas daftar, galat bila tidak menjawab.
type Card struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Version     string  `json:"version,omitempty"`
	Status      string  `json:"status"`
	Error       string  `json:"error,omitempty"`
	MasterURL   string  `json:"masterUrl,omitempty"`
	Checks      []Check `json:"checks"`
	Todo        []Todo  `json:"todo"`
	GeneratedAt string  `json:"generatedAt,omitempty"`
	LatencyMs   int64   `json:"latencyMs"`
}

var rank = map[string]int{"ok": 0, "warn": 1, "crit": 2}

func level(s string) string {
	if _, ok := rank[s]; ok {
		return s
	}
	// Nilai yang tidak dikenal tidak boleh terbaca "sehat".
	return "warn"
}

func worse(a, b string) string {
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// safeURL hanya meloloskan http(s) absolut. Tautan dari app dirender sebagai
// <a href>; "javascript:" dari app yang disusupi tidak boleh ikut.
func safeURL(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.String()
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// clean menormalkan jawaban app: tingkat yang dikenal, tautan aman, panjang
// dibatasi, dan vonis kartu tidak pernah lebih ringan dari cek/todo terburuk —
// app yang lupa menaikkan status-nya tetap terlihat.
func clean(id string, raw Card) Card {
	c := Card{
		ID:          id,
		Name:        clip(raw.Name, 40),
		Version:     clip(raw.Version, 24),
		Status:      level(raw.Status),
		MasterURL:   safeURL(raw.MasterURL),
		GeneratedAt: clip(raw.GeneratedAt, 40),
		Checks:      []Check{},
		Todo:        []Todo{},
	}
	if c.Name == "" {
		c.Name = id
	}
	for i, ch := range raw.Checks {
		if i >= 16 {
			break
		}
		ch = Check{ID: clip(ch.ID, 40), Label: clip(ch.Label, 60), Status: level(ch.Status), Detail: clip(ch.Detail, 120)}
		c.Status = worse(c.Status, ch.Status)
		c.Checks = append(c.Checks, ch)
	}
	for i, t := range raw.Todo {
		if i >= 16 {
			break
		}
		if t.Count <= 0 {
			continue // kosong = tidak ada yang perlu ditindak
		}
		out := Todo{ID: clip(t.ID, 40), Label: clip(t.Label, 80), Count: t.Count, Severity: level(t.Severity), URL: safeURL(t.URL)}
		for j, it := range t.Items {
			if j >= MaxItems {
				break
			}
			out.Items = append(out.Items, Item{Title: clip(it.Title, 60), Subtitle: clip(it.Subtitle, 80), URL: safeURL(it.URL)})
		}
		c.Status = worse(c.Status, out.Severity)
		c.Todo = append(c.Todo, out)
	}
	return c
}

// Redact membuang rincian bisnis untuk pengunjung yang belum masuk
// (keputusan 7): yang tersisa hanya vonis, cek, dan JUMLAH per todo. Nama
// usaha, nominal, dan tautan ke master hanya untuk operator.
func Redact(cs []Card) []Card {
	out := make([]Card, len(cs))
	for i, c := range cs {
		c.MasterURL = ""
		todo := make([]Todo, len(c.Todo))
		for j, t := range c.Todo {
			t.Items, t.URL = nil, ""
			todo[j] = t
		}
		c.Todo = todo
		out[i] = c
	}
	return out
}

// ---------- pemanggil ----------

// client sengaja tanpa proxy dari lingkungan (alamatnya loopback) dan tanpa
// mengikuti redirect: redirect bisa membawa token ke tempat lain.
var client = &http.Client{
	Transport: &http.Transport{Proxy: nil, MaxIdleConns: 4, IdleConnTimeout: 30 * time.Second},
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// FetchAll memanggil semua app paralel, masing-masing paling lama Timeout.
// Urutan hasil = urutan berkas daftar. App yang gagal tetap punya kartu
// (crit + galat), bukan dihilangkan.
func FetchAll(ctx context.Context, list []App) []Card {
	out := make([]Card, len(list))
	var wg sync.WaitGroup
	for i, a := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = fetch(ctx, a)
		}()
	}
	wg.Wait()
	return out
}

func fetch(ctx context.Context, a App) Card {
	start := time.Now()
	fail := func(msg string) Card {
		return Card{ID: a.ID, Name: a.ID, Status: "crit", Error: msg, Checks: []Check{}, Todo: []Todo{},
			LatencyMs: time.Since(start).Milliseconds()}
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return fail("permintaan tidak sah")
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
			return fail("tidak menjawab dalam 2 detik")
		}
		return fail("tidak menjawab")
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fail("token ditolak app")
	case resp.StatusCode == http.StatusNotFound:
		return fail("endpoint ringkasan belum ada / belum diaktifkan")
	case resp.StatusCode != http.StatusOK:
		return fail(fmt.Sprintf("menjawab galat %d", resp.StatusCode))
	}
	var raw Card
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&raw); err != nil {
		return fail("jawaban bukan ringkasan yang sah")
	}
	c := clean(a.ID, raw)
	c.LatencyMs = time.Since(start).Milliseconds()
	return c
}
