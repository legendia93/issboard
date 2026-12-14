package ops

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestExpiredSnaps(t *testing.T) {
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	old := now.Add(-15 * 24 * time.Hour).Unix()
	young := now.Add(-13 * 24 * time.Hour).Unix()
	row := func(n string, c int64, refs, clones string) string {
		return strings.Join([]string{n, itoa64(c), refs, clones}, "\t")
	}
	list := strings.Join([]string{
		row("tank/prod@issboard_2026-12-13_16:15:41_pra-konversi", old, "0", "-"),
		row("tank/prod@issboard_2026-12-13_16:15:41", old, "0", "-"),
		row("tank/prod/app@issboard-update-20261214-070917", old, "0", "-"),
		row("tank/prod@issboard_2026-12-20_10:00:00_pra-konversi", young, "0", "-"),
		row("tank/prod@autosnap_2026-12-01_00:00:00_daily", old, "0", "-"),
		row("tank/media@jangkar-2026-08-14", old, "0", "-"),
		row("tank/prod@issboard_2026-12-13_16:15:41_x; rm -rf", old, "0", "-"),
		row("tank/prod@issboard_2026-12-12_01:00:00_tahan", old, "1", "-"),
		row("tank/prod@issboard_2026-12-12_02:00:00", old, "0", "tank/klon"),
	}, "\n")
	exp, skip := ExpiredSnaps(list, 14*24*time.Hour, now)
	want := []string{"tank/prod/app@issboard-update-20261214-070917", "tank/prod@issboard_2026-12-13_16:15:41", "tank/prod@issboard_2026-12-13_16:15:41_pra-konversi"}
	if strings.Join(exp, ",") != strings.Join(want, ",") {
		t.Errorf("dihapus %v", exp)
	}
	if len(skip) != 2 {
		t.Errorf("dilewati %v", skip)
	}
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }
