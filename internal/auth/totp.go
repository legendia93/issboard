package auth

// TOTP (RFC 6238): kode 6 digit, langkah 30 detik, HMAC-SHA1 — bentuk yang
// dipahami semua aplikasi authenticator (Aegis, 2FAS, Google Authenticator).
// Opsional: selama berkas kredensial tidak punya baris `totp:`, login tetap
// cukup kata sandi.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	totpStep   = 30 * time.Second
	totpDigits = 6
	// Selisih jam HP dan server sampai ±30 detik masih diterima.
	totpSkew = 1
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret: 20 byte acak (160 bit, anjuran RFC 4226).
func NewTOTPSecret() []byte {
	b := make([]byte, 20)
	_, _ = rand.Read(b)
	return b
}

func EncodeTOTP(secret []byte) string { return b32.EncodeToString(secret) }

// DecodeTOTP menerima huruf kecil dan spasi, seperti yang biasa disalin orang.
func DecodeTOTP(s string) ([]byte, error) {
	s = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), " ", ""))
	b, err := b32.DecodeString(strings.TrimRight(s, "="))
	if err != nil || len(b) < 10 || len(b) > 64 {
		return nil, fmt.Errorf("rahasia TOTP tidak sah")
	}
	return b, nil
}

func totpAt(secret []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	h := hmac.New(sha1.New, secret)
	h.Write(msg[:])
	sum := h.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	v := binary.BigEndian.Uint32(sum[off:off+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, v%1_000_000)
}

// TOTPCode: kode untuk saat t (dipakai test dan contoh).
func TOTPCode(secret []byte, t time.Time) string {
	return totpAt(secret, uint64(t.Unix())/uint64(totpStep.Seconds()))
}

// VerifyTOTP membandingkan dalam waktu tetap, untuk langkah sekarang ±1.
func VerifyTOTP(secret []byte, code string, now time.Time) bool {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(secret) == 0 || len(code) != totpDigits {
		return false
	}
	c := uint64(now.Unix()) / uint64(totpStep.Seconds())
	ok := 0
	for d := -totpSkew; d <= totpSkew; d++ {
		ok |= subtle.ConstantTimeCompare([]byte(totpAt(secret, c+uint64(int64(d)))), []byte(code))
	}
	return ok == 1
}

// TOTPURI: otpauth:// untuk QR atau tautan yang dibuka aplikasi authenticator.
func TOTPURI(secret []byte, user, host string) string {
	label := url.PathEscape("issboard:" + user + "@" + host)
	q := url.Values{"secret": {EncodeTOTP(secret)}, "issuer": {"issboard"}}
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// Enabled: berkas kredensial punya rahasia TOTP.
func (c Credentials) TOTPEnabled() bool { return len(c.TOTP) > 0 }

// SetupToken menandatangani rahasia yang sedang disiapkan (berlaku 10 menit),
// supaya konfirmasinya tetap stateless: halaman mengirim balik rahasia + token
// + kode, dan server tahu rahasia itu memang buatannya untuk sesi ini.
func (c Credentials) SetupToken(s Session, secret string, now time.Time) string {
	exp := fmt.Sprint(now.Add(10 * time.Minute).Unix())
	return exp + "." + b32.EncodeToString(c.mac("totp-setup", s.nonce+"\n"+secret+"\n"+exp))
}

func (c Credentials) CheckSetupToken(s Session, secret, tok string, now time.Time) bool {
	exp, m, ok := strings.Cut(tok, ".")
	if !ok {
		return false
	}
	mac, err := b32.DecodeString(m)
	if err != nil || !hmac.Equal(mac, c.mac("totp-setup", s.nonce+"\n"+secret+"\n"+exp)) {
		return false
	}
	var e int64
	_, err = fmt.Sscan(exp, &e)
	return err == nil && now.Unix() < e
}
