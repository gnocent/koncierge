# Cluster fleet

This page answers: which of my clusters needs me first, and what do I do next?

With no cluster at all, the home shows a super administrator the two doors of the [assistant](../2-install/add-a-cluster.md): the simulated cluster or their own.

## What it shows

![The cluster fleet: the summary band, the health over 24 hours, a tile per cluster and the points of attention](../../assets/home.png)

From top to bottom:

- **The bar**: the number of clusters shown, the sort (**Sickest first**, **Environment**, **Name**, **Activity**),
  the environment filters, a search for a cluster or an object with a problem, and the view switch. It sits at the same
  place in every view.
- **The summary band**: the time of the last reading, one sentence on the fleet ("all under control", or what needs an
  action now), five counters (high, to come, medium, low, unreachable) and the health strip of the clusters. It is the
  same in every view.
- **The clusters**, in the chosen view.
- **Points of attention**, on the right: what there is to do across all clusters, sorted by horizon. **Now**: the high
  points and the unreachable clusters. **Soon**: what is coming at this pace (a disk soon full, a certificate about to
  expire). **To watch**: the medium and low points. Each point names its cluster, gives a shortcut to the screen that
  shows it, and **What to do?** explains how to handle it.

## The views

Four views, switched from the bar; the address keeps the view (`?as=controle`…) and the period of the strip
(`?span=7d`).

- **Control** (default): one tile per cluster. A ring counts its points by level; below it, its topics, partitions and
  consumer groups, the curves of what is produced and read, how full the storage is, the state of Connect and of the
  schema registry, and its main cause.
- **Topology**: each tile draws its cluster: racks, machines, brokers, and the ribbon produced → read.
- **Compact**: one line per cluster, two per row, with its state and the produced and read curves.
- **Table**: a table, with the environment, the problems, the rates, the storage, the brokers and the Kafka
  version.

A click on a cluster opens its detail in place of the points of attention: its state, its offline or under-replicated
partitions, its running operations, its health strip, and **Enter the cluster →**.

## The strip

For each slot (30 minutes over 24 hours, 3 hours over 7 days), the strip shows the health of the cluster's service: high,
medium, low, healthy, unreachable, or no history. It counts only what touches the service: cluster unreachable or
failed, lost brokers, machines or racks, lost controller, offline partitions or partitions under the minimum of
in-sync replicas, replicas out of sync, full or nearly full disks, failed collection or storage. The other points of attention
(exposure, retention, consumers and their lag, certificates, saturation, forecasts…) are not on it: they are in the counters and
in the right-hand column. The same strip serves the cluster detail.

## What you can do

- Open a cluster from its tile, or the screen of a point from the right-hand column.
- Open the assistant: on the home, the right-hand column folds to make room for it.
- **Declare a cluster…** (super administrators): it opens the [Settings](settings.md).
- Turn the still mesh background off with **Mesh background** in the account menu (kept in the browser).
- Ask the [assistant](assistant.md): the fleet tool gives the strip (`levels_strip`, parameter `span`), the throughput
  (`rates`) and the topology (`topology`).

The home screen reads the collection, never the clusters themselves.

## See also

- [Using Koncierge](README.md)
- [Alerts](operations/alerts.md)
- [Add a cluster](../2-install/add-a-cluster.md)
