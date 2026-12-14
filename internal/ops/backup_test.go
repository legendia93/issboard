package ops

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/legendia93/issboard/internal/backup"
)

const (
	tR2Acc    = "0123456789abcdef0123456789abcdef"
	tR2Key    = "a1b2c3d4e5f60718293a4b5c6d7e8f90"
	tR2Secret = "f00dfeedf00dfeedf00dfeedf00dfeedf00dfeedf00dfeedf00dfeedf00dfeed"
	tB2Key    = "004a1b2c3d4e5f60000000001"
	tB2Secret = "K004abcdEFGH/ijkl+MNOPqrstUVWXyz0"
)

func backupFake() (*fakeSys, *Executor) {
	f, e := newFake()
	e.BackupEnv, e.DBEnv, e.RcloneConf = "/etc/issboard/backup.env", "/etc/issboard/db.env", "/etc/issboard/rclone.conf"
	return f, e
}

func fullConfig(pw string) *BackupConfig {
	return &BackupConfig{
		R2:       &BackupTarget{Account: tR2Acc, Bucket: "backup-pg", KeyID: tR2Key, Secret: tR2Secret},
		B2:       &BackupTarget{Account: "us-west-004", Bucket: "backup-pg-b2", KeyID: tB2Key, Secret: tB2Secret},
		Password: pw,
		Stacks:   []BackupStack{{"app", "app-db", "auto"}, {"billing", "billing-db", "postgres"}},
	}
}

func TestBackupSimpanDanBacaTanpaRahasia(t *testing.T) {
	f, e := backupFake()
	ctx := context.Background()
	if r := e.Handle(ctx, Request{Action: BackupSave, Backup: fullConfig("kata-sandi-enkripsi-1")}); !r.OK {
		t.Fatal(r.Error)
	}
	env := f.files[e.BackupEnv]
	if f.perms[e.BackupEnv] != 0o600 {
		t.Errorf("backup.env harus 0600, dapat %o", f.perms[e.BackupEnv])
	}
	for _, want := range []string{
		"R2_REPOSITORY='s3:https://" + tR2Acc + ".r2.cloudflarestorage.com/backup-pg'",
		"R2_REGION='auto'",
		"B2_REPOSITORY='s3:https://s3.us-west-004.backblazeb2.com/backup-pg-b2'",
		"B2_REGION='us-west-004'",
		"R2_PASSWORD='kata-sandi-enkripsi-1'", "B2_PASSWORD='kata-sandi-enkripsi-1'",
		"PG_STACKS=(\n  \"app:app-db:auto\"\n  \"billing:billing-db:postgres\"\n)\n",
	} {
		if !strings.Contains(env, want) {
			t.Errorf("backup.env tanpa %q:\n%s", want, env)
		}
	}
	if db := f.files[e.DBEnv]; !strings.Contains(db, "ISSBOARD_BACKUP_STATUS="+BackupStatusFile+"\n") ||
		!strings.Contains(db, "ISSBOARD_BACKUP_LIB="+e.BackupEnv+"\n") {
		t.Errorf("db.env: %q", db)
	}

	r := e.Handle(ctx, Request{Action: BackupGet})
	if !r.OK {
		t.Fatal(r.Error)
	}
	for _, secret := range []string{tR2Key, tR2Secret, tB2Key, tB2Secret, "kata-sandi-enkripsi-1"} {
		if strings.Contains(r.Output, secret) {
			t.Fatalf("backup.get membocorkan rahasia %q: %s", secret, r.Output)
		}
	}
	var v BackupView
	if err := json.Unmarshal([]byte(r.Output), &v); err != nil {
		t.Fatal(err)
	}
	if !v.Configured || !v.PasswordSet || v.Mode != "bawaan" || len(v.Stacks) != 2 ||
		v.R2 == nil || v.R2.Account != tR2Acc || v.R2.Bucket != "backup-pg" || v.R2.KeyHint != "…8f90" || !v.R2.SecretSet ||
		v.B2 == nil || v.B2.Account != "us-west-004" {
		t.Errorf("tampilan: %+v r2=%+v b2=%+v", v, v.R2, v.B2)
	}

	// Simpan ulang tanpa kunci & kata sandi = yang lama tetap; B2 dilepas.
	c := fullConfig("")
	c.R2.KeyID, c.R2.Secret, c.B2 = "", "", nil
	if r := e.Handle(ctx, Request{Action: BackupSave, Backup: c}); !r.OK {
		t.Fatal(r.Error)
	}
	env = f.files[e.BackupEnv]
	if !strings.Contains(env, tR2Secret) || !strings.Contains(env, "R2_PASSWORD='kata-sandi-enkripsi-1'") || strings.Contains(env, "B2_") {
		t.Errorf("simpan ulang:\n%s", env)
	}
}

