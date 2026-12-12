# Schemas

The subjects and versions of the Schema Registry of the cluster.

Shown only when the cluster declares a registry.

## What it shows

A band counts subjects, versions, the global level and the mode. The subjects are drawn as **Blocks** (grouped by family, area
by versions) or as a **Table**. A subject opens with sub-views:

- **History**: a timeline of its versions.
- **Version**: the schema of one version.
- **Difference**: two versions compared (version 1 → version 3).
- **Used by**: a flow from the subject to the topics and consumer groups that use it.

The compatibility level is shown for the subject and the global one: the level of the subject, the global level, or the level
applied.

## What you can do

When the registry is open to actions, each with a preview (action bar: **Register**, **Test a schema**, **Level**, **New
subject**, **Global level**, **Read again**, **Export**, **Delete…**):

- Test a schema against a subject before registering it.
- Register a new version, or a new subject.
- Change the compatibility level of a subject, or the global one.
- Delete a subject, softly then for good.

Schemas are read from the registry in the present: the date bar does not apply.

A registry that does not answer is a problem of the cluster.

## Shortcuts

A topic's Configuration pane has a Schemas view; a subject opens the topics that use it.

## See also

- [A topic](topic.md)
- [Schema Registry](../../3-configure/schema-registry.md)
- [Messages](messages.md)
