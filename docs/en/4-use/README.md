# Using Koncierge

How the screens are organised, and what is true on each of them.

## The five menus

Every cluster opens on five menus, one for each question you ask a Kafka cluster. Each menu is a row of screens.

| Menu | It answers | Folder |
|---|---|---|
| Physical view | Where are the machines, brokers and replicas, and how do they differ? | [physical/](physical/README.md) |
| Data | What is stored: topic families, topics, messages, schemas? | [data/](data/README.md) |
| Consumption | Who reads what, how far behind, through which applications and connectors? | [consumption/](consumption/README.md) |
| Operations | What is wrong, what happened, what is in progress, what waits for an approval? | [operations/](operations/README.md) |
| Organisation | Who owns what, who may do what, what is known about it? | [organization/](organization/README.md) |

## Outside the menus

| Screen | It answers | Page |
|---|---|---|
| Cluster fleet | Which cluster needs me first? | [home.md](home.md) |
| Settings | What can I change from the interface? | [settings.md](settings.md) |
| Audit | Who did what, on any cluster, and is it normal? | [audit.md](audit.md) |
| Mail | What was sent, and what did not arrive? | [mail.md](mail.md) |

## What all screens share

- **At the top**, a verdict that answers the screen's question, then five figures at most.
- **One line of choices.** On the left (**Seen by**, or the screen's question), the axis: what you look at. On the right, the
  shape: **Drawing**, **Time** or **Table**, whichever the screen offers.
- **A single filter field**, on the card.
- **One click chooses, a second one goes further.** The first shows the object on the right. The second keeps only that
  object, or opens its page: a magnifying glass on the chosen object says so. Escape goes back.
- **In the title, the object you come from**: “on broker 3” when a link reduces the screen to that broker. The cross takes
  it off.
- **The right column**: **What to do?** first, then the object you clicked, its links to its other views (↗), the
  [assistant](assistant.md) when it is set up, and at the foot **Photo**, **Annotate** and **Export** when they make sense.
- **At the bottom**, the time strip and **Compare with** when curves are on screen. See [time-travel.md](time-travel.md).
- **Bytes after messages.** In a bubble, a rate in messages per second is followed by its bytes per second. “≈”: an estimate, the
  rate times the mean size of a message of the topic. “≥”: a part of it is missing. Nothing when the size is not known: a compacted
  topic, or a date in the past.
- **Not measured is not zero**: a hatched area or a “–” means Koncierge does not have the measure.
- **Whatever writes to Kafka** is at the top right and takes three steps: a preview that writes nothing, a confirmation (for
  a destructive gesture, the name typed again) and a trace in the journal. Where the cluster requires it, a second operator
  must approve first (see [operations](operations/README.md)).

## See also

- [Understanding a screen](explain.md): the **Explain** button, the guided tour
- [Travelling in time](time-travel.md)
- [My board](dashboard.md)
- [The assistant](assistant.md)
- [The assistant with a local model](assistant-local-model.md)
- [Voice dictation](voice-dictation.md)
- [Read aloud](read-aloud.md)
- [Journeys by situation](../5-journeys/README.md)
