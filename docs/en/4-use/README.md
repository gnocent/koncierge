# Using Koncierge

How the screens are organised, and where to find what you look for.

Every cluster opens on five menus, one per question you ask of a Kafka cluster. Each menu is a row of screens; each screen
shows one thing in a drawing (blocks, flows, maps, curves) and offers a table of the same figures when you want numbers.

## The five menus

| Menu | It answers | Folder |
|---|---|---|
| Physical view | Where do the machines, brokers and replicas stand, and what differs between them? | [physical/](physical/README.md) |
| Data | What is stored: families of topics, topics, messages, schemas? | [data/](data/README.md) |
| Consumption | Who reads what, how far behind, through which applications and connectors? | [consumption/](consumption/README.md) |
| Operations | What is wrong, what happened, what is under way, what waits for approval? | [operations/](operations/README.md) |
| Organization | Who owns what, who may do what, what do people know about it? | [organization/](organization/README.md) |

## Outside the menus

| Screen | It answers | Page |
|---|---|---|
| Cluster fleet | Which cluster needs me first? | [home.md](home.md) |
| Settings | What can I change from the interface? | [settings.md](settings.md) |
| Audit | Who did what, on any cluster? | [audit.md](audit.md) |
| Mail | Which mails do I prepare, which went? | [mail.md](mail.md) |

## What every screen shares

- **The time bar.** Every view has its date in its address. The bar at the foot replays the past, and a link reopens the same
  view at the same date. The frieze above it covers the last 15 days. See [time-travel.md](time-travel.md).
- **Views.** A screen often offers several drawings of the same data (blocks, time, table...) as toggles. The table is
  always there when you need exact figures.
- **Shortcuts between axes.** An object leads to its other views: a topic to its consumers, a consumer group to the topics it
  reads, a broker to the machine that holds it, and back. The small pictogram of the destination tab marks them; a click in a
  view stays in that view.
- **The right panel.** A click on a block, a line or a node opens its detail in the right column, with the figures, a curve
  and the ways to go further. It does not leave the screen.
- **The action bar.** Actions of the screen sit in a fixed bar. A gesture that writes to Kafka always goes through three steps:
  a preview that shows what will change and writes nothing, a confirmation (for the destructive ones, the name typed
  again), and a trace in the journal of actions. Where a cluster requires it, a second operator must approve first (see
  [operations](operations/README.md)).
- **The assistant.** An optional chat panel that reads the same data and prepares plans for you to confirm. See
  [assistant.md](assistant.md).

## See also

- [Time travel](time-travel.md)
- [My dashboard](dashboard.md)
- [The assistant](assistant.md)
- [The assistant with a local model](assistant-local-model.md)
- [Voice dictation](voice-dictation.md)
- [Journeys by situation](../5-journeys/README.md)
