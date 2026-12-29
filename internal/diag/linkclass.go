package diag

// LinkClass says how a kind of problem takes part in the grouping of the alerts under a root problem: a root, a kind
// that coincides with it and is held back, a kind that coincides with it and is never held back, or a kind that is not
// linked. Nothing that is not proved holds an alert back: a kind that is in no class is not linked.
type LinkClass int

const (
	// LinkNever is not linked to a root: its alert is always sent (disks, certificates, exposures, collection, and the
	// kinds that a root explains away or cannot coincide with).
	LinkNever LinkClass = iota
	// LinkRoot is a root: the others may coincide with it. Never linked to another root.
	LinkRoot
	// LinkHeld is linked to a root and its first message is held back for the channels that the root reached.
	LinkHeld
	// LinkMarked is linked to a root, marked as such, but sent as it is today (a loss of data in sight, a lag that is no
	// longer read, messages rejected).
	LinkMarked
)

// linkClasses is the class of every kind of the catalogue (remedy.Kinds), tested against it: a kind in no class fails
// the test.
var linkClasses = map[string]LinkClass{
	KindRackLost: LinkRoot, KindMachineLost: LinkRoot, KindBrokerLost: LinkRoot, KindBrokerFenced: LinkRoot,

	KindAgentSilent: LinkHeld, KindHostAgentSilent: LinkHeld, KindGroupStuck: LinkHeld, KindGrowingLag: LinkHeld,
	KindGroupLate:      LinkHeld,
	KindStoppedWithLag: LinkHeld, KindRebalancing: LinkHeld, KindGroupEmptied: LinkHeld, KindGroupNoPosition: LinkHeld,
	KindProducerSilent: LinkHeld, KindConnectorFailed: LinkHeld, KindRuleCrossed: LinkHeld,

	KindRetentionRisk: LinkMarked, KindGroupCoordinatorLost: LinkMarked, KindConnectorDLQ: LinkMarked,

	// Impossible links (decision 4): the partitions of a root are explained, a lost broker is skipped, and so on.
	KindOutOfISR: LinkNever, KindOffline: LinkNever, KindUnderMinISR: LinkNever, KindBrokerMute: LinkNever,
	KindLogDirOffline: LinkNever, KindLeadersNotPreferred: LinkNever, KindLeadershipAway: LinkNever, KindControllerLost: LinkNever,
	KindThreadsSaturated: LinkNever, KindNetworkThreadsSaturated: LinkNever, KindConnectUnreachable: LinkNever,
	// Never linked.
	KindMembersUnbalanced: LinkNever, KindMemberLagging: LinkNever, KindEagerRebalances: LinkNever, KindControllersActive: LinkNever, KindDiskFull: LinkNever, KindDiskImbalance: LinkNever,
	KindDiskSaturation: LinkNever, KindHostDiskFull: LinkNever, KindHostDiskSaturation: LinkNever, KindCertExpiring: LinkNever, KindBrokersVersionsMixed: LinkNever,
	KindExposedBroker: LinkNever, KindExposedMachine: LinkNever, KindExposedRack: LinkNever, KindMovePaused: LinkNever,
	KindReplayPaused: LinkNever, KindCollectionFailed: LinkNever, KindCollectionPartial: LinkNever, KindStorageFailed: LinkNever,
	KindRegistryUnreachable: LinkNever, KindReassignment: LinkNever, KindNoReader: LinkNever, KindClusterChanged: LinkNever,
	KindReadingIncomplete: LinkNever, KindQuorumUnreadable: LinkNever, KindMetadataLogUnreadable: LinkNever,
	KindFutureTimestamp: LinkNever, KindConnectWorkerUnusable: LinkNever, KindConnectTasksUnassigned: LinkNever,
	KindStreamsSingleCopy: LinkNever, KindStreamsNotCompacted: LinkNever, KindStreamsNotPurged: LinkNever,
}

// ClassOf gives the class of a kind; LinkNever for a kind that is in no class.
func ClassOf(kind string) LinkClass { return linkClasses[kind] }

// HasLinkClass says whether a kind is written in the table.
func HasLinkClass(kind string) bool { _, ok := linkClasses[kind]; return ok }
