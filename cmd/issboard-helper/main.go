// issboard-helper — satu-satunya bagian issboard yang berjalan sebagai root.
//
// Dinyalakan systemd per koneksi (issboard-helper.socket, Accept=yes):
// stdin dan stdout adalah koneksinya. Membaca SATU permintaan JSON,
// mengerjakannya, menulis jawabannya, lalu keluar. Tidak ada daemon.
//
// Kemampuannya adalah daftar tertutup di internal/ops, dan setiap target
// dicocokkan dengan daftar dari sistem sebelum apa pun dijalankan. Yang boleh
// menyambung ke socket-nya hanya root dan grup issboard (0660).
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"sort"
	"time"

	"github.com/legendia93/issboard/internal/collector"
	"github.com/legendia93/issboard/internal/config"
	"github.com/legendia93/issboard/internal/ops"
	"github.com/legendia93/issboard/internal/version"
)

func main() {
	// stderr masuk journald (StandardError=journal). stdout adalah socket —
	// JANGAN pernah menulis log ke sana.
	log.SetFlags(0)
	log.SetOutput(os.Stderr)

	if len(os.Args) == 2 && os.Args[1] == "-version" {
		fmt.Println("issboard-helper", version.String())
		return
	}

	// `issboard-helper job <nama>`: pekerjaan panjang (fase 10B), dinyalakan
	// helper sendiri lewat systemd-run sebagai unit sementara. Bukan lewat
	// socket: stdout di sini adalah journal unit itu.
	if len(os.Args) >= 3 && os.Args[1] == "job" {
		os.Exit(ops.RunJob(os.Args[2], os.Args[3:]...))
	}
	// `issboard-helper stack-install <nama> <pool|->` (fase 10C): dinyalakan
	// helper lewat systemd-run --pipe di namespace host, untuk memindahkan
	// berkas stack dari staging ke folder/dataset-nya.
	// Argumen ke-5 (opsional): dataset/folder data, "library,postgres:16K".
	if (len(os.Args) == 4 || len(os.Args) == 5) && os.Args[1] == "stack-install" {
		subs := ""
		if len(os.Args) == 5 {
			subs = os.Args[4]
		}
		if err := ops.StackInstall(os.Args[2], os.Args[3], subs); err != nil {
			log.Printf("stack-install: %v", err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	// Fase 10D: `revert` (timer issboard-revert, atau "Pulihkan sekarang") dan
	// `host <perintah>` (kunci SSH, nama host) — keduanya lewat systemd-run di
	// namespace host, bukan lewat socket.
	if len(os.Args) == 2 && os.Args[1] == "revert" {
		if err := ops.Revert(); err != nil {
			log.Printf("revert: %v", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) >= 3 && os.Args[1] == "host" {
		if err := ops.HostCmd(os.Args[2:]); err != nil {
			log.Printf("host: %v", err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	// `issboard-helper dirs [config]`: issboard-dirs.service (timer malam /
	// tombol "Hitung sekarang") mengukur folder watch_dirs ke cache JSON.
	if len(os.Args) >= 2 && os.Args[1] == "dirs" {
		path := "/etc/issboard.yaml"
		if len(os.Args) == 3 {
			path = os.Args[2]
		}
		if err := runDirs(path); err != nil {
			log.Printf("dirs: %v", err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	// `issboard-helper snap-expire [config]`: issboard-snap-expire.timer —
	// snapshot buatan issboard yang lebih tua dari snap_keep_days dihapus.
	if len(os.Args) >= 2 && os.Args[1] == "snap-expire" {
		path := "/etc/issboard.yaml"
		if len(os.Args) == 3 {
			path = os.Args[2]
		}
		c, err := config.Load(path)
		if err == nil {
			err = ops.ExpireSnapshots(c.SnapKeepDays)
		}
		if err != nil {
			log.Printf("snap-expire: %v", err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	// Permintaan biasa beberapa ratus byte; stack.save membawa isi
	// compose.yaml + .env (maks 80 KiB, bisa dua kali lipat setelah di-escape JSON).
	line, err := bufio.NewReader(io.LimitReader(os.Stdin, 256<<10)).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		log.Printf("issboard-helper: tidak ada permintaan: %v", err)
		os.Exit(1)
	}

	var req ops.Request
	var resp ops.Response
	if err := json.Unmarshal(line, &req); err != nil {
		resp = ops.Response{Error: "permintaan tidak terbaca: " + err.Error()}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
		// Dicatat SEBELUM dijalankan, bukan cuma sesudah: kalau prosesnya
		// terbunuh di tengah jalan, jejak bahwa aksinya diminta tetap ada.
		log.Printf("audit: mulai aksi=%s target=%q name=%q prop=%q=%q props=%v value=%d persist=%t rekursif=%t paket=%v port=%v oleh=%q",
			req.Action, req.Target, req.Name, req.Prop, req.PropValue, auditProps(req),
			req.Value, req.Persist, req.Recursive, req.Packages, req.Ports, req.Actor)
		resp = ops.NewExecutor().Handle(ctx, req)
		cancel()
		hasil := "ok"
		if !resp.OK {
			hasil = "gagal: " + resp.Error
		}
		log.Printf("audit: selesai aksi=%s target=%q hasil=%s", req.Action, req.Target, hasil)
	}

	b, _ := json.Marshal(resp)
	_, _ = os.Stdout.Write(append(b, '\n'))
}

// auditProps: nilai pengaturan notifikasi adalah token. Journal boleh dibaca
// grup adm, dan token yang tercatat di sana sama dengan token yang bocor —
// jadi untuk notify.set yang dicatat hanya NAMA kunci dan apakah ia dihapus.
func auditProps(req ops.Request) any {
	if req.Action != ops.NotifySet {
		return req.Props
	}
	var ks []string
	for k, v := range req.Props {
		if v == "" {
			k += "(hapus)"
		}
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// runDirs: daftar folder dibaca dari config (termasuk settings.conf), dan
// tiap jalur divalidasi lagi di sini — berkas itu bisa disunting tangan.
func runDirs(cfgPath string) error {
	c, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	var dirs []string
	for _, d := range c.WatchDirs {
		if err := ops.ValidWatchDir(d); err != nil {
			log.Printf("dirs: dilewati: %v", err)
			continue
		}
		dirs = append(dirs, d)
		if len(dirs) == ops.MaxWatchDirs {
			break
		}
	}
	start := time.Now()
	r := collector.MeasureDirs(dirs, 20*time.Minute)
	log.Printf("dirs: %d folder diukur dalam %s", len(dirs), time.Since(start).Round(time.Second))
	return collector.WriteDirCache(c.DirsCache, r)
}
