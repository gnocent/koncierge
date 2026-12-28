# Understanding a screen

Three aids for whoever discovers Koncierge, and none of them changes anything on the cluster.

**Explain a screen.** The **Explain** button, beside the title, darkens the screen and lights one zone at a time. A bubble says what it
is, what to look at in it, and at times what to do next. **Next**, **Previous** or the arrow keys go from one zone to another; a click on
a dark zone explains it at once; `Esc` closes. A zone that the screen does not draw at that moment is passed over.

The screens explained: the fleet of clusters, the racks and brokers, a broker, the spread, the topics, the families, a topic and its
description, the messages, the flow end to end and by topic, the consumer groups, a consumer group, its description and its lag,
Connect, the alerts, the events. Elsewhere, there is no button.

**The guided tour.** At the first sign-in, a card offers it: six steps, one minute, on your own data. It shows the menus, the column on
the right, what a click does and how to change the date. **Later** puts it away: it stays in the account menu, under **Guided tour**.

**The assistant, when it is set up.** Ask it “explain this screen”, or press **Ask the assistant** in a bubble. It reads the current
figures, opens the screen, then lights each zone while saying what it found there. A small local model is enough: where the zones are and
what they mean come from Koncierge, the model only brings the sentences. See [the assistant](assistant.md).

The explanations can also be [read aloud](read-aloud.md).

## Through MCP

`explain_screen` gives the zones of a screen, with what they mean. `open_screen` takes `steps`, six at most: a zone, a sentence. The
address it gives opens the screen on the right view; in the panel of the assistant, the steps light up one after the other.

## See also

- [How the screens are organized](README.md)
- [The assistant](assistant.md)
- [Read aloud](read-aloud.md)
