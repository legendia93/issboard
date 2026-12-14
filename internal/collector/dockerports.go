package collector

// Port milik container yang sedang berhenti: /proc/net hanya memperlihatkan
// yang LISTEN, jadi port stack yang mati tampak bebas — lalu stack itu gagal
// menyala begitu dinyalakan lagi. Docker menyimpan ikatannya di
// HostConfig.PortBindings walau container berhenti.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// StoppedPort: satu port host yang dipesan container berhenti.
type StoppedPort struct {
	Port      int
	Proto     string // tcp | udp
	Container string
	Project   string
}

func StoppedPorts(ctx context.Context, socket string) ([]StoppedPort, error) {
	b, err := dockerDo(ctx, socket, http.MethodGet, "/containers/json?all=1")
	if err != nil {
		return nil, err
	}
	var cs []struct {
		ID     string            `json:"Id"`
		Names  []string          `json:"Names"`
		State  string            `json:"State"`
		Labels map[string]string `json:"Labels"`
	}
	if err := json.Unmarshal(b, &cs); err != nil {
		return nil, fmt.Errorf("daftar container tidak terbaca: %w", err)
	}
	var out []StoppedPort
	for _, c := range cs {
		if c.State == "running" || c.State == "restarting" {
			continue
		}
		ib, err := dockerDo(ctx, socket, http.MethodGet, "/containers/"+c.ID+"/json")
		if err != nil {
			continue
		}
		name := strings.TrimPrefix(firstOr(c.Names, c.ID), "/")
		for _, p := range parsePortBindings(ib) {
			p.Container, p.Project = name, c.Labels["com.docker.compose.project"]
			out = append(out, p)
		}
	}
	return out, nil
}

func parsePortBindings(inspect []byte) []StoppedPort {
	var x struct {
		HostConfig struct {
			PortBindings map[string][]struct {
				HostIP   string `json:"HostIp"`
				HostPort string `json:"HostPort"`
			} `json:"PortBindings"`
		} `json:"HostConfig"`
	}
	if json.Unmarshal(inspect, &x) != nil {
		return nil
	}
	var out []StoppedPort
	for k, bs := range x.HostConfig.PortBindings {
		_, proto, _ := strings.Cut(k, "/")
		if proto == "" {
			proto = "tcp"
		}
		for _, b := range bs {
			// "8080" atau rentang "8080-8082"
			lo, hi, _ := strings.Cut(b.HostPort, "-")
			a, err := strconv.Atoi(lo)
			if err != nil || a <= 0 {
				continue // port acak dari Docker: tidak memesan apa pun
			}
			z := a
			if hi != "" {
				if n, err := strconv.Atoi(hi); err == nil && n >= a && n-a < 1000 {
					z = n
				}
			}
			for p := a; p <= z; p++ {
				out = append(out, StoppedPort{Port: p, Proto: proto})
			}
		}
	}
	return out
}
