package urltestgroup

import (
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/trafficcontrol"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	N "github.com/sagernet/sing/common/network"

	"github.com/stretchr/testify/require"
)

func TestCloseFastestReservesHaveEqualPriority(t *testing.T) {
	a := newTestMember(C.TypeVLESS, "a", dialWorking)
	f1 := newTestMember(C.TypeVLESS, "f1", dialWorking)
	f2 := newTestMember(C.TypeVLESS, "f2", dialWorking)
	_, g := newTestFallbackGroup(t, "", "", members(a), members(f1, f2), map[string]uint16{"f2": 200})
	t.Cleanup(func() { g.Close() })
	g.fallbackFastest = true
	flows := watchTestFlows(g)
	through := record(t, flows, N.NetworkUDP, g.tag, "f2", "f2")

	setResult(g, "f1", 10)
	settle(t, g)
	require.Same(t, f1, g.selectedOutboundUDP.Load())
	require.True(t, g.returnedUDP.IsZero(), "a change of latency is not a return")
	roundAfterReturn(g)
	settle(t, g)
	require.Contains(t, openOnes(flows), through.Metadata().ID.String())

	setResult(g, "a", 500)
	settle(t, g)
	require.Same(t, a, g.selectedOutboundUDP.Load())
	roundAfterReturn(g)
	settle(t, g)
	waitOpen(t, flows, nil, "the primary should reclaim the flow after the next round")
}

func TestCloseNestedFailureUsesChildCheckForEachNetwork(t *testing.T) {
	tcp := newTestMember(C.TypeVLESS, "tcp", dialWorking)
	udp := newTestMember(C.TypeVLESS, "udp", dialWorking)
	child, inner := newTestFallbackGroup(t, "", "", members(tcp, udp), nil, map[string]uint16{"tcp": 10, "udp": 100})
	t.Cleanup(func() { inner.Close() })
	child.Adapter = outbound.NewAdapter(C.TypeURLTest, "child", networks, nil)
	inner.selectedOutboundUDP.Store(udp)
	f := newTestMember(C.TypeVLESS, "f", dialWorking)
	_, outer := newTestFallbackGroup(t, "", "", []adapter.Outbound{child}, members(f), map[string]uint16{"f": 200})
	t.Cleanup(func() { outer.Close() })
	flows := watchTestFlows(outer)
	outer.stalled.margin = 0
	record(t, flows, N.NetworkTCP, outer.tag, "child", "tcp")
	kept := []trafficcontrol.Tracker{
		record(t, flows, N.NetworkUDP, outer.tag, "child", "udp"),
		record(t, flows, N.NetworkTCP, "other", "child", "tcp"),
	}
	inner.memberDown("tcp", time.Now())
	settle(t, outer)
	require.Same(t, f, outer.selectedOutboundTCP.Load())
	require.Same(t, child, outer.selectedOutboundUDP.Load())
	waitOpen(t, flows, kept, "only this parent's silent TCP connection should close")
}

func TestCloseReturnedWaitsForRecoveryProof(t *testing.T) {
	a := newTestMember(C.TypeVLESS, "a", dialWorking)
	f := newTestMember(C.TypeVLESS, "f", dialWorking)
	_, g := newTestFallbackGroup(t, "", "", members(a), members(f), map[string]uint16{"f": 20})
	t.Cleanup(func() { g.Close() })
	g.fallbackRecovery = newFallbackRecovery(&option.URLTestFallbackRecoveryOptions{})
	flows := watchTestFlows(g)
	through := record(t, flows, N.NetworkTCP, g.tag, "f", "f")
	receive(t, through)
	base := time.Now().Add(-4 * g.interval)
	g.fallbackRecovery.members["a"] = &fallbackRecoveryMember{failuresAt: base}
	g.memberUp("a", &adapter.URLTestHistory{Time: base.Add(g.interval), Delay: 10})
	// A recovering primary can serve new dials if it is the only responding path.
	setResult(g, "f", 0)
	settle(t, g)
	require.Same(t, a, g.selectedOutboundTCP.Load())
	roundAfterReturn(g)
	settle(t, g)
	require.False(t, g.returnedTCP.IsZero())
	require.Contains(t, openOnes(flows), through.Metadata().ID.String())
	for i := 2; i <= 3; i++ {
		g.memberUp("a", &adapter.URLTestHistory{Time: base.Add(time.Duration(i) * g.interval), Delay: 10})
		roundAfterReturn(g)
		settle(t, g)
	}
	waitOpen(t, flows, nil, "confirmed recovery should move the flow")
}
