# Alerts and thresholds

This page answers: how are problems notified, and how do I write a threshold of my own?

## Channels

Without a channel, problems show on the Alerts tab. With `alerts:` in the settings they go out by webhook or through an SMTP relay, at their start and at their end.

```yaml
alerts:
  min_duration: 2m
  webhook: {url: https://chat.example/hook, header_files: {Authorization: /run/secrets/chat-token}}
  mail: {addr: smtp.example:25, from: koncierge@example, to: [oncall@example], password_file: smtp.pw}
  notify:
    channels:
      - {channel: webhook, min_severity: severe, reminder: 15m}
      - {channel: "team:payments:webhook", type: mattermost, max_per_hour: 20}
```

- There is one alert per problem, never one per partition: losing a machine is one notification.
- An alert waits `min_duration` (2 min by default), and so does its end, so that a problem going on and off does not ring at each capture.
- An alert that grows rings again once one more object or a higher severity has lasted as long. Past 50 objects, only their number tells.
- Some kinds do not notify by default (`alerts.exclude`): `no_reader`, `disk_imbalance`, `collection_partial`, `leaders_not_preferred`, `members_unbalanced`, `leadership_away`, `eager_rebalances`, `group_late`, `group_member_lagging` (a member of a consumer-protocol group behind its epoch or holding what is no longer in its target for a minute).
- The state is in the database: a restart repeats nothing, and a target that is down is tried again for about a day.
- `type` of a webhook channel: `generic` (default), `teams`, `mattermost` or `template` (your own JSON body, 16 KiB at most). `max_per_hour` holds the surplus in one digest; severe alerts and approval requests always go through. `reminder` (5m to 24h) repeats the alerts nobody has taken.
- A reminder or a digest says when an alert is no longer measured. In the JSON of a generic webhook: `unmeasured` (objects no longer measured, absent when none), the number of objects of the alert (`total` in a reminder, `of` in a digest) and `unmeasured_since` (ms, the last measure, only when none is measured any more and the date is known). In the text: `, not measured since …`, `, no longer measured` or `, 1 of 3 no longer measured`; the mail, `teams` and `mattermost` say it in the language of the assistant.
- Two texts. The mail, `teams` and `mattermost` say the names of the screen ("Threshold crossed", "Consumer group"), in the language of the assistant, with dates such as "on 30/12 at 19:41 UTC" and numbers such as "6,088,528"; the title is `[To watch] cluster: Threshold crossed, retard-commandes (4 consumer groups)`, and `[Over]` replaces the severity at the end. The `generic` and `template` webhooks, the export and the journal keep the codes (`[warn] c: rule_crossed retard-commandes`). A mail filter set on "[warn]", on a code (`disk_saturation`), on "is over" or on the name of an object no longer matches: the subject gives the name of the problem on the screen and, past one object, only how many. Filter on "[For info]", "[To watch]", "[To handle]", "[Over]" ("[Pour info]", "[À surveiller]", "[À traiter]", "[Terminé]" in French), or on the sender; events and approval requests carry no severity.
- `min_duration`, `notify` and the rules apply when saved; the `webhook` and `mail` connections, `exclude` and `certificates` apply at the next restart.
- The webhook is authenticated by secret headers: `header_files` maps a header name to a file that holds its value (`Authorization: /run/secrets/chat-token` above), so no secret is written in the YAML; the SMTP password is read from a file too. Use an `https` URL: TLS protects the content. The body is not signed.
- A notification that fails is tried again for about a day, then given up after 30 tries; the abandon is written in the journal (`alert.failed`, with the number of tries). A mail the server accepted whose session end (QUIT) alone fails counts as sent and is never sent again; a 4xx answer of a webhook other than 408 and 429 is not retried. A channel that is down or slow does not hold the others back: each channel has its own page and its own round, 60 s at most. A stop of the server never counts as a failed try. Removing a channel, or renaming its team, gives up what was waiting for it: the journal says how many and which (`alert.dropped`). Nothing is given up when the channels in force are not those of the settings: at a start in repair mode, with `-settings-from-yaml`, or when the start itself fell back on an earlier version because the current one is no longer valid. Going back to a version from the screen is a change like any other: what waited for the channels it lacks is given up. What waited for a channel that is missing is kept until the next normal start.
- A webhook with headers follows no redirect. It refuses link-local and cloud metadata addresses (169.254.0.0/16, fe80::/10, fd00:ec2::254), even reached by a DNS name; behind an environment proxy, only an IP address written in the URL is checked. Private networks and loopback stay allowed.
- Mail is encrypted with STARTTLS when the relay offers it. `require_tls: true` refuses a relay that does not: nothing leaves, and the failure is final. By default (`false`) an internal relay without STARTTLS gets the mail in clear: the start warns that it may happen, and `koncierge check` tells whether the relay offers STARTTLS; with a `username` it is always refused, except on the machine of Koncierge. `ca_file` adds the authority of a private relay to those of the system.

