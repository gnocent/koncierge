# The address answers for another cluster
tags: issue:cluster_changed, cluster id, cluster changed, another cluster, same address, replaced cluster, kafka cluster id, 409 cluster_changed, wrong address, new cluster

cluster_changed (severe): the address of the cluster answers with another Kafka cluster id than the one Koncierge's history keeps since the first contact. The problem carries both ids (cluster_change: expected, received) and since when the other id answers. It stands in the place of collection_failed, with or without a first reading.

Causes: the address now points at another cluster (a new cluster built at the same name, a load balancer or DNS that moved, a test cluster in place of the production one), or the cluster was rebuilt from nothing.

What Koncierge does while it lasts:
- the history of the first cluster is suspended: no capture, no offsets, no series, no event, no purge is written, so that the history of one cluster never mixes with another's;
- every action that would write to the cluster is refused with 409 cluster_changed: preview, execution, approval of a request, and the commands of the moves and of the replays; withdrawing or refusing a request still works, it writes nothing to the cluster;
- what the screens show is the last reading of the first cluster, served stale, as for an unreachable cluster.

Two ways to end it:
1. The address is wrong: correct the bootstrap address in the YAML (the first cluster answers again, the problem ends by itself and the collection resumes, with a collection_gap for the interval; no point of the series is dated in it).
2. The new cluster is the one to watch: declare it in the YAML under another name (another id) so that it gets its own history, and leave or remove the first one.

Koncierge never replaces the id it keeps: the other cluster cannot be accepted under the same name.
