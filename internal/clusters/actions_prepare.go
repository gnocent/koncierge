package clusters

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"koncierge/internal/api"
	"koncierge/internal/config"
	"koncierge/internal/source"
)

// readsTopology says that the plan of an action weighs the topology of the cluster.
// Those of the accounts, the quotas, the registry and Connect read what they change
// where it is: with the brokers not answering, the registry and Connect still can be
// changed, and the others say what they could not read.
func readsTopology(kind string) bool {
	switch kind {
	case actSCRAMUpsert, actSCRAMDelete, actQuotaSet, actQuotaDelete, actSchemaCompat, actSchemaRegister, actSchemaDelete,
		actConnectorPause, actConnectorResume, actConnectorRestart, actTaskRestart, actConnectorStop, actConnectorOffsets, actConnectorBulk,
		actConnectorCreate, actConnectorConfig, actConnectorDelete, actConnectorLog:
		return false
	}
	return true
}

// checkFields refuses the fields that the kind of an action does not read, and "parts": [] and
// "only": [] of a move (which name nothing, and must not become everything). It is the one place
// that weighs them for every kind, so that no kind ignores a field that narrows or limits what it does: a purge or an election
// reading parts as absent would act on the whole topic or cluster, a move given a ceiling would
// run without it.
func checkFields(b actionBody) error {
	if b.Draft && b.Kind != actProduce {
		return api.BadRequest("draft applies to message.produce, not to " + b.Kind)
	}
	if b.Parts != nil {
		if b.Kind != actMove && b.Kind != actUndo && b.Kind != actOffsetsReset && b.Kind != actOffsetsSkip {
			return api.BadRequest("parts applies to a move of copies, to the undo of a job and to the reset and the jump of a group, not to " + b.Kind)
		}
		if len(b.Parts) == 0 {
			return api.BadRequest("parts is empty: name the partitions to take, or leave parts out")
		}
		if (b.Kind == actOffsetsReset || b.Kind == actOffsetsSkip) && (b.Topic != "" || len(b.Topics) > 0 || b.Only != nil) {
			return api.BadRequest("parts replaces topic, topics and only: send one or the others")
		}
	}
	if b.Kind == actTopicPurge && (b.Positions != nil || b.Group != "") && b.To != purgeToPositions {
		return api.BadRequest("positions and group apply to a purge up to the positions of a group (to: positions)")
	}
	if b.Positions != nil {
		if b.Kind != actOffsetsReset && b.Kind != actOffsetsSkip && b.Kind != actTopicPurge {
			return api.BadRequest("positions applies to the reset and the jump of a group and to a purge up to the positions of a group, not to " + b.Kind)
		}
		if len(b.Positions) == 0 {
			return api.BadRequest("positions is empty: name the positions to write, or leave positions out")
		}
	}
	if err := checkCopy(b); err != nil {
		return err
	}
	if err := checkReassigned(b); err != nil {
		return err
	}
	if err := checkUnthrottle(b); err != nil {
		return err
	}
	if err := checkFresh(b); err != nil {
		return err
	}
	if (b.Member != "" || b.Instance != "") && b.Kind != actGroupRemoveMember {
		return api.BadRequest("member and instance apply to group.remove_member, not to " + b.Kind)
	}
	if b.Kind == actGroupDelete || b.Kind == actGroupRemoveMember {
		if b.Topic != "" || len(b.Topics) > 0 || len(b.Groups) > 0 || b.Only != nil || b.To != "" || b.Source != "" || b.Force || b.Erase {
			return api.BadRequest(b.Kind + " takes a group (and, to remove a member, its member and instance), nothing else")
		}
	}
	if b.Streams && b.Kind != actOffsetsReset && b.Kind != actOffsetsSkip {
		return api.BadRequest("streams applies to the reset and the jump of a group, not to " + b.Kind)
	}
	if b.Kind == actMove && b.Only != nil && len(b.Only) == 0 {
		return api.BadRequest("only is empty: leave it out for the whole topic")
	}
	if err := checkProduced(b); err != nil {
		return err
	}
	if b.TargetCluster != "" && b.Kind != actTopicReplay {
		return api.BadRequest("target_cluster applies to topic.replay, not to " + b.Kind)
	}
	if (b.ResetOffsets || b.SourceOffsets != nil) && b.Kind != actConnectorOffsets {
		return api.BadRequest("reset_offsets and source_offsets apply to connector.offsets, not to " + b.Kind)
	}
	if (b.Logger != "" || b.LogLevel != "" || b.Minutes != 0) && b.Kind != actConnectorLog {
		return api.BadRequest("logger, log_level and minutes apply to connector.log, not to " + b.Kind)
	}
	if (b.Op != "" || b.Connectors != nil) && b.Kind != actConnectorBulk {
		return api.BadRequest("op and connectors apply to connector.bulk, not to " + b.Kind)
	}
	if b.Settings != nil && b.Kind != actConnectorCreate && b.Kind != actConnectorConfig {
		return api.BadRequest("settings applies to connector.create and connector.config, not to " + b.Kind)
	}
	if b.Plugin != "" && b.Kind != actConnectorCreate {
		return api.BadRequest("plugin applies to connector.create, not to " + b.Kind)
	}
	if b.Kind != actRebalance && b.Kind != actDrain {
		if b.CapCPU != 0 {
			return api.BadRequest("cap_cpu applies to a rebalance and to a drain, not to " + b.Kind)
		}
		if b.CapNet != 0 {
			return api.BadRequest("cap_net applies to a rebalance and to a drain, not to " + b.Kind)
		}
	}
	if err := checkScope(b); err != nil {
		return err
	}
	if err := checkAway(b); err != nil {
		return err
	}
	return checkProducedSchemas(b)
}

