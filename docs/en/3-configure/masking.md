# Masking

This page answers: how do I hide fields of messages when they are read in Koncierge?

Fields are masked for every account, operators included, except those the rules exempt. The messages in Kafka do not change. Without a `masking:` section nothing is masked. The rules are global and live in the `masking` section of the [settings](yaml-and-database.md); a saved change applies hot, cuts the live tails and refuses exports in progress. Every change asks for a confirmation, since a rule added with `method: none`, a narrower one or another order would unmask a field for everybody.

```yaml
masking:
  rules:
    - name: pci-cards
      topics: ["payments.*", "billing"]
      fields: [value.card.number, value.customer.email]
      method: last-4
      category: pci
  exempt:
    groups: ["cn=auditors,ou=groups,dc=example,dc=org"]
    users: [alice]
```

## Rules

- `name` is unique. `topics`: names, `*` for any run of characters. `category` is a free label.
- `fields`: `key`, `value`, `value.<path>` (dots; `*` for a whole segment; arrays are crossed element by element) or `headers.<name>` (the header name is compared without regard to case).
- When rules overlap: an exact topic beats a pattern, then the longest pattern, then the first; the longest path wins.

## Methods

| Method | Result |
|---|---|
| `all` | `••••••`, always the same length |
| `email` | `j•••@example.com` |
| `first-1` to `first-4`, `last-1` to `last-4` | keeps n characters, the rest become `•` |
| `initials` | `J. D.` |
| `number-to-zero`, `number-to-negative-one`, `number-to-null` | a number becomes 0, -1 or null |
| `hash` | `h:` and 16 hex characters (HMAC-SHA256), stable across topics and restarts |
| `none` | hides nothing |

`hash` needs `masking.hash_key_file`, a file of 32 bytes at least. There is no key in the YAML. Changing the key changes every fingerprint, with no rotation that keeps the old ones.

## Exemptions

`exempt.users` names accounts, `exempt.groups` directory groups (only with `auth.mode: ldap`). With `auth.mode: none`, nobody is exempted. Group membership follows the last directory reading (5 minutes at most).

## Where it applies

After decoding (JSON, Avro, Protobuf, JSON Schema), wherever message content leaves Koncierge: reading, export, live tail, replay preview and the API. Each message lists the fields masked, and the topic has a Masking tab.

- Filters of a non-exempt account judge the masked value: searching the clear text of a masked field finds nothing.
- A value that cannot be decoded, under a rule that aims inside it, is masked whole.
- A replay copies the original bytes: the mask protects the reading only. An account that reads a masked topic (or an approval whose author or approver does) may copy those messages only to a target topic covered by the same masking rules (same field, same method; `none` does not count); otherwise the plan is blocked (`replay_target_not_masked`). An exempt account copies freely.
- The audit records each reading and export with the fields masked.

## Limits

The mask is in Koncierge, not in Kafka. No exemption per cluster. The assistant never reads message contents.

## See also

- [Security and approvals](security-and-approvals.md)
- [Teams and catalogue](teams-and-catalogue.md)
- [Reading messages](../4-use/consumption/README.md)
