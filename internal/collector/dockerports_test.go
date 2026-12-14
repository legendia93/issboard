package collector

import (
	"strconv"
	"testing"
)

func TestParsePortBindings(t *testing.T) {
	in := `{"HostConfig":{"PortBindings":{"2283/tcp":[{"HostIp":"","HostPort":"2283"}],"53/udp":[{"HostIp":"0.0.0.0","HostPort":"53"}],"9000/tcp":[{"HostIp":"","HostPort":""}],"7000/tcp":[{"HostPort":"7000-7002"}]}}}`
	got := map[string]bool{}
	for _, p := range parsePortBindings([]byte(in)) {
		got[p.Proto+":"+strconv.Itoa(p.Port)] = true
	}
	for _, w := range []string{"tcp:2283", "udp:53", "tcp:7000", "tcp:7002"} {
		if !got[w] {
			t.Errorf("tanpa %s: %v", w, got)
		}
	}
	if len(got) != 5 {
		t.Errorf("port acak ikut terhitung: %v", got)
	}
}
