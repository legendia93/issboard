package ops

// Umur snapshot buatan issboard (issboard-snap-expire.timer, root, sekali
// sehari). Sanoid hanya memangkas autosnap_ miliknya; titik aman yang dibuat
// issboard (snapshot manual, pra-konversi, pra-pembaruan app) dulu menumpuk
// sampai dihapus tangan. Yang dihapus HANYA nama yang persis berbentuk
// buatan issboard — snapshot yang dinamai orang tidak pernah disentuh.

import (
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	reSnapOurs   = regexp.MustCompile(`@issboard_[0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{2}:[0-9]{2}:[0-9]{2}(_[A-Za-z0-9_-]{1,32})?$`)
	reSnapUpdate = regexp.MustCompile(`@issboard-update-[0-9]{8}-[0-9]{6}$`)
)

// ExpiredSnaps: dari `zfs list -H -p -t snapshot -o name,creation,userrefs,clones`,
// snapshot issboard yang lebih tua dari keep. Yang di-hold atau punya clone
// dilewati (zfs akan menolaknya juga, tapi lebih jelas tidak dicoba).
func ExpiredSnaps(list string, keep time.Duration, now time.Time) (expired, skipped []string) {
	for _, l := range strings.Split(list, "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 4 {
			continue
		}
		name := f[0]
		if !reSnapOurs.MatchString(name) && !reSnapUpdate.MatchString(name) {
			continue
		}
		sec, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil || now.Sub(time.Unix(sec, 0)) < keep {
			continue
		}
		if f[2] != "0" || (f[3] != "-" && f[3] != "") {
			skipped = append(skipped, name)
			continue
		}
		expired = append(expired, name)
	}
	sort.Strings(expired)
	return expired, skipped
}

// ExpireSnapshots: dipanggil `issboard-helper snap-expire`. days 0 = mati.
func ExpireSnapshots(days int) error {
	if days <= 0 {
		fmt.Println("snap_keep_days = 0: snapshot issboard tidak dihapus otomatis")
		return nil
	}
	out, err := exec.Command("zfs", "list", "-H", "-p", "-t", "snapshot", "-o", "name,creation,userrefs,clones").Output()
	if err != nil {
		return fmt.Errorf("zfs list: %w", err)
	}
	exp, skip := ExpiredSnaps(string(out), time.Duration(days)*24*time.Hour, time.Now())
	for _, n := range skip {
		fmt.Printf("dilewati (hold/clone): %s\n", n)
	}
	var bad []string
	for _, n := range exp {
		// satu per satu, tanpa -r: anak yang tidak bernama sama tetap aman
		if b, err := exec.Command("zfs", "destroy", n).CombinedOutput(); err != nil {
			fmt.Printf("gagal: %s: %s\n", n, strings.TrimSpace(string(b)))
			bad = append(bad, n)
			continue
		}
		fmt.Printf("dihapus: %s\n", n)
	}
	fmt.Printf("%d snapshot issboard lebih tua dari %d hari dihapus\n", len(exp)-len(bad), days)
	if len(bad) > 0 {
		return fmt.Errorf("%d snapshot gagal dihapus", len(bad))
	}
	return nil
}
