package collector

import (
	"strings"
	"testing"
)

// Contoh jawaban /containers/{id}/stats?stream=false dari cgroup v2.
const statsV2 = `{
 "cpu_stats":{"cpu_usage":{"total_usage":2500000000},"system_cpu_usage":110000000000,"online_cpus":4},
 "precpu_stats":{"cpu_usage":{"total_usage":2000000000},"system_cpu_usage":100000000000},
 "memory_stats":{"usage":524288000,"limit":8589934592,"stats":{"inactive_file":104857600}},
 "networks":{"eth0":{"rx_bytes":1000,"tx_bytes":200},"eth1":{"rx_bytes":24,"tx_bytes":6}},
 "blkio_stats":{"io_service_bytes_recursive":[{"op":"read","value":4096},{"op":"write","value":8192},{"op":"Read","value":4}]},
 "pids_stats":{"current":17}
}`

func TestParseStats(t *testing.T) {
	s, err := parseStats(strings.NewReader(statsV2))
	if err != nil {
		t.Fatal(err)
	}
	// CPU: 0.5e9 / 10e9 × 4 inti × 100 = 20%.
	if s.CPUPct < 19.99 || s.CPUPct > 20.01 {
		t.Errorf("CPU%% = %v, seharusnya 20", s.CPUPct)
	}
	// Memori tanpa page cache: 500 MiB − 100 MiB.
	if s.MemBytes != 400<<20 || s.MemLimit != 8<<30 {
		t.Errorf("memori = %d/%d", s.MemBytes, s.MemLimit)
	}
	if s.NetRx != 1024 || s.NetTx != 206 || s.BlkRead != 4100 || s.BlkWrite != 8192 || s.PIDs != 17 {
		t.Errorf("jaringan/disk/pids salah: %+v", s)
	}
}

// Container yang baru mulai: precpu kosong. Tidak boleh jadi angka raksasa.
func TestParseStatsTanpaSampelSebelumnya(t *testing.T) {
	s, err := parseStats(strings.NewReader(`{"cpu_stats":{"cpu_usage":{"total_usage":5},"system_cpu_usage":0,"online_cpus":2},"memory_stats":{"usage":10,"limit":100}}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.CPUPct != 0 || s.MemBytes != 10 {
		t.Errorf("%+v", s)
	}
}
