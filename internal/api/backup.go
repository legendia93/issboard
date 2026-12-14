package api

// Backup database dari halaman kelola. issboard hanya meneruskan isian ke
// helper; kunci R2/B2 tidak disimpan di sini, tidak dicatat di log audit
// (auditTarget hanya membaca field tingkat atas tertentu), dan tidak pernah
// dikirim balik ke peramban — GET hanya memberi tahu "sudah diisi".

import (
	"net/http"

	"github.com/legendia93/issboard/internal/backup"
	"github.com/legendia93/issboard/internal/ops"
)

func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request) {
	if s.conf().Demo {
		writeJSON(w, http.StatusOK, ops.BackupView{
			Configured: true, PasswordSet: true, Timer: true, Restic: "docker", Mode: "bawaan", HCSet: true,
			WorkDir: ops.BackupWorkDir, StatusPath: ops.BackupStatusFile, LibPath: ops.BackupEnvFile,
			Files: []backup.FileSource{{Name: "app-files", Paths: []string{"/srv/app/storage"}, Excludes: []string{"cache"}},
				{Name: "foto-config", Paths: []string{"/srv/foto/config.json", "/srv/foto/data"}}},
			R2:     &ops.BackupTargetView{Account: "0123456789abcdef0123456789abcdef", Bucket: "backup-pg", KeyHint: "…8f90", SecretSet: true, PasswordSet: true},
			B2:     &ops.BackupTargetView{Account: "us-west-004", Bucket: "backup-pg-b2", KeyHint: "…0001", SecretSet: true, PasswordSet: true},
			Stacks: []ops.BackupStack{{Name: "app", Container: "app-db", User: "auto"}, {Name: "billing", Container: "billing-db", User: "auto"}, {Name: "foto", Container: "foto-db", User: "auto"}},
		})
		return
	}
	resp, err := ops.Call(r.Context(), s.conf().HelperSocket, ops.Request{Action: ops.BackupGet})
	if err == nil && !resp.OK {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": resp.Error})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"error": err.Error(), "stacks": []any{}, "mode": "off"})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(resp.Output))
}

func (s *Server) actBackupSave(r *http.Request, actor string) (string, error) {
	var c ops.BackupConfig
	if err := decode(r, &c); err != nil {
		return "", err
	}
	if c.R2 == nil && c.B2 == nil && c.GD == nil {
		return "", bad("isi minimal satu tujuan: R2, B2, atau Google Drive")
	}
	if len(c.Stacks) == 0 && len(c.Files) == 0 {
		return "", bad("pilih minimal satu container Postgres atau folder")
	}
	for _, f := range c.Files {
		if err := backup.ValidFileSource(f); err != nil {
			return "", bad("%v", err)
		}
	}
	c.StatusPath, c.LibPath = "", ""
	if s.conf().Demo {
		return demoOut(ops.BackupSave, ""), nil
	}
	return s.helper(r, ops.Request{Action: ops.BackupSave, Backup: &c, Actor: actor})
}

func (s *Server) actBackupDBEnv(r *http.Request, actor string) (string, error) {
	var b struct {
		StatusPath string `json:"status_path"`
		LibPath    string `json:"lib_path"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	if b.StatusPath != "" {
		if err := ops.ValidDBPath(b.StatusPath, true); err != nil {
			return "", bad("%v", err)
		}
		if b.LibPath != "" {
			if err := ops.ValidDBPath(b.LibPath, false); err != nil {
				return "", bad("%v", err)
			}
		}
	}
	if s.conf().Demo {
		return demoOut(ops.BackupDBEnv, b.StatusPath), nil
	}
	req := ops.Request{Action: ops.BackupDBEnv, Actor: actor}
	if b.StatusPath != "" {
		req.Backup = &ops.BackupConfig{StatusPath: b.StatusPath, LibPath: b.LibPath}
	}
	return s.helper(r, req)
}

func (s *Server) actBackupTimer(r *http.Request, actor string) (string, error) {
	var b struct {
		On bool `json:"on"`
	}
	if err := decode(r, &b); err != nil {
		return "", err
	}
	v := int64(0)
	if b.On {
		v = 1
	}
	if s.conf().Demo {
		return demoOut(ops.BackupTimerSet, map[bool]string{true: "nyala", false: "mati"}[b.On]), nil
	}
	return s.helper(r, ops.Request{Action: ops.BackupTimerSet, Value: v, Actor: actor})
}

// actBackupJob: init (memasang restic/jq → kelas S), backup sekarang, uji pulih.
func (s *Server) actBackupJob(name string) func(r *http.Request, actor string) (string, error) {
	return func(r *http.Request, actor string) (string, error) {
		if s.conf().Demo {
			return demoOut(ops.BackupJobStart, name), nil
		}
		return s.helper(r, ops.Request{Action: ops.BackupJobStart, Target: name, Actor: actor})
	}
}
