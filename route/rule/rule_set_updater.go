package rule

import (
	"context"

	"github.com/sagernet/sing-box/adapter"
)

type RuleSetUpdater struct {
	ctx      context.Context
	cancel   context.CancelFunc
	ruleSets []*RemoteRuleSet
	// requests are updates asked for now, each with where to answer
	requests chan chan RuleSetUpdateSummary
	// networkReset: sing-box is on another network (ResetNetwork)
	networkReset chan struct{}
	// times: set before Start
	times ruleSetTimes
}

func NewRuleSetUpdater(ctx context.Context, ruleSets []adapter.RuleSet) *RuleSetUpdater {
	var remoteRuleSets []*RemoteRuleSet
	for _, ruleSet := range ruleSets {
		remoteRuleSet, isRemote := ruleSet.(*RemoteRuleSet)
		if isRemote {
			remoteRuleSets = append(remoteRuleSets, remoteRuleSet)
		}
	}
	if len(remoteRuleSets) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	return &RuleSetUpdater{
		ctx:          ctx,
		cancel:       cancel,
		ruleSets:     remoteRuleSets,
		requests:     make(chan chan RuleSetUpdateSummary),
		networkReset: make(chan struct{}, 1),
		times:        defaultRuleSetTimes(),
	}
}

func (u *RuleSetUpdater) Start() {
	go u.loopUpdate()
}

func (u *RuleSetUpdater) Close() error {
	u.cancel()
	return nil
}
