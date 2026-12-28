# A rebalance of replicas

Who and when: brokers are unevenly loaded, or a broker was added or must be emptied.

1. Open [Gaps](../4-use/physical/gaps.md): where the load differs.
2. Open [Reassignments](../4-use/physical/reassignments.md), **Rebalance…**: choose the criteria and read the preview and its
   warnings.
3. If the cluster asks for it, the request waits in [Approvals](../4-use/operations/approvals.md).
4. Follow the job in Reassignments; it also shows in the **History** of
   [Operations](../4-use/operations/operations.md).
5. Once done, open its assessment, then **Elect leaders…**.

## On the lab

The [Docker lab](../2-install/lab.md) replays this on real brokers. `bash lab/scenario.sh unbalance` creates a topic whose 48 partitions all sit on brokers 1 and 2: preview a rebalance of the cluster, launch it and watch broker 3 take its share. `unbalance-reset` deletes the topic.

## See also

- [Disk filling](disk-filling.md)
- [Broker down](broker-down.md)
- [Security and approvals](../3-configure/security-and-approvals.md)
