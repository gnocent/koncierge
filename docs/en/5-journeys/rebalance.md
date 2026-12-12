# A rebalance of replicas

Who and when: brokers are unevenly loaded, or a broker was added or must be emptied.

1. Open [Gaps](../4-use/physical/gaps.md): where the load differs.
2. Open [Reassignments](../4-use/physical/reassignments.md): choose the scope and read the preview and its warnings.
3. Declare the work in [Operations](../4-use/operations/operations.md) so Koncierge follows it and writes the report.
4. If the cluster asks for it, the request waits in [Approvals](../4-use/operations/approvals.md).
5. After the move, open the report in the Operations History, and elect the preferred leaders.

## See also

- [Disk filling](disk-filling.md)
- [Broker down](broker-down.md)
- [Security and approvals](../3-configure/security-and-approvals.md)
