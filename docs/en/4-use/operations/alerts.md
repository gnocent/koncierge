# Alerts

This page answers: what is ringing on this cluster, and who is on it?

## What it shows

An alert opens when a problem lasts longer than the delay set, and closes when the problem goes. There is one alert per
problem, never one per partition. Four tabs:

- **Going on**: the open alerts, the most severe first, with the object, what is measured, when it opened and who is on it.
  The **Sendings** line says where they go.
- **History**: what rang over the period, on a timeline with the events, operations and gestures of the same moment.
- **Rules**: each rule against its threshold, calm or ringing, yours or shipped, and those that do not alert.
- **Channels**: who is told, of what, and does it leave (see below).

Going on and History are read as **Drawing** or **Table**.

In the right column, the chosen alert gives its measure, severity and objects, then **Diagnosis and remedy**: the probable
cause, what to check and the fix. An alert that follows a lost broker, machine or rack is linked to the one that came first:
a coincidence in time and place, not a proven cause.

## Channels

Each channel (mail or webhook, common or of a team) shows the severity from which it hears, its reminder, its address and
what left in 7 days. Beyond five channels, each one is a line. A channel that is down says why, which alerts wait and,
apart, what is given up: alerts, approval requests and events. A channel is working only if something left by it or a test succeeded. The sendings are those of
every cluster you operate; with none, only the settings are read. When they cannot be read again, the screen keeps the
last reading, dates it and shows no green.
With no channel, the screen gives the three ways to open one.

The right column describes the chosen channel: its state, **Send a test** (operators), the last test, the shape of a
webhook, its headers and its hourly cap. Only a super administrator changes the severity, the reminder, the shape, the cap
and the public address; it applies without a restart. Under the drawing: the worst delay, from a threshold crossed to the
message, with the longest rule when it makes it. What passes the cap of a channel waits for the end of the hour. **Table** puts the channels in rows.

## What you can do

- Take an alert with **I’m on it** and a word: it stays open while the problem lasts.
- Stop the sendings: **Mute for 1 h** for the whole cluster, or **Add a silence**. **Mark all as seen** marks the alerts as read.
- Operators: **New rule**, **Edit** a rule, switch it off, or **Silence it**.
- Filter by object or rule, and by severity or who took it, under the drawing.

Nothing is written on the cluster without your click on a prepared action.

## Shortcuts

The right column opens the rule, the [events](events.md) of the same moment, the object of the alert with its other views, and the
**Channels** for alerts. For [slow writes](../physical/slow-writes.md), **Physical view** opens the map on the broker at fault.

## See also

- [Alerts and thresholds](../../3-configure/alerts-and-thresholds.md)
- [Journal alerts](../../3-configure/journal-alerts.md)
- [Group falls behind](../../5-journeys/group-falls-behind.md)
