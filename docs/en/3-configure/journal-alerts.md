# Alerts on the events of the journal

This page answers: how do I get notified once when a fact happens, such as a topic deleted or an ACL changed?

A threshold says that a quantity lasts. Some facts have no beginning and no end. `alerts.events` declares rules that notify an event of the journal once, with the same types as the timeline.

```yaml
alerts:
  events:
    - name: topics-prod-deleted
      types: [topic_deleted]
      match: "^prod\\."
      severity: severe
    - name: rights-changes
      types: [acl_added, acl_removed, topic_config_changed, broker_config_changed]
      severity: warn
```

- `name` is shared with `alerts.rules`; a duplicate is refused.
- `types`: at least one type of the journal.
- `match`: regular expression searched in the object of the event (topic, group, broker, principal). Without it, every object.
- `clusters` limits the rule; `severity` is `info`, `warn` (default) or `severe`.
- A configuration error stops the start; `koncierge check` says which rule.

## How it notifies

- One notification, phase `event`: no tracked alert, no end, no `alerts.min_duration`, no model comment, and `alerts.exclude` does not apply.
- It goes to the global channels and to the teams that own a topic or group of the events.
- A burst is one notification: a window of 60 s opens at the first event, and one message goes out at the end with the count and the first three objects (400 topics created at once: one message). Expect 60 to 70 s of delay.
- A silence on the cluster or on the object, judged at the date of the event, takes it out for good.
- The text follows `assistant.language`, gives times in UTC, and says "outside Koncierge" or "by Koncierge" when the origin is known (the followed ACLs know it). In the mail, `teams` and `mattermost`, the types of event are named as on the screen.

## No catch-up, no duplicate

Each cluster has a cursor in the journal, kept in the database. At the first start it is set on the last event: a new rule wakes nothing from the past. Events that fell during a stop of Koncierge are notified at the restart, and never twice.

## Where you see it

- The journal marks each notified event (`notified`: the rule, the channel, the team); a batch partly notified says "3 of 400".
- The Rules section of the Alerts screen shows the rule with "would have rung N times" over the journal kept.
- The export carries an `alert.event` event (see [observability-export](observability-export.md)).

## Limits

The notification is not instantaneous. A change made while Koncierge is stopped has no event for ACLs. Rules are declared in the YAML tab of the `alerts` section only.

## See also

- [Alerts and thresholds](alerts-and-thresholds.md)
- [Security and approvals](security-and-approvals.md)
- [Reference: REST API](../reference/rest-api.md)
