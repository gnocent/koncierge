# Schemas

The subjects of the Schema Registry: what changed, and who can no longer read what?

Shown only when the cluster declares a registry.

## What it shows

A verdict over the last 7 days and the figures of the registry: subjects and versions, global level and subjects inheriting it,
subjects without a topic, mode. Then one box per subject (when they are many, one square per subject, grouped by family), sorted
by **Last change**, family or number of versions. **Table** shows the same subjects as lines. A click chooses a subject, a second
one opens it.

An open subject shows its versions in a row (a click takes a version as the new one, Shift and click as the old one), in three
views:

- **Difference**: the two versions side by side, field by field, and **Who reads what**: both directions, then the order in which
  to move producers and consumer groups to the new version.
- **Whole schema**: the fields in the order of the schema, what it imports, the topics and consumer groups using it.
- **Text**: the text of a version, to copy, or the line-by-line difference.

**Its history** shows the versions and the actions over time. Reading is judged field by field for Avro only; for JSON Schema and
Protobuf, the registry test decides.

## What you can do

- Filter by name, level, type, missing topic or unreadable version.
- Export the list as CSV or JSON.
- When the registry is open to actions, each with a preview: test a schema against a subject, register a version, a **New
  subject**, change the **Global level** or the level of a subject, delete a subject or a version (soft first, then for good).

Schemas are read in the present: at a past date, writes are closed. If the registry no longer answers, the screen shows what was
read, says since when, and lets you **Read again**.

## Shortcuts

A subject opens its topic; the configuration of a topic has a Schemas view.

## See also

- [A topic](topic.md)
- [Schema Registry](../../3-configure/schema-registry.md)
- [Messages](messages.md)
