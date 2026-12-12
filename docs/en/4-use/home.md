# Cluster fleet

This page answers: which of my clusters needs me first, and what do I do next?

## What it shows

One block per cluster, the sickest first. Indicators on top: the number of clusters, those where all is well, and the problems
by weight (high, medium, low, to come, not reached). Each block gives the environment, the problems of the cluster, its
brokers, topics and partitions, what is produced and read, the storage and its fill, and the state of Connect and of the
registry ("not configured" when none is declared). **Enter →** opens the cluster.

Views: **Blocks**, **Compact** and **Table**. Sort: **Sickest first**, **Environment**, **Name**, **Activity**. **Filters**
narrow the fleet; a search reaches a cluster or an object with a problem.

## Next actions

A list of the actions that matter across all clusters, each with its cluster, its weight and a link to the screen that
shows it. **Show all** unfolds the whole list. "What to do?" says how to read it.

## What you can do

- Open a cluster from its block, or an action from the list.
- **Declare a cluster…** (super administrators): it opens the [Settings](settings.md).
- Pick a cluster from the header menu at any time.

The home screen reads the collection, never the clusters themselves.

## See also

- [Using Koncierge](README.md)
- [Alerts](operations/alerts.md)
- [Add a cluster](../2-install/add-a-cluster.md)