// checkAway weighs the two fields of the demotion of the leaders. Away takes a placement.leaders of brokers named, and
// nothing that narrows it to topics or reorders it by a balance: a demotion is of whole brokers. ReadyOnly is of an
// undo. ReadyOnly is refused at the plan for an undo that is not of a demotion.
func checkAway(b actionBody) error {
	if b.ReadyOnly && b.Kind != actUndo {
		return api.BadRequest("ready_only applies to a placement.undo, not to " + b.Kind)
	}
	if b.Away != nil {
		if b.Kind != actLeaders {
			return api.BadRequest("away applies to a placement.leaders, not to " + b.Kind)
		}
		if len(b.Away) == 0 {
			return api.BadRequest("away is empty: name the brokers to take the leaders from, or leave away out")
		}
		if b.Topic != "" || len(b.Topics) > 0 || b.Balance || b.Parts != nil || b.Only != nil {
			return api.BadRequest("away takes the leaders of whole brokers: it is refused with topic, topics, balance, parts and only")
		}
		// What would be ignored is refused: a request is run as asked or not at all.
		if b.Partition != nil || b.Broker != nil || len(b.From) > 0 || len(b.Brokers) > 0 || len(b.Avoid) > 0 {
			return api.BadRequest("away is refused with partition, broker, from, brokers and avoid: they would be ignored")
		}
		seen := map[int32]bool{}
		for _, id := range b.Away {
			if seen[id] {
				return api.BadRequest("a broker is named once in away")
			}
			seen[id] = true
		}
	}
	return nil
}

