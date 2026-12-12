# Measures: rates, activity, history, dates
tags: rate, throughput, produced, read, msg/s, activity, messages since, history, trend, since when, growing, 5 minutes, time zone, dates

Rates: produced is the messages written into a topic per second, from its end offsets; read is what its groups commit per second, added up over the groups (a topic read by two groups at full speed reads twice its production).

Activity (tool activity): the messages produced into each topic, or read by each group, between two dates, from totals kept every 5 minutes for 15 days. The dates used are those of the measures (measured_from, measured_to), so a window is precise to 5 minutes. A group counts what it committed; a reset of its offsets does not cancel what it read before.

History (tool history): how one measure moved, on up to 24 points: lag and delay of a group, size and produced rate of a topic, disk and leaders of a broker. Use it for "since when" and "is it growing".

Dates: answers give RFC 3339 dates in the time zone of the person. A question such as "since 10:00 this morning" means today at 10:00 in that time zone; arguments also take a duration before now, such as -3h.
