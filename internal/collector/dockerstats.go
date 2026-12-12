package collector

// Pemakaian resource per container, untuk halaman kelola. Diambil hanya saat
// bagian Container dibuka (bukan bagian dari /status): satu panggilan stats
// Docker menunggu satu siklus sampel (~1 detik) supaya CPU% bisa dihitung,
// dan itu terlalu mahal untuk dashboard yang dibuka tanpa login.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

type ContainerStats struct {
	Name    string `json:"name"`
	Project string `json:"project,omitempty"`
	// CPUPct: 100 = satu inti penuh (cara `docker stats` menghitung), jadi
	// container yang memakai 4 inti bisa 400%.
	CPUPct float64 `json:"cpu_pct"`
	// MemBytes: tanpa page cache yang bisa dibuang (inactive_file), seperti
	// `docker stats`. Page cache bukan memori yang "dipakai" app.
	MemBytes int64 `json:"mem_bytes"`
	// MemLimit: batas cgroup; sama dengan RAM host bila container tanpa batas.
	MemLimit int64  `json:"mem_limit"`
	NetRx    int64  `json:"net_rx"`
	NetTx    int64  `json:"net_tx"`
	BlkRead  int64  `json:"blk_read"`
	BlkWrite int64  `json:"blk_write"`
	PIDs     int64  `json:"pids"`
	Error    string `json:"error,omitempty"`
}

type rawStats struct {
	CPU struct {
		Usage struct {
			Total  uint64   `json:"total_usage"`
			PerCPU []uint64 `json:"percpu_usage"`
		} `json:"cpu_usage"`
		System uint64 `json:"system_cpu_usage"`
		Online uint32 `json:"online_cpus"`
	} `json:"cpu_stats"`
	PreCPU struct {
		Usage struct {
			Total uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		System uint64 `json:"system_cpu_usage"`
	} `json:"precpu_stats"`
	Mem struct {
		Usage uint64            `json:"usage"`
		Limit uint64            `json:"limit"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
	Networks map[string]struct {
		Rx uint64 `json:"rx_bytes"`
		Tx uint64 `json:"tx_bytes"`
	} `json:"networks"`
	Blkio struct {
		IO []struct {
			Op    string `json:"op"`
			Value uint64 `json:"value"`
		} `json:"io_service_bytes_recursive"`
	} `json:"blkio_stats"`
	PIDs struct {
		Current uint64 `json:"current"`
	} `json:"pids_stats"`
}

func parseStats(r io.Reader) (ContainerStats, error) {
	var s rawStats
	if err := json.NewDecoder(r).Decode(&s); err != nil {
		return ContainerStats{}, fmt.Errorf("stats tidak terbaca: %w", err)
	}
	var out ContainerStats
	// Rumus yang sama dengan `docker stats`.
	cpuD := float64(s.CPU.Usage.Total) - float64(s.PreCPU.Usage.Total)
	sysD := float64(s.CPU.System) - float64(s.PreCPU.System)
	online := float64(s.CPU.Online)
	if online == 0 {
		online = float64(len(s.CPU.Usage.PerCPU))
	}
	if cpuD > 0 && sysD > 0 && online > 0 {
		out.CPUPct = cpuD / sysD * online * 100
	}
	// cgroup v2: inactive_file; v1: total_inactive_file. Yang tidak ada = 0.
	cache := s.Mem.Stats["inactive_file"]
	if v, ok := s.Mem.Stats["total_inactive_file"]; ok && cache == 0 {
		cache = v
	}
	if s.Mem.Usage > cache {
		out.MemBytes = int64(s.Mem.Usage - cache)
	}
	out.MemLimit = int64(s.Mem.Limit)
	for _, n := range s.Networks {
		out.NetRx += int64(n.Rx)
		out.NetTx += int64(n.Tx)
	}
	for _, b := range s.Blkio.IO {
		switch strings.ToLower(b.Op) {
		case "read":
			out.BlkRead += int64(b.Value)
		case "write":
			out.BlkWrite += int64(b.Value)
		}
	}
	out.PIDs = int64(s.PIDs.Current)
	return out, nil
}

// CollectStats: container yang jalan saja (yang berhenti tidak punya angka).
// Paralel dengan batas 8 sambungan sekaligus, dan satu tenggat untuk semuanya:
// satu container yang macet tidak menahan sisanya, ia hanya kosong + error.
func CollectStats(ctx context.Context, socket string, cs []Container) []ContainerStats {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	var run []Container
	for _, c := range cs {
		if strings.EqualFold(c.State, "running") {
			run = append(run, c)
		}
	}
	out := make([]ContainerStats, len(run))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, c := range run {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			st := ContainerStats{}
			body, err := dockerDo(ctx, socket, "GET", "/containers/"+c.ID+"/stats?stream=false")
			if err == nil {
				st, err = parseStats(bytes.NewReader(body))
			}
			if err != nil {
				st.Error = err.Error()
			}
			st.Name, st.Project = c.Name, c.Project
			out[i] = st
		}()
	}
	wg.Wait()
	return out
}

// DemoStats: angka yang masuk akal untuk container demo yang jalan.
func DemoStats(cs []Container) []ContainerStats {
	var out []ContainerStats
	for i, c := range cs {
		if !strings.EqualFold(c.State, "running") {
			continue
		}
		f := float64(i%7 + 1)
		out = append(out, ContainerStats{
			Name: c.Name, Project: c.Project,
			CPUPct: f * 3.7, MemBytes: int64(f*96) << 20, MemLimit: 32 << 30,
			NetRx: int64(f * 1.3e9), NetTx: int64(f * 4.1e8),
			BlkRead: int64(f * 2.2e9), BlkWrite: int64(f * 7.5e8), PIDs: int64(f*4 + 3),
		})
	}
	return out
}