## Writes

Three shipped rules, on brokers: `slow_writes` (a write over 20 ms **and** three times the broker's habit, for 5 minutes; the
habit needs 7 days of measures), `writes_throttled` (a wait imposed by a quota over 100 ms for 5 minutes) and
`network_threads_saturated` (network threads idle under 20 %). They point to a correlation, not a cause. The path is in
[Slow writes](../4-use/physical/slow-writes.md).

## Linked alerts

When a rack, a machine or a broker goes down, the alerts that follow (lag, silence, rebalance) are listed under the one that came first, when all their objects have a replica on the lost broker and they open within 30 minutes of it. The link is a coincidence in time and place, never a cause: the text says "coincides with". A channel that received the start of the root does not receive the start of the linked ones. In doubt, an alert is sent.

## Diagnosis and comment

Every confirmed alert carries a diagnosis made without any model: the probable cause in a sentence, the figures behind it and the links of the screens that show them. It is on the Alerts tab, in the webhook (`diagnosis`), in the mail and in the export. If the optional assistant has a model, a short comment follows as a second notification (`phase: comment`); `assistant.alert_comments` caps them per hour (20 by default, 0 for none). Only the topology, names and figures go to the model, never message contents.

## Delay

At the default settings a lost broker is notified about `min_duration` + 50 s after it stops (30 s of topology capture, 30 s of alert pass at worst). A silent topic is notified about `silence` + `min_duration` + 30 s after its last write.

## Thresholds of your own

`alerts.rules` lists thresholds on the metrics Koncierge reads. It is in the YAML tab of the `alerts` section, and applies when saved, with no restart. A rule that holds for its duration is a `rule_crossed` problem, one per rule, with its objects; it takes the usual way (webhook, mail, teams, export).

```yaml
alerts:
  rules:
    - name: network-threads-busy   # unique: lowercase letters, digits, dashes
      metric: broker.network_idle  # <scope>.<metric>
      op: "<"                      # <, <=, > or >= (quote it)
      value: 0.3                   # in the unit of the metric
      for: 5m                      # how long it must hold, and not hold to end
      severity: warn               # info, warn (default) or severe
      brokers: [1, 2]              # optional: only these brokers
```

- Optional keys: `clusters`, `brokers` (broker and host metrics only), `match` (hosts, groups, topics).
- The duration counts both ways. It is the only wait: `min_duration` does not apply.
- What is not measured is not a crossing: a value older than 5 minutes is absent, and an absent value never brings an object in.
- A wrong rule stops the start; `koncierge check` names it (`alerts.rules "<name>"`). Silencing the name of the rule silences it.

The metrics you can use, and the `and`, `vs` and replay options, are in [thresholds-catalogue](thresholds-catalogue.md).

## See also

- [Thresholds catalogue](thresholds-catalogue.md)
- [Alerts on journal events](journal-alerts.md)
- [Certificates](certificates.md)