// backup.env di-source bash: kata sandi berisi kutip, $(), dan backtick harus
// sampai utuh sebagai teks — tidak pernah dijalankan.
func TestBackupEnvAmanDiSource(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash tidak ada")
	}
	f, e := backupFake()
	dir := t.TempDir()
	marker := filepath.Join(dir, "tertembus")
	pw := `a'b"c $(touch ` + marker + `) ` + "`touch " + marker + "`" + ` ;\ & | '' end`
	if r := e.Handle(context.Background(), Request{Action: BackupSave, Backup: fullConfig(pw)}); !r.OK {
		t.Fatal(r.Error)
	}
	file := filepath.Join(dir, "backup.env")
	os.WriteFile(file, []byte(f.files[e.BackupEnv]), 0o600)
	out, err := exec.Command(bash, "-c", `set -u; . "$1"; printf '%s|%s|%s' "$R2_PASSWORD" "${PG_STACKS[1]}" "$B2_REGION"`, "x", file).CombinedOutput()
	if err != nil {
		t.Fatalf("source gagal: %v %s", err, out)
	}
	if want := pw + "|billing:billing-db:postgres|us-west-004"; string(out) != want {
		t.Errorf("hasil source\n dapat %q\n mau   %q", out, want)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("perintah di dalam kata sandi TERJALANKAN saat backup.env di-source")
	}
	// Dan dibaca balik sama persis (untuk "kata sandi kosong = tetap").
	kv, _, _ := parseBackupEnv(f.files[e.BackupEnv])
	if kv["R2_PASSWORD"] != pw {
		t.Errorf("parse balik: %q", kv["R2_PASSWORD"])
	}
}

func TestBackupTolakIsianSalah(t *testing.T) {
	_, e := backupFake()
	cases := map[string]func(c *BackupConfig){
		"tanpa tujuan":     func(c *BackupConfig) { c.R2, c.B2 = nil, nil },
		"tanpa stack":      func(c *BackupConfig) { c.Stacks = nil },
		"account R2":       func(c *BackupConfig) { c.R2.Account = "bukan-hex" },
		"region B2":        func(c *BackupConfig) { c.B2.Account = "us-west-004/../x" },
		"bucket":           func(c *BackupConfig) { c.R2.Bucket = "a b" },
		"secret baris":     func(c *BackupConfig) { c.R2.Secret = tR2Secret + "\nEVIL=1" },
		"key kutip":        func(c *BackupConfig) { c.B2.KeyID = "abc'defghijk" },
		"stack titik koma": func(c *BackupConfig) { c.Stacks[0].Container = "db;rm" },
		"stack kutip":      func(c *BackupConfig) { c.Stacks[0].Name = `a"b` },
		"stack ganda":      func(c *BackupConfig) { c.Stacks[1].Name = "app" },
		"sandi pendek":     func(c *BackupConfig) { c.Password = "pendek" },
		"sandi baris baru": func(c *BackupConfig) { c.Password = "kata-sandi-panjang\nEVIL=1" },
	}
	for name, mut := range cases {
		c := fullConfig("kata-sandi-enkripsi-1")
		mut(c)
		if r := e.Handle(context.Background(), Request{Action: BackupSave, Backup: c}); r.OK {
			t.Errorf("%s: diterima", name)
		}
	}
	// Tanpa berkas lama, kunci kosong tidak bisa "tetap".
	c := fullConfig("kata-sandi-enkripsi-1")
	c.R2.Secret = ""
	if r := e.Handle(context.Background(), Request{Action: BackupSave, Backup: c}); r.OK {
		t.Error("secret kosong tanpa berkas lama diterima")
	}
}

