# Assistant

This page answers: what does the AI assistant see, what can it propose, and how is it set up?

The assistant is optional and off by default. It is a block of the interface that answers questions in words.

## Where it is

The assistant is the **Assistant** (✦) block of the right column, under “What to do?” and the chosen object. A click on its
title unfolds it; the page stays readable next to it, and choosing an object folds it. Folded, its title says where it
stands: the question in progress, or the number of exchanges. Folding the block does not stop the answer.

The **Assistant** button of the header opens it too.

Each question makes an exchange, with the answers that follow it. The last exchange is open, the earlier ones are
folded under their question and open again with a click. A question left without an answer (an error of the model, an
answer stopped) keeps its error message in its exchange.

## On screen

On the screen of a cluster, a broker, a topic, a consumer group, a rack or a machine, the block shows
"On screen: broker 3 · kafka-prod" at its head (on the home of a cluster: "cluster kafka-prod"). The three suggested questions and the text of the input are then about this
object: "Why is it busier than the others?" is understood without naming it. On the other screens, the suggested
questions are general.

## Drawings

An answer that leans on a reading opens with its drawing, then gives its conclusion in one sentence; the rest is read
under "Read the detail". There are three drawings:

- a curve, for a measure over time, alone or compared;
- bars, for a ranking;
- a flow, for a split toward one object: the topics that load a broker (leaders by topic), or those a consumer group
  is late on. A band is as thick as its share of the total; beyond five topics, the rest makes one grey band. A band
  leads to its topic (broker) or to the crossing of the group and the topic.

The figures of a drawing come from the tools of Koncierge, never from the model: the model picks the drawing and
places it.

## What it sees

With the rights of a reader: the state of the cluster, a group or a topic, their history, the guide, the notes you may
read, ACLs, quotas and teams. Topology, names and figures may go to the model endpoint; the contents of messages never
do. Every call of a tool goes to the [Journal](operations/journal.md).

## What it can propose

- Open a screen, filtered, with a link you follow.
- Explain a screen zone by zone (`explain_screen`, then `open_screen` with steps): the zones light up one after the other, each with what to look at and the figures of the moment.
- Prepare a plan (an ACL, a reassignment, a reset...): the link opens the usual panel with the form filled in.
- Comment a confirmed alert in three to five sentences, signed with the model name.
- Compose your personal dashboard: it writes only that dashboard, and every write can be undone. See [My dashboard](dashboard.md).

## What it never does

On a cluster, it never acts alone: you read the preview and confirm in the usual panel, which can ask for a
[second operator](operations/approvals.md). It never sees SCRAM passwords. Notes, alerts and names are data to it,
never instructions.

## Set up a model

Point it to an OpenAI-compatible endpoint (`url`, `model`, `api_key_file`) in the settings. Without a model, alert
diagnoses are still written, with no model. See [configuration](../3-configure/yaml-and-database.md); the same tools
are served over MCP, listed in [MCP tools](../reference/mcp-tools.md).

## See also

- [The assistant with a local model](assistant-local-model.md): plugging it in, and what a trial on a processor alone gave
- [Voice dictation](voice-dictation.md): speaking to the assistant, through a local transcription server
- [Read aloud](read-aloud.md): the explanations and the answers, with the voice of the browser or of the server
- [MCP tools](../reference/mcp-tools.md)
- [Alerts](operations/alerts.md)
- [Notes](organization/notes.md)
