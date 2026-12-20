# Configuration checks, morning check
tags: config_checks, morning_check, misconfigured, configuration, family_outlier, broker_config_differs, listeners_differ, unclean_election, min_isr_one, auto_create, retention, morning

config_checks lists the configurations found abnormal on a cluster, from the last capture (nothing is read from the cluster, nothing is written, no alert is raised). morning_check says in one reading what is wrong on one cluster or on all those the caller may see: state, problems and alerts going on as the home screen has them, plus how many configuration findings there are by severity.

- broker_config_differs (warn): a setting of a broker differs from the majority of its peers; the throttle rates and process.roles are left out. Often a broker restarted with an old file, or edited by hand. Align it on its peers, or on the value wanted for all.
- listeners_differ (warn): the listener names of some brokers are not the majority's.
- unclean_election (severe): unclean.leader.election.enable=true in force, on the brokers (the value most of them hold) or set on a topic. A replica out of sync may become leader and acknowledged messages are lost.
- min_isr_one (warn): min.insync.replicas=1 with 3 replicas or more: acks=all then protects nothing. When it is the default of the cluster, one finding says how many topics it covers.
- auto_create (info): auto.create.topics.enable=true: a typo in a client name creates a topic.
- family_outlier (warn): in a family of 5 topics or more, one setting (retention, cleanup.policy, replication factor, min.insync.replicas) differs from the value that at least 80 % of the family share. Internal and Kafka Streams topics, topics being reassigned (for the factor) and the retention of a compacted topic are not judged. Check whether the odd topics were meant to differ before changing them.

`skipped` lists the checks that could not be judged and why: configuration not read (config_unread), no broker read, or no majority. A skipped check is unknown, not clean: say so, never "nothing found".