// prepare computes a plan on a fresh reading of the cluster: the last reading
// may be 30 s old, which is too old to touch anything.
func (h *handlers) prepare(ctx context.Context, c *Cluster, b actionBody) (*prepared, error) {
	if err := checkFields(b); err != nil {
		return nil, err
	}
	if b.Kind == actTopicReplay {
		// A replay onto the cluster of its source is one on the same cluster, whatever the way it is said.
		if b.TargetCluster == c.Cfg.ID {
			b.TargetCluster, b.to = "", nil
		}
		if b.TargetCluster != "" && (b.to == nil || b.to.Cfg.ID != b.TargetCluster) {
			return nil, api.NotFound("unknown cluster")
		}
	}
	// The state the collector holds, for the cluster and for the one a replay writes to.
	for _, x := range []*Cluster{c, b.to} {
		if x == nil {
			continue
		}
		if err := x.unconfirmed(); err != nil {
			return nil, err
		}
		if err := x.changedNow(); err != nil {
			return nil, err
		}
	}
	// An action that computes on the whole cluster is refused while the reading lags behind the other brokers
	// (reading_incomplete): by what the collector says, before anything is read, then by the fresh reading below.
	whole := computesOnTheWholeCluster(b)
	if whole {
		if err := c.incompleteNow(); err != nil {
			return nil, err
		}
	}
	var topo *source.Topology
	var err error
	if b.Kind == actCancel {
		b.readFrom = c.clk.Now().UnixMilli()
	}
	switch {
	case b.Draft:
		if topo = c.coll.Latest().Topology; topo == nil {
			return nil, api.Error(http.StatusServiceUnavailable, "no_reading", "no reading of this cluster yet")
		}
	case readsTopology(b.Kind):
		if topo, err = c.src.Topology(ctx); err != nil {
			return nil, api.Error(http.StatusBadGateway, "cluster_unreachable", err.Error())
		}
		// What is read now is compared with the id the history keeps, as the next cycle of the collector will.
		if err := c.changedBy(ctx, topo); err != nil {
			return nil, err
		}
		if whole {
			if err := c.incompleteBy(ctx, topo); err != nil {
				return nil, err
			}
		}
	}
	var p *prepared
	switch b.Kind {
	case actTopicCreate:
		p, err = planCreate(c, topo, b)
	case actTopicConfig:
		p, err = planConfig(ctx, c, topo, b)
	case actTopicPartitions:
		p, err = planPartitions(c, topo, b)
	case actTopicDelete:
		p, err = planDelete(c, topo, b)
	case actTopicPurge:
		p, err = planPurge(ctx, c, topo, b)
	case actTopicCopy:
		p, err = planCopy(ctx, c, topo, b)
	case actTopicReplay:
		// What the one who acts does not read in the clear, the filters do not read either.
		var mv *maskView
		if !b.unmasked {
			mv = maskViewOf(h.reg.maskerNow().For(b.Topic))
		}
		p, err = planReplay(ctx, c, topo, b, mv, h.reg.maskerNow().For(b.Target))
	case actProduce:
		p, err = planProduce(ctx, c, topo, b, !h.reg.maskerNow().For(b.Topic).Empty())
	case actOffsetsReset, actOffsetsAlign, actOffsetsDelete, actOffsetsClean, actOffsetsRestore, actOffsetsTransfer, actOffsetsSkip:
		p, err = h.planOffsets(ctx, c, topo, b)
	case actGroupDelete:
		p, err = h.planGroupDelete(ctx, c, topo, b)
	case actGroupRemoveMember:
		p, err = h.planGroupRemoveMember(ctx, c, topo, b)
	case actMove, actDrain, actReplication, actRebalance, actUndo, actRetry:
		p, err = planMoves(ctx, c, topo, b)
	case actCancel:
		p, err = planCancel(ctx, c, topo, b)
	case actUnthrottle:
		p, err = planUnthrottle(ctx, c, topo, b)
	case actLeaders:
		p, err = planLeaders(ctx, c, topo, b)
	case actACLCreate, actACLDelete:
		p, err = planACLs(ctx, c, topo, b)
	case actSCRAMUpsert, actSCRAMDelete:
		p, err = planSCRAM(ctx, c, b)
	case actQuotaSet, actQuotaDelete:
		p, err = planQuota(ctx, c, b)
	case actSchemaCompat:
		p, err = planSchemaCompat(ctx, c, b)
	case actSchemaRegister:
		p, err = planSchemaRegister(ctx, c, b)
	case actSchemaDelete:
		p, err = planSchemaDelete(ctx, c, b)
	case actConnectorPause, actConnectorResume, actConnectorRestart, actTaskRestart, actConnectorStop:
		p, err = planConnect(ctx, c, b)
	case actConnectorOffsets:
		p, err = planConnectorOffsets(ctx, c, b)
	case actConnectorBulk:
		p, err = planConnectorBulk(ctx, c, b)
	case actConnectorLog:
		p, err = h.planConnectorLog(ctx, c, b)
	case actConnectorCreate:
		p, err = planConnectorCreate(ctx, c, b)
	case actConnectorConfig:
		p, err = planConnectorConfig(ctx, c, b)
	case actConnectorDelete:
		p, err = planConnectorDelete(ctx, c, b)
	default:
		return nil, api.BadRequest("unknown action: " + b.Kind)
	}
	if err != nil {
		return nil, err
	}
	p.plan.Kind = b.Kind
	if strings.HasPrefix(b.Kind, "connector.") || b.Kind == actTaskRestart {
		// A cluster Connect that a repository drives may take back what a gesture changes at its next synchronisation.
		if cc := c.connectNamed(b.Connect); cc != nil && cc.cfg.Managed == config.ManagedRepository {
			p.plan.Warnings = append(p.plan.Warnings, note{Code: "managed_elsewhere"})
		}
	}
	// A plan holds for what was asked, and the password is not part of it: the
	// plan is shown before it is typed, and its fingerprint must not carry it.
	b.Password, b.NoTry = "", false
	p.request = b
	if p.copySeen != "" && b.Copy != nil {
		kept := *b.Copy
		kept.Seen = p.copySeen
		p.request.Copy = &kept
	}
	c.validateWrite(ctx, p, b)
	if p.plan.Blockers == nil {
		p.plan.Blockers = []note{}
	}
	if p.plan.Warnings == nil {
		p.plan.Warnings = []note{}
	}
	if b.Kind == actProduce {
		if p.fpKey, err = h.produceKey(ctx, c.Cfg.ID, b.fpPerson); err != nil {
			return nil, err
		}
	}
	p.plan.Fingerprint = fingerprint(p)
	// A reset of a group of thousands of topics changes a hundred thousand
	// partitions: the preview shows the first ones, the journal keeps them all.
	p.changes = p.plan.Changes
	if len(p.plan.Changes) > shownChanges {
		p.plan.Changes, p.plan.ChangesTotal = p.plan.Changes[:shownChanges], len(p.changes)
	}
	if p.keep != nil {
		p.keep(p.plan.Fingerprint)
	}
	return p, nil
}

func existing(topo *source.Topology, name string) (*source.Topic, error) {
	if tp := topo.Topic(name); tp != nil {
		return tp, nil
	}
	return nil, api.NotFound("unknown topic")
}

// guard notes a value beyond a guardrail of the cluster: a warning, or a
// blocker when the cluster declares its guardrails strict. The detail is the
// bound.
func guard(c *Cluster, p *prepared, code, bound string) {
	n := note{Code: code, Detail: bound}
	if c.Cfg.Actions.Guardrails.Strict {
		p.plan.Blockers = append(p.plan.Blockers, n)
	} else {
		p.plan.Warnings = append(p.plan.Warnings, n)
	}
}

// guardSize checks a count of partitions and a factor against the guardrails;
// zero is not checked.
func guardSize(c *Cluster, p *prepared, partitions int32, replication int16) {
	g := c.Cfg.Actions.Guardrails
	if int(partitions) > g.MaxPartitions {
		guard(c, p, "guard_partitions", strconv.Itoa(g.MaxPartitions))
	}
	if int(replication) > g.MaxReplication {
		guard(c, p, "guard_replication", strconv.Itoa(g.MaxReplication))
	}
}
