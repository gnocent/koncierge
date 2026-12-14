# A disk is filling

Who and when: a disk alert, or a projection that reaches full within days.

1. Open [Racks and brokers](../4-use/physical/overview.md): the broker and its disks.
2. Open [Gaps](../4-use/physical/gaps.md): is this broker heavier than the others?
3. Open [Topics](../4-use/data/topics.md): which topics weigh most and grow fastest.
4. Choose: move replicas in [Reassignments](../4-use/physical/reassignments.md), or reduce retention from the topic
   page; both go through a preview.
5. Read the disk again after the move.

## On the lab

The [Docker lab](../2-install/lab.md) replays this on real brokers. `bash lab/scenario.sh disk-fills` fills the disk of broker 3 to about 90%: the problem `disk_full` rises within a minute. `disk-frees` gives the space back.

## See also

- [Capacity](capacity.md)
- [Full disk](../2-install/full-disk.md)
- [Rebalance](rebalance.md)