func TestBackupDBEnvSkripSendiri(t *testing.T) {
	f, e := backupFake()
	ctx := context.Background()
	r := e.Handle(ctx, Request{Action: BackupDBEnv, Backup: &BackupConfig{StatusPath: "/srv/backup/status.json", LibPath: "/srv/backup/backup-lib.sh"}})
	if !r.OK {
		t.Fatal(r.Error)
	}
	if got := f.files[e.DBEnv]; !strings.Contains(got, "ISSBOARD_BACKUP_STATUS=/srv/backup/status.json\nISSBOARD_BACKUP_LIB=/srv/backup/backup-lib.sh\n") {
		t.Errorf("db.env: %q", got)
	}
	var v BackupView
	json.Unmarshal([]byte(e.Handle(ctx, Request{Action: BackupGet}).Output), &v)
	if v.Mode != "sendiri" || v.StatusPath != "/srv/backup/status.json" {
		t.Errorf("mode: %+v", v)
	}
	for _, bad := range []BackupConfig{
		{StatusPath: "/etc/shadow"},
		{StatusPath: "/srv/../etc/x.json"},
		{StatusPath: "relatif/status.json"},
		{StatusPath: "/srv/a b.json"},
		{StatusPath: "/srv/x.json\nEVIL=1"},
		{StatusPath: "/srv/x.json", LibPath: "/etc/shadow"},
		{StatusPath: "/srv/./x.json"},
	} {
		if r := e.Handle(ctx, Request{Action: BackupDBEnv, Backup: &bad}); r.OK {
			t.Errorf("jalur %+v diterima", bad)
		}
	}
	if r := e.Handle(ctx, Request{Action: BackupDBEnv}); !r.OK {
		t.Fatal(r.Error)
	}
	if _, ok := f.files[e.DBEnv]; ok {
		t.Error("matikan pemantauan: db.env masih ada")
	}
}

func TestBackupTimerDanJobButuhKunci(t *testing.T) {
	f, e := backupFake()
	ctx := context.Background()
	if r := e.Handle(ctx, Request{Action: BackupTimerSet, Value: 1}); r.OK {
		t.Error("jadwal menyala tanpa kunci")
	}
	if r := e.Handle(ctx, Request{Action: BackupJobStart, Target: "backup-run"}); r.OK {
		t.Error("job jalan tanpa kunci")
	}
	if r := e.Handle(ctx, Request{Action: BackupJobStart, Target: "zfs-install"}); r.OK {
		t.Error("backup.job menyalakan job non-backup")
	}
	e.Handle(ctx, Request{Action: BackupSave, Backup: fullConfig("kata-sandi-enkripsi-1")})
	if r := e.Handle(ctx, Request{Action: BackupTimerSet, Value: 1}); !r.OK {
		t.Fatal(r.Error)
	}
	if got := f.last(); got != "systemctl enable --now "+BackupTimer+" "+BackupUjiTimer {
		t.Errorf("perintah: %q", got)
	}
}

