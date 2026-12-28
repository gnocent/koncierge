# Teams and catalogue

This page answers: how do I say who owns a topic or a group, and describe topics?

## Teams

Teams are declared under `teams:` in the settings (applied hot). Each pattern is a regular expression found anywhere in the name; anchor it (`^orders-` for a prefix, `^orders$` for one name). A principal is matched as Kafka writes it (`User:alice`).

```yaml
teams:
  - name: payments
    topics: ["^payments\\.", "^billing$"]
    groups: ["^payments-"]
    principals: ["^User:payments-"]
    webhook: {url: https://chat.example/hooks/payments}
    mail: {to: [payments-oncall@example]}
```

- The first team that matches owns the object; what no team claims is without team.
- The team is shown on topics, groups and the principals of the Security screen, filters their lists (`?team=`), and the Teams tab of the organization gathers them. On that tab, a super administrator can **give a team** to a topic or a consumer group: the rule proposed is added to the configuration.
- An alert that touches a topic or group of a team also goes to its webhook and mail, on top of the global channels. The mail uses the relay of `alerts.mail`.
- Teams give no right: they say who owns, nothing more.
- `koncierge check` warns of a pattern that also matches beyond the start of a name (`orders` catches `preorders`).

## Filters of the lists

Lists filter on the server before the page is cut, so the total, the pages and the export are those of the filtered list. A wrong value is a 400.

- Topics: `health` (`ok`, `under_replicated`, `under_min_isr`, `offline`), `min_bytes`, `min_lag`, `min_partitions`, `q`, `family`, `team`, `tag`, `internal`.
- Groups: `state`, `health` (`ok`, `warn`, `bad`), `min_lag`, `q`, `family`, `team`, `topic`.
- Families: `health`, `min_lag`, `min_bytes`, `q`.
- Security: `team` on ACLs, accounts and quotas (`-` for no team), `mechanism` and `no_acl=1` on accounts.

The assistant can open a filtered list with the same filters; the server checks them and writes the address.

## Catalogue

The catalogue is what people say of a topic: a description (2,000 characters at most) and tags (20 at most; lower case, letters, digits, dots, dashes, underscores). It is kept per cluster and topic name in Koncierge, not in Kafka, as it is now with no history.

- Readers read it; operators of the cluster edit it. Every edit is audited (`catalog.update`).
- The lists of topics filter by tag.
- If a topic disappears, its entry stays, marked as an orphan, until someone empties it.

## See also

- [Alerts and thresholds](alerts-and-thresholds.md)
- [Security and approvals](security-and-approvals.md)
- [Organization screens](../4-use/organization/README.md)
