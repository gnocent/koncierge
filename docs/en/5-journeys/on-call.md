# On-call

Who and when: the person paged at night, who needs the cause and the first move in minutes.

1. Open [Alerts](../4-use/operations/alerts.md): read the most severe card, its diagnosis and "What to do?".
2. If a broker, host or rack is lost, linked alerts sit under it: handle the root first.
3. Open [Events](../4-use/operations/events.md) on the hour before the alert to see what changed.
4. Open the object from the diagnosis link: [Racks and brokers](../4-use/physical/overview.md) or
   [Consumer groups](../4-use/consumption/groups.md).
5. Take the alert with a word, so the next person knows.

## See also

- [Broker down](broker-down.md)
- [Group falls behind](group-falls-behind.md)
- [Time travel](../4-use/time-travel.md)
