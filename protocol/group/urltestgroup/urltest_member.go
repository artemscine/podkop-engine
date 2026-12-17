package urltestgroup

import (
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
)

// What the group keeps of a member (podkop-engine).
//
// Each group keeps its own test history by real tag and publishes results to the
// process history for the Clash API and embedders. The rest of the group's evidence
// is in one record here, by the same tag: its dials, the tests of its failed and of
// its unanswered connections, the first answers of its connections, its download test, the
// rounds it failed, the probes before a switch to it. It was a table for each, twelve of
// them, each locked its own way.
//
// A field keeps the locking its table had: what was read without a lock is an atomic or a
// stamp, what was under a mutex of the group is still under it (named at the field). A
// record is made the first time a tag is asked for and stays for the life of the group: a
// member of a nested group is a tag the group does not list.

// memberState is the record of a member.
type memberState struct {
	// the last TCP dial through the member that succeeded, since the epoch of the group; 0:
	// none (memberSucceeded)
	lastSuccess atomic.Int64
	// a failure of this host's own network waits to be judged (afterLocalFailure)
	localFailure atomic.Bool
	// the tests of its failed dials and of its unanswered connections (confirmWith); under
	// confirmAccess
	confirm    memberConfirm
	unanswered memberConfirm
	// the first answers of its connections (urltest_response.go); nil until one is watched
	responses atomic.Pointer[memberResponses]
	// the download test (urltest_download.go): frozen until a test result newer than this,
	// and whether as one whose download came whole and throttled (it still carries
	// connections); its tests that stopped or were slow, in a row (under frozenAccess);
	// since when a test of it runs; when one could not run last
	frozen         stamp
	frozenSlow     atomic.Bool
	frozenStops    int
	downloadTest   stamp
	downloadUnsure stamp
	// the rounds it failed in a row, and until when the periodic rounds pass it over
	// (urltest_dead.go); under deadAccess
	deadRounds int
	deadUntil  time.Time
	// The last failure handled by closeSilent, by direct member and network.
	// A nested group can use different leaves for TCP and UDP.
	silentClosedTCP, silentClosedUDP stamp
	// the loss probe before a switch to it (urltest_loss.go): since when one runs, and when
	// the last one began
	switchProbe  stamp
	switchProbed stamp
	// its UDP (urltest_udp.go): the flows through it and its UDP tests, with a lock of
	// their own; the tests of a suspicion of its UDP, under confirmAccess
	udp        udpWatch
	udpConfirm memberConfirm
}

// state returns the record of the member with the real tag.
func (g *URLTestGroup) state(tag string) *memberState {
	value, loaded := g.states.Load(tag)
	if !loaded {
		value, _ = g.states.LoadOrStore(tag, new(memberState))
	}
	return value.(*memberState)
}

// frozenAt tells until which test result the member is frozen, and whether it is.
func (g *URLTestGroup) frozenAt(tag string) (time.Time, bool) {
	return g.state(tag).frozen.load()
}

// alive tells whether the member answers: its last URL test passed, and nothing has
// found it down since.
func (g *URLTestGroup) alive(tag string) bool {
	return g.history.LoadURLTestHistory(tag) != nil
}

// memberDown writes that the member does not answer. It is the one place where the group
// does: for a test of a round that failed, for a failed dial of a protocol that contacts
// only its server, and for the test of a suspicion that failed.
func (g *URLTestGroup) memberDown(tag string, at time.Time) {
	g.recoveryFailed(tag)
	g.history.StoreURLTestFailure(tag, at)
	g.checkedMembers.Store(tag, struct{}{})
	if g.sharedHistory != nil {
		g.sharedHistory.StoreURLTestFailure(tag, at)
	}
}

// memberUp writes the result of a URL test of the member that passed.
func (g *URLTestGroup) memberUp(tag string, result *adapter.URLTestHistory) {
	if g.fallbackRecovery != nil {
		g.fallbackRecovery.answered(tag, result.Time, g.interval)
	}
	g.history.StoreURLTestHistory(tag, result)
	g.checkedMembers.Store(tag, struct{}{})
	if g.sharedHistory != nil {
		g.sharedHistory.CopyMemberFrom(g.history, tag, true, false, false)
	}
}

// stamp is a time of a record that is read without a lock; the zero stamp holds none. The
// time is kept whole, with its reading of the monotonic clock: the clock of a router steps
// at its first NTP sync, and what is compared here are times of this process.
type stamp struct {
	value atomic.Pointer[time.Time]
}

func (s *stamp) load() (time.Time, bool) {
	held := s.value.Load()
	if held == nil {
		return time.Time{}, false
	}
	return *held, true
}

func (s *stamp) store(at time.Time) {
	s.value.Store(&at)
}

func (s *stamp) clear() {
	s.value.Store(nil)
}

// begin sets the stamp when it holds no time, and tells whether it did; when it holds one,
// that one is returned.
func (s *stamp) begin(at time.Time) (time.Time, bool) {
	for {
		if s.value.CompareAndSwap(nil, &at) {
			return at, true
		}
		if held := s.value.Load(); held != nil {
			return *held, false
		}
	}
}

// replace sets the stamp when it still holds earlier, and tells whether it did.
func (s *stamp) replace(earlier time.Time, at time.Time) bool {
	held := s.value.Load()
	return held != nil && *held == earlier && s.value.CompareAndSwap(held, &at)
}

// end clears the stamp when it still holds at, and tells whether it did.
func (s *stamp) end(at time.Time) bool {
	held := s.value.Load()
	return held != nil && *held == at && s.value.CompareAndSwap(held, nil)
}
