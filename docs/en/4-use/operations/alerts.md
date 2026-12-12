# Alerts

This page answers: which problems are open on this cluster, and what should I look at first?

## What it shows

An alert opens when a problem lasts longer than the delay set, and closes when the problem goes. There is one alert per
problem, never one per partition. The screen has four panes:

- **Running**: the open alerts, the most severe first. Indicators on top: Going on (with how many are severe), Not seen,
  Taken, Closed since my last visit, Cleared by themselves, Silenced, Failing channels.
- **History**: the alerts that closed.
- **Rules**: the thresholds, durations and silences of this cluster. Here the alerts are followed, not defined.
- **Channels**: where notifications go (webhook, mail), and whether they succeed.

## How to read it

Each card unfolds: the diagnosis (the probable cause in a sentence and the figures behind it, with links to the screens
that show them), the course (who was told, who saw it or took it) and "What to do?" (what to check, the workaround, the
permanent fix). An alert that follows a lost broker, host or rack is listed under the one that came first: the link is a
coincidence in time and place, never a proven cause. If an assistant model is set, a short comment follows the diagnosis.

Views: Frieze (cards) or Table. Filters: status (Not seen, Seen, Taken), severity (Severe, To watch), object (Topics, Consumer
groups, Brokers).

## What you can do

- Open a card, then take it with **I'm on it** and a word: it stays open while the problem lasts.
- Open the screen of the object behind it with the links of the diagnosis.
- Operators: write a rule, or open a silence, from the Rules pane; "Set up the channels" opens the Channels pane.
- Export the pane.

Nothing is written on the cluster without your click on a prepared action.

## See also

- [Alerts and thresholds](../../3-configure/alerts-and-thresholds.md)
- [Journal alerts](../../3-configure/journal-alerts.md)
- [Group falls behind](../../5-journeys/group-falls-behind.md)
