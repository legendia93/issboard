package api

import (
	"bytes"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/legendia93/issboard/internal/config"
)

// Kunci R2/B2 dan kata sandi enkripsi tidak boleh masuk log audit issboard.
func TestBackupRahasiaTidakDiLog(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	cfg := config.Default()
	cfg.Demo = true
	h := srv(cfg)
	ck, csrf, _ := login(t, h, "demo", "demo")
	w := post(h, "/api/v1/backup/save", backupBody, map[string]string{"Cookie": ck, "X-CSRF-Token": csrf})
	if w.Code != http.StatusOK {
		t.Fatalf("HTTP %d %s", w.Code, w.Body)
	}
	if !strings.Contains(buf.String(), "aksi=backup.save") {
		t.Fatalf("audit tidak tercatat: %s", buf.String())
	}
	for _, s := range []string{"KUNCIRAHASIAR2X", "SECRETRAHASIAR2X", "SANDIRAHASIA"} {
		if strings.Contains(buf.String(), s) {
			t.Errorf("log memuat rahasia %q:\n%s", s, buf.String())
		}
	}
	if w := post(h, "/api/v1/backup/dbenv", `{"status_path":"/etc/shadow"}`, map[string]string{"Cookie": ck, "X-CSRF-Token": csrf}); w.Code != http.StatusBadRequest {
		t.Errorf("jalur status sembarang: HTTP %d", w.Code)
	}
}
