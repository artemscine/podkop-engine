//go:build linux && !android

package route

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGuardReadsTheKernel(t *testing.T) {
	dir := t.TempDir()
	sockstat := filepath.Join(dir, "sockstat")
	require.NoError(t, os.WriteFile(sockstat, []byte("sockets: used 1925\nTCP: inuse 1872 orphan 0 tw 3 alloc 1880 mem 1401\nUDP: inuse 9 mem 4\nUDPLITE: inuse 0\nRAW: inuse 0\nFRAG: inuse 0 memory 0\n"), 0o644))
	tcp, udp := sockstatPages(sockstat)
	require.EqualValues(t, 1401, tcp)
	require.EqualValues(t, 4, udp)
	tcpMem := filepath.Join(dir, "tcp_mem")
	require.NoError(t, os.WriteFile(tcpMem, []byte("1167\t1557\t2334\n"), 0o644))
	require.EqualValues(t, 1557, nthField(tcpMem, 1))
	meminfo := filepath.Join(dir, "meminfo")
	require.NoError(t, os.WriteFile(meminfo, []byte("MemTotal:         107756 kB\nMemFree:            3020 kB\nMemAvailable:      14940 kB\n"), 0o644))
	require.EqualValues(t, 107756, firstField(meminfo, "MemTotal:"))
	require.EqualValues(t, 8<<20, guardFloor(16384<<10, 107756<<10), "OpenWrt from 128 MB on: half of 16 MB")
	require.EqualValues(t, 4<<20, guardFloor(8192<<10, 60<<20))
	require.EqualValues(t, 512<<20/16, guardFloor(0, 512<<20), "no reserve to read")
}

// The guard reads MemAvailable, and tells a real 0 from a reading it could not take.
func TestGuardReadsTheMemory(t *testing.T) {
	meminfo := filepath.Join(t.TempDir(), "meminfo")
	expect := func(available uint64, known bool, what string) {
		gotAvailable, gotKnown := guardAvailable(meminfo)
		require.Equal(t, known, gotKnown, what)
		require.Equal(t, available, gotAvailable, what)
	}
	write := func(content string) {
		require.NoError(t, os.WriteFile(meminfo, []byte(content), 0o644))
	}
	expect(0, false, "no file to read")
	write("MemTotal:         107756 kB\nMemFree:            3020 kB\n")
	expect(0, false, "no MemAvailable")
	write("MemTotal:         107756 kB\nMemFree:            3020 kB\nMemAvailable:          0 kB\n")
	expect(0, true, "MemAvailable of 0: the kernel's estimate was 0 or below")
	write("MemTotal:         107756 kB\nMemFree:            3020 kB\nMemAvailable:      14940 kB\n")
	expect(14940<<10, true, "MemAvailable")
}
