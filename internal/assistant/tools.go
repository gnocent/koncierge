package assistant

import (
	"math"
	"slices"
)

// chartHint ends the description of the tools that deposit a chart: only the panel gives a chart_id.
const chartHint = " When the answer has a chart_id (the panel of Koncierge only), write [[graphique:<chart_id>]] alone on a line of your answer to show it: the values drawn are the ones read, never write them yourself."

// readTools are the tools that read: the state, the lists, the details, the
// activity, the history and the events. Each file tools_<subject>.go holds the
// tools of its subject and what only they use; the order here is the order of
// the catalogue.
func readTools() []*Tool {
	return slices.Concat(fleetTools(), brokerTools(), topicTools(), groupTools(), lagGridTools(), messageTools(), historyTools(), auditTools(), alertTools(), miscTools(), platformTools(), flowTools(), operationTools(), chronicleTools(), topologyTools(), exchangeTools(), streamsTools(), remedyTools(), versionTools(), checkTools(), clusterTools(), composeTools(), approvalTools(), replaysTools(), cleanupTools(), changesTools())
}

func round(f float64) float64 { return math.Round(f*10) / 10 }
