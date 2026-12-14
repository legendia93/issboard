package ops

// Port yang dipesan stack yang sedang di-down.
//
// Port container yang berhenti masih terbaca dari Docker
// (collector.StoppedPorts), tapi `compose down` menghapus container-nya: yang
// tersisa hanya berkas compose. Tanpa cek ini, app katalog bisa mengambil
// port stack yang sedang dimatikan, lalu stack itu gagal menyala lagi.

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

// StackPorts: daftar port host stack terkelola yang tidak punya container
// sama sekali. Hanya baca.
const StackPorts = "stack.ports"

// StackPort: satu port host yang dipesan berkas compose sebuah stack.
type StackPort struct {
	Stack string `json:"stack"`
	Port  int    `json:"port"`
	Proto string `json:"proto"`
}

func (e *Executor) stackPorts(ctx context.Context) (string, error) {
	out := []StackPort{}
	raw, err := e.stackList(ctx)
	if err != nil {
		return "", err
	}
	var st StackListResult
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		return "", err
	}
	cc, err := e.composeCmd(ctx)
	if err != nil {
		b, _ := json.Marshal(out)
		return string(b), nil
	}
	for _, s := range st.Stacks {
		// Yang punya container (jalan atau berhenti) sudah terbaca dari
		// Docker — lebih tepat daripada berkas yang mungkin sudah disunting.
		if s.Total > 0 {
			continue
		}
		args := append(append(cc[1:], stackArgs(s)...), "config", "--format", "json")
		j, err := e.Run(ctx, cc[0], args...)
		if err != nil {
			continue // compose rusak atau docker-compose v1: tidak bisa dibaca, bukan alasan menolak
		}
		for _, p := range composePorts([]byte(j)) {
			p.Stack = s.Name
			out = append(out, p)
		}
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}

// composePorts membaca port host dari keluaran `compose config --format
// json`. published bisa string ("8080", "8080-8082") atau angka, tergantung
// versi compose; port tanpa published (acak dari Docker) tidak memesan apa pun.
func composePorts(j []byte) []StackPort {
	var c struct {
		Services map[string]struct {
			Ports []struct {
				Published any    `json:"published"`
				Protocol  string `json:"protocol"`
			} `json:"ports"`
		} `json:"services"`
	}
	if json.Unmarshal(j, &c) != nil {
		return nil
	}
	var out []StackPort
	for _, svc := range c.Services {
		for _, p := range svc.Ports {
			pub := ""
			switch v := p.Published.(type) {
			case string:
				pub = v
			case float64:
				pub = strconv.Itoa(int(v))
			}
			proto := p.Protocol
			if proto == "" {
				proto = "tcp"
			}
			lo, hi, _ := strings.Cut(pub, "-")
			a, err := strconv.Atoi(lo)
			if err != nil || a <= 0 || a > 65535 {
				continue
			}
			z := a
			if hi != "" {
				if n, err := strconv.Atoi(hi); err == nil && n >= a && n-a < 1000 && n <= 65535 {
					z = n
				}
			}
			for q := a; q <= z; q++ {
				out = append(out, StackPort{Port: q, Proto: proto})
			}
		}
	}
	return out
}
