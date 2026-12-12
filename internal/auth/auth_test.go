package auth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func creds(t *testing.T) Credentials {
	t.Helper()
	h, err := HashPasswordIter("rahasia-panjang", 1000)
	if err != nil {
		t.Fatal(err)
	}
	return Credentials{User: "admin", Hash: h, Secret: NewSecret()}
}

func TestVerify(t *testing.T) {
	c := creds(t)
	if !c.Verify("admin", "rahasia-panjang") {
		t.Error("kata sandi benar ditolak")
	}
	for _, k := range [][2]string{{"admin", "salah"}, {"root", "rahasia-panjang"}, {"", ""}} {
		if c.Verify(k[0], k[1]) {
			t.Errorf("%q/%q diterima", k[0], k[1])
		}
	}
}

func TestSesiBertandaTangan(t *testing.T) {
	c := creds(t)
	now := time.Now()
	val, s := c.NewSession(now)

	if got, ok := c.ParseSession(val, now); !ok || got.User != "admin" {
		t.Fatal("sesi sah ditolak")
	}
	// Sesi harus selamat dari restart proses: tidak ada state di memori,
	// jadi kredensial yang dimuat ulang dari berkas tetap menerimanya.
	c2 := Credentials{User: c.User, Hash: c.Hash, Secret: append([]byte(nil), c.Secret...)}
	if _, ok := c2.ParseSession(val, now); !ok {
		t.Error("sesi hilang setelah kredensial dimuat ulang — idle-exit akan me-logout orang")
	}
	if _, ok := c.ParseSession(val, now.Add(SessionTTL+time.Second)); ok {
		t.Error("sesi kedaluwarsa diterima")
	}
	// Rahasia baru (set-password) me-logout semua orang.
	c3 := c
	c3.Secret = NewSecret()
	if _, ok := c3.ParseSession(val, now); ok {
		t.Error("sesi lama diterima setelah rahasia diganti")
	}
	// Payload yang diubah tanpa tanda tangan baru harus ditolak.
	p, m, _ := strings.Cut(val, ".")
	if _, ok := c.ParseSession(p+"x."+m, now); ok {
		t.Error("payload yang dirusak diterima")
	}
	if !c.CheckCSRF(s, c.CSRF(s)) || c.CheckCSRF(s, "") || c.CheckCSRF(s, "00") {
		t.Error("pemeriksaan CSRF salah")
	}
}

func TestSimpanMuat(t *testing.T) {
	p := filepath.Join(t.TempDir(), "auth")
	if _, err := Load(p); err != ErrNotConfigured {
		t.Fatalf("berkas tidak ada harus ErrNotConfigured, dapat %v", err)
	}
	c := creds(t)
	if err := Save(p, c, -1); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o640 {
		t.Errorf("mode %o, harus 0640", st.Mode().Perm())
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Verify("admin", "rahasia-panjang") {
		t.Error("kredensial yang dimuat tidak memverifikasi")
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter()
	now := time.Now()
	for i := 0; i < l.Max; i++ {
		if ok, _ := l.Allowed("1.2.3.4", now); !ok {
			t.Fatalf("ditahan terlalu dini pada percobaan %d", i)
		}
		l.Fail("1.2.3.4", now)
	}
	if ok, _ := l.Allowed("1.2.3.4", now); ok {
		t.Error("tidak ditahan setelah batas")
	}
	if ok, _ := l.Allowed("5.6.7.8", now); !ok {
		t.Error("alamat lain ikut ditahan")
	}
	if ok, _ := l.Allowed("1.2.3.4", now.Add(l.Window)); !ok {
		t.Error("masih ditahan setelah jendela lewat")
	}
}

func TestSudoToken(t *testing.T) {
	c := Credentials{User: "admin", Secret: []byte("rahasia-uji-0123456789")}
	now := time.Now()
	_, s1 := c.NewSession(now)
	_, s2 := c.NewSession(now)
	tok := c.SudoToken(s1, now)
	if !c.CheckSudo(s1, tok, now.Add(SudoTTL-time.Second)) {
		t.Fatal("token sah ditolak")
	}
	if c.CheckSudo(s1, tok, now.Add(SudoTTL+time.Second)) {
		t.Error("token kedaluwarsa diterima")
	}
	if c.CheckSudo(s2, tok, now) {
		t.Error("token sesi lain diterima — harus terikat ke sesi")
	}
	exp, m, _ := strings.Cut(tok, ".")
	_ = exp
	if c.CheckSudo(s1, "9999999999."+m, now) {
		t.Error("masa berlaku yang diubah diterima")
	}
}

func TestTOTP(t *testing.T) {
	// RFC 6238 lampiran B, SHA1, rahasia "12345678901234567890", 8 digit →
	// 6 digit terakhir.
	sec := []byte("12345678901234567890")
	for ts, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 2000000000: "279037"} {
		if got := TOTPCode(sec, time.Unix(ts, 0)); got != want {
			t.Errorf("%d: %s, mau %s", ts, got, want)
		}
	}
	now := time.Unix(1234567890, 0)
	if !VerifyTOTP(sec, "005924", now) || !VerifyTOTP(sec, TOTPCode(sec, now.Add(-30*time.Second)), now) {
		t.Fatal("kode sekarang / langkah sebelumnya harus diterima")
	}
	if VerifyTOTP(sec, TOTPCode(sec, now.Add(-90*time.Second)), now) || VerifyTOTP(sec, "", now) || VerifyTOTP(nil, "005924", now) {
		t.Fatal("kode lama / kosong diterima")
	}
	enc := EncodeTOTP(sec)
	back, err := DecodeTOTP(strings.ToLower(enc[:8]) + " " + enc[8:])
	if err != nil || string(back) != string(sec) {
		t.Fatal("decode")
	}
}

func TestTOTPSimpanMuat(t *testing.T) {
	p := filepath.Join(t.TempDir(), "auth")
	c := Credentials{User: "admin", Hash: "x", Secret: NewSecret(), TOTP: NewTOTPSecret()}
	if err := Save(p, c, -1); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil || !got.TOTPEnabled() || string(got.TOTP) != string(c.TOTP) {
		t.Fatalf("%v %+v", err, got)
	}
	c.TOTP = nil
	Save(p, c, -1)
	if got, _ := Load(p); got.TOTPEnabled() {
		t.Fatal("totp mati tetap terbaca")
	}
}

func TestSetupToken(t *testing.T) {
	c := Credentials{User: "admin", Secret: NewSecret()}
	_, s := c.NewSession(time.Now())
	tok := c.SetupToken(s, "ABC", time.Now())
	if !c.CheckSetupToken(s, "ABC", tok, time.Now()) || c.CheckSetupToken(s, "ABD", tok, time.Now()) ||
		c.CheckSetupToken(s, "ABC", tok, time.Now().Add(11*time.Minute)) {
		t.Fatal("token setup")
	}
}
