package ops

import "testing"

func TestComposePorts(t *testing.T) {
	j := `{"services":{
	  "web":{"ports":[{"target":80,"published":"8080","protocol":"tcp"},{"target":443,"published":8443}]},
	  "dns":{"ports":[{"target":53,"published":"53","protocol":"udp"},{"target":9000}]},
	  "rng":{"ports":[{"target":100,"published":"7000-7002"}]}}}`
	got := map[StackPort]bool{}
	for _, p := range composePorts([]byte(j)) {
		got[p] = true
	}
	for _, w := range []StackPort{{Port: 8080, Proto: "tcp"}, {Port: 8443, Proto: "tcp"}, {Port: 53, Proto: "udp"},
		{Port: 7000, Proto: "tcp"}, {Port: 7001, Proto: "tcp"}, {Port: 7002, Proto: "tcp"}} {
		if !got[w] {
			t.Errorf("tidak terbaca: %+v", w)
		}
	}
	if len(got) != 6 {
		t.Errorf("port tanpa published tidak boleh dihitung: %v", got)
	}
	if composePorts([]byte("bukan json")) != nil {
		t.Error("json rusak harus kosong")
	}
}