// Repo yang sudah ada terkunci dengan kata sandinya sendiri: kata sandi baru
// di form hanya untuk tujuan yang belum punya. Pengaturan tangan (WORK_DIR,
// RESTIC_MODE, kuota) bertahan; FILES dan HC_URL ikut tertulis.
func TestBackupSandiPerTujuanDanBerkas(t *testing.T) {
	f, e := backupFake()
	ctx := context.Background()
	f.files[e.BackupEnv] = "R2_REPOSITORY='s3:https://" + tR2Acc + ".r2.cloudflarestorage.com/backup-pg'\n" +
		"R2_ACCESS_KEY_ID='" + tR2Key + "'\nR2_SECRET_ACCESS_KEY='" + tR2Secret + "'\nR2_PASSWORD='sandi-lama-R2-xyz'\n" +
		"R2_QUOTA_GB='20'\nWORK_DIR='/tank/db'\nRESTIC_MODE='docker'\nHC_URL='https://hc-ping.com/abc-1'\n"
	c := fullConfig("sandi-baru-untuk-B2")
	c.R2.KeyID, c.R2.Secret = "", ""
	c.Stacks = nil
	c.Files = []backup.FileSource{{Name: "app", Paths: []string{"/srv/app/storage"}, Excludes: []string{"*/customers"}}}
	if r := e.Handle(ctx, Request{Action: BackupSave, Backup: c}); !r.OK {
		t.Fatal(r.Error)
	}
	env := f.files[e.BackupEnv]
	for _, want := range []string{"R2_PASSWORD='sandi-lama-R2-xyz'", "B2_PASSWORD='sandi-baru-untuk-B2'", "R2_QUOTA_GB='20'",
		"WORK_DIR='/tank/db'", "STATUS_JSON='/tank/db/status.json'", "RESTIC_MODE='docker'", "HC_URL='https://hc-ping.com/abc-1'",
		"FILES=(\n  \"app|/srv/app/storage|*/customers\"\n)"} {
		if !strings.Contains(env, want) {
			t.Errorf("tanpa %q:\n%s", want, env)
		}
	}
	if db := f.files[e.DBEnv]; !strings.Contains(db, "ISSBOARD_BACKUP_STATUS=/tank/db/status.json\n") {
		t.Errorf("db.env: %q", db)
	}
	var v BackupView
	json.Unmarshal([]byte(e.Handle(ctx, Request{Action: BackupGet}).Output), &v)
	if v.Mode != "bawaan" || !v.HCSet || v.WorkDir != "/tank/db" || len(v.Files) != 1 || !v.PasswordSet {
		t.Errorf("tampilan: %+v", v)
	}
	if strings.Contains(e.Handle(ctx, Request{Action: BackupGet}).Output, "abc-1") {
		t.Error("alamat healthchecks bocor ke tampilan")
	}
	// HC dihapus, sumber berkas jahat ditolak.
	empty := ""
	c.HCURL = &empty
	if r := e.Handle(ctx, Request{Action: BackupSave, Backup: c}); !r.OK || strings.Contains(f.files[e.BackupEnv], "HC_URL") {
		t.Errorf("HC_URL tidak terhapus: %v", r.Error)
	}
	for _, bad := range []string{"/", "/proc", "/a/../b", "/a b"} {
		c.Files = []backup.FileSource{{Name: "x", Paths: []string{bad}}}
		if r := e.Handle(ctx, Request{Action: BackupSave, Backup: c}); r.OK {
			t.Errorf("jalur %q diterima", bad)
		}
	}
	evil := "https://x.io/a'b"
	c.Files, c.HCURL = nil, &evil
	c.Stacks = []BackupStack{{"app", "app-db", "auto"}}
	if r := e.Handle(ctx, Request{Action: BackupSave, Backup: c}); r.OK {
		t.Error("HC_URL berkutip diterima")
	}
}

// Google Drive: token dirapikan ke rclone.conf 0600 (scope drive.file),
// backup.env hanya memuat repo + kata sandi; tampilan tanpa token.
func TestBackupGoogleDrive(t *testing.T) {
	f, e := backupFake()
	ctx := context.Background()
	tok := "Paste the following into your remote machine --->\n" +
		`{"access_token":"ya29.a0AfB_byC-xyz1234567","token_type":"Bearer","refresh_token":"1//0gAbCdEf-ghIJK_lmn","expiry":"2026-12-14T10:00:00.123+07:00"}` +
		"\n<---End paste"
	c := &BackupConfig{GD: &BackupGD{Folder: "issboard-restic", Token: tok}, Password: "kata-sandi-enkripsi-1",
		Stacks: []BackupStack{{"app", "app-db", "auto"}}}
	if r := e.Handle(ctx, Request{Action: BackupSave, Backup: c}); !r.OK {
		t.Fatal(r.Error)
	}
	conf := f.files[e.RcloneConf]
	if f.perms[e.RcloneConf] != 0o600 || !strings.Contains(conf, "[issboard-gd]\ntype = drive\nscope = drive.file\n") ||
		!strings.Contains(conf, `"refresh_token":"1//0gAbCdEf-ghIJK_lmn"`) || strings.Contains(conf, "client_id") {
		t.Fatalf("rclone.conf %o:\n%s", f.perms[e.RcloneConf], conf)
	}
	env := f.files[e.BackupEnv]
	if !strings.Contains(env, "GD_REPOSITORY='rclone:issboard-gd:issboard-restic'") || !strings.Contains(env, "GD_PASSWORD=") ||
		strings.Contains(env, "ya29") {
		t.Fatalf("backup.env:\n%s", env)
	}
	out := e.Handle(ctx, Request{Action: BackupGet}).Output
	var v BackupView
	json.Unmarshal([]byte(out), &v)
	if v.GD == nil || v.GD.Folder != "issboard-restic" || !v.GD.TokenSet || !v.GD.PasswordSet || !v.PasswordSet || strings.Contains(out, "ya29") {
		t.Fatalf("tampilan: %s", out)
	}
	// simpan lagi tanpa token = token lama tetap
	c.GD.Token = ""
	if r := e.Handle(ctx, Request{Action: BackupSave, Backup: c}); !r.OK || f.files[e.RcloneConf] != conf {
		t.Fatalf("token lama hilang: %v", r.Error)
	}
	for _, bad := range []*BackupGD{
		{Folder: "../x", Token: tok},
		{Folder: "ok", Token: `{"access_token":"x"}`},
		{Folder: "ok", Token: `{"access_token":"ya29.abcdefghij","refresh_token":"1//abc\ndef"}`},
		{Folder: "ok", Token: tok, ClientID: "evil", ClientSecret: "x"},
	} {
		c.GD = bad
		if r := e.Handle(ctx, Request{Action: BackupSave, Backup: c}); r.OK {
			t.Errorf("diterima: %+v", bad)
		}
	}
}

