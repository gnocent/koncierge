package main

import (
	"context"

	"koncierge/internal/alerts"
	"koncierge/internal/api"
	"koncierge/internal/auth"
	"koncierge/internal/clusters"
	"koncierge/internal/config"
	"koncierge/internal/masking"
)

// hotApplier puts a saved version of the settings in force in the running server, for the sections that
// can be changed without a restart (see internal/api/settings_hot.go): the teams, the masking, the
// thresholds of the alerts and their rules (the shipped thresholds among them, set in alerts.shipped). The other sections, and the other keys of alerts, are not touched here:
// they are read at the next start.
//
// What there is to build is built by the configuration (the analysis ran before this); what remains is
// to replace values that their readers read under a lock or as atomic values, which cannot fail. A
// failure can only come before: the files of the secrets that the configuration reads.
func hotApplier(reg *clusters.Registry, engine *alerts.Engine, svc *auth.Service) api.HotPrepare {
	return func(next *config.Config, change api.HotChange) (func(), error) {
		// What can fail is built before anything is replaced: the rules are compiled and their sets
		// made here, and only swapped below.
		var swapRules func()
		if change.Rules || change.Shipped {
			var err error
			if swapRules, err = reg.PrepareRules(next.Alerts.RuleSpecs()); err != nil {
				return nil, err
			}
		}
		return func() {
			if change.Teams {
				reg.SetTeams(next.Teams)
				engine.SetTeams(next.Teams)
			}
			if change.Masking {
				// The exemption first: what a reading opened after the change of the rules finds is whole.
				svc.SetMasking(next.Masking)
				if change.ExemptGroups {
					svc.RecheckAll()
				}
				// The rules last: it ends the live tails and the exports that were opened under the old ones.
				reg.SetMasking(next.Masking.Rules, masking.HashKey([]byte(next.Masking.HashKey)))
			}
			if change.Thresholds {
				reg.SetSaturation(next.Alerts.Saturation())
				reg.SetDiskTarget(next.Alerts)
				reg.SetAbandoned(next.Alerts.Abandoned())
				reg.SetProducerSilent(next.Alerts.ProducerSilent)
				reg.SetPartitioning(next.Alerts.Partitioning)
				reg.SetFutureAhead(next.Alerts.FutureTimestamp.Ahead())
				engine.SetMinDuration(next.Alerts.MinDuration)
				engine.SetNotify(next.Alerts.Notify)
			}
			if change.Shipped {
				engine.SetShipped(next.Alerts.Shipped)
			}
			if change.Procedures {
				reg.SetProcedures(next.Alerts.Procedures)
			}
			if swapRules != nil {
				swapRules()
			}
			if change.Events {
				reg.SwapEventRules(next.Alerts.Events)
			}
			if change.Rules || change.Shipped {
				// After the swaps: what is no longer followed goes without a message (a pass of the alerts
				// that comes first does the same for what it sees).
				reg.RetireCutAlerts(context.Background())
			}
		}, nil
	}
}
