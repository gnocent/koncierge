# What it does

This page answers: what can I do with Koncierge, in a few lines per axis?

Koncierge makes a Kafka cluster visible while it lives: the data that flows, the infrastructure that carries it, and what
changed over time. The five menus of the interface follow five axes.

## Physical view

Racks, hosts, brokers, disks and partitions, drawn where they live, with several brokers per host as a first-class layout. Risks
come first, grouped by cause: offline partitions, partitions under the minimum ISR, topics exposed to the loss of a rack, a host or a
broker, disks that will be full within the week. You can ask what the loss of a rack, a host or a broker would do.

## Data

Topics and their content: configuration, sizes, last write, silent topics, schemas of a registry, messages read with filters and
masking, replays to another topic or cluster. The flow draws the path from producers to topics and on to groups: the width of a
ribbon is the rate, its colour tells what is wrong.

## Consumption

Consumer groups: lag in messages and in time, one level (Healthy, To watch, To handle, No measure) with its cause and its proofs,
members, a reading of one topic by a group, and the retention corridor that warns before a lagging group loses messages.

## Operations

What you do to a cluster: move replicas, rebalance, elect preferred leaders, empty a broker, reset offsets, purge and copy a topic,
and the follow-up of rolling restarts. Each gesture has its preview, its confirmation and its trace.

## Organization

Teams that own topics, groups and principals, a catalogue with descriptions and tags, notes, the audit trail, approvals by a second
operator, and alerts with their channels. Security: who may read and write what, by resource, by account or by team; the accounts by
password and by certificate, with the name each listener gives; the rights of an account copied to another; the quotas.

## Time travel

The frieze replays the last 15 days. Two dates can be compared: brokers gone, replicas moved, topics and groups changed. A link reopens
the exact view.

## Preview, confirm, trace

Every write follows the same three steps. The preview says what will change before anything is sent, the confirmation is yours (or a
second operator's if the cluster asks for approval), and the trace goes to the audit trail, which keeps a year (the journal of events keeps 180 days by default).

See also: [use Koncierge](../4-use/README.md), [how it works](how-it-works.md), [limits](limits.md).