// 12C: tambah satu app ke pengaturan yang ada — tujuan, sandi, kunci, dan
// sumber lain tetap; yang bernama sama diganti; berkas tak dikenal ditolak.
func TestBackupAddApp(t *testing.T) {
	f, e := backupFake()
	ctx := context.Background()
	if r := e.Handle(ctx, Request{Action: BackupSave, Backup: fullConfig("kata-sandi-enkripsi-1")}); !r.OK {
		t.Fatal(r.Error)
	}
	before := f.files[e.BackupEnv]
	add := &BackupConfig{
		Stacks: []BackupStack{{"vault", "vault-db", "auto"}, {"app2", "app-db", "auto"}}, // app-db sudah ada → diganti
		Files:  []backup.FileSource{{Name: "vault-berkas", Paths: []string{"/srv/stacks/vault/.env", "/srv/stacks/vault/data"}}},
	}
	r := e.Handle(ctx, Request{Action: BackupAdd, Backup: add})
	if !r.OK {
		t.Fatal(r.Error)
	}
	env := f.files[e.BackupEnv]
	for _, want := range []string{
		"R2_SECRET_ACCESS_KEY='" + tR2Secret + "'", "B2_ACCESS_KEY_ID='" + tB2Key + "'", "R2_PASSWORD='kata-sandi-enkripsi-1'",
		"\"billing:billing-db:postgres\"", "\"vault:vault-db:auto\"", "\"app2:app-db:auto\"",
		"\"vault-berkas|/srv/stacks/vault/.env /srv/stacks/vault/data|\"",
	} {
		if !strings.Contains(env, want) {
			t.Errorf("tanpa %q:\n%s", want, env)
		}
	}
	if strings.Contains(env, "\"app:app-db:auto\"") {
		t.Errorf("container lama tidak diganti:\n%s", env)
	}
	if !strings.Contains(before, "R2_SECRET") {
		t.Fatal("prasyarat")
	}
	f.files[e.BackupEnv] = "R2_REPOSITORY='s3:https://contoh.lain/bucket'\nR2_PASSWORD='x'\n"
	if r := e.Handle(ctx, Request{Action: BackupAdd, Backup: add}); r.OK || !strings.Contains(r.Error, "tidak dikenali") {
		t.Errorf("berkas tangan: %+v", r)
	}
}

func TestGDTokenBase64(t *testing.T) {
	inner := `{"access_token":"ya29.a0AfB_byC123456789","token_type":"Bearer","refresh_token":"1//0gABCDEFGHIJKLMNOP","expiry":"2026-12-14T16:00:00.123+07:00"}`
	wrap, _ := json.Marshal(map[string]string{"token": inner})
	for name, in := range map[string]string{
		"json polos":         inner,
		"base64":             base64.RawStdEncoding.EncodeToString(wrap),
		"base64 padding":     base64.StdEncoding.EncodeToString(wrap),
		"terpotong baris":    strings.Join(splitEvery(base64.StdEncoding.EncodeToString(wrap), 40), "\n"),
		"dengan teks rclone": "Paste the following into your remote machine --->\n" + base64.RawStdEncoding.EncodeToString(wrap) + "\n<---End paste",
	} {
		got, err := gdToken(in)
		if err != nil || !strings.Contains(got, "1//0gABCDEFGHIJKLMNOP") {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	if _, err := gdToken(base64.RawStdEncoding.EncodeToString([]byte(`{"halo":"dunia yang panjang sekali isinya"}`))); err == nil {
		t.Error("base64 tanpa token harus ditolak")
	}
}

func splitEvery(s string, n int) []string {
	var out []string
	for len(s) > n {
		out, s = append(out, s[:n]), s[n:]
	}
	return append(out, s)
}
