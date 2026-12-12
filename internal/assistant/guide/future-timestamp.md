# Message dated in the future
tags: issue:future_timestamp, future timestamp, message dated ahead, purge held, message.timestamp.after.max.ms

future_timestamp (warn, one per cluster, objects are topics with the date from which the purge goes on): a message is dated beyond alerts.future_timestamp.ahead (1 hour by default); Kafka stops purging by age at the first segment it keeps, so that message holds its segment and the next ones until its date plus retention.ms. Only for a topic with cleanup.policy delete and retention.ms read, on the brokers; otherwise said on its page. Largest timestamps are read in the background, no message is read.
What to do: 1. Read the partitions and the date (topic_detail). 2. Set message.timestamp.after.max.ms (topic.config): it stops new ones only. 3. Purge the partition after that message (topic.purge, one partition at a time, the person decides). 4. Correct the producer clock.
