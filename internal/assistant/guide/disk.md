# Disks: nearly full, filling up, unbalanced
tags: issue:disk_full, issue:disk_imbalance, issue:disk_saturation, issue:log_dir_offline, disk, storage, full, space, retention, size, imbalance, log dirs

disk_full: a broker's disk has reached the objective of filling of its cluster (warn; 85% unless the cluster has another, chosen in the settings, Alerts; cluster_status says it as disk_target_percent), or 95% (severe). A full disk stops the broker: its partitions lose a replica, possibly their leader.
disk_saturation: the trend says the disk will be full soon. Koncierge draws the line of least squares through the readings of the broker's fullest log directory over the last 7 days (or what retention.aggregates keeps), at least 24 hours of them, and follows it up to 100%. When that is fewer days away than alerts.saturation_days (7 by default; 0 turns the projection off), the problem is raised: warn, severe under 2 days. The objects are brokers, with the hours left. A steady or falling disk, or one that takes more than a year, has no date, and under 24 hours of readings nothing is projected. The page of a broker says "full in N days" next to the curve. It is a straight line: a purge or a retention change that is coming is not in it, and a recent burst weighs on it.
log_dir_offline: a broker reports one of its log directories as failed (a disk or a mount it gave up, a storage error): the broker stays up and answers, the replicas on that directory are offline, and the disks may be far from full. Severe, one problem for each broker; the subject is the broker, the objects are the failed directories. The sizes of those replicas stay at their last known value until the directory returns, so a topic does not seem to shrink; a topic with a replica of unknown size (Koncierge restarted during the failure) has no size. The journal has log_dir_offline and log_dir_online with the dates; the page of a broker marks the directory (log_dirs[].offline in broker_detail). Look at the disk, the mount and the system log of the machine; repair or replace it, and restart the broker if it does not take the directory back. Koncierge writes nothing on the cluster for this.
disk_imbalance: more than 20 points between the fullest disk and the emptiest one: the load is badly spread.

Remedies for a full disk, quickest first:
1. Find what fills it: broker_detail (topics held most), list_topics sorted by size.
2. Shorten the retention of the largest topics that allow it (topic.config retention.ms or retention.bytes): space comes back at the next segment deletion.
3. Delete topics no longer needed (topic.delete), after checking nobody reads them.
4. Move replicas to emptier brokers (placement.move, or placement.rebalance with the disk criterion first), throttled.
5. Add brokers or disks, then rebalance.

For an imbalance: placement.rebalance evens the disks out, rack by rack. Every move copies data: count its duration at the throttle chosen.

Read in Koncierge: list_brokers (disk_used_pct, free), history broker_disk (the trend), the half-dial of the disk on each card of the map.
