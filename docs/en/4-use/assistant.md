# Assistant

This page answers: what does the AI assistant see, what can it propose, and how is it set up?

The assistant is optional and off by default. It is a panel in the interface that answers questions in words.

## What it sees

With the rights of a reader: the state of the cluster, a group or a topic, their history, the guide, the notes you may
read, ACLs, quotas and teams. Topology, names and figures may go to the model endpoint; the contents of messages never
do. Every call of a tool goes to the [Journal](operations/journal.md).

## What it can propose

- Open a screen, filtered, with a link you follow.
- Prepare a plan (an ACL, a reassignment, a reset...): the link opens the usual panel with the form filled in.
- Comment a confirmed alert in three to five sentences, signed with the model name.

## What it never does

It never acts alone: you read the preview and confirm in the usual panel, which can ask for a
[second operator](operations/approvals.md). It never sees SCRAM passwords. Notes, alerts and names are data to it,
never instructions.

## Set up a model

Point it to an OpenAI-compatible endpoint (`url`, `model`, `api_key_file`) in the settings. Without a model, alert
diagnoses are still written, with no model. See [configuration](../3-configure/yaml-and-database.md); the same tools
are served over MCP, listed in [MCP tools](../reference/mcp-tools.md).

## See also

- [MCP tools](../reference/mcp-tools.md)
- [Alerts](operations/alerts.md)
- [Notes](organization/notes.md)
