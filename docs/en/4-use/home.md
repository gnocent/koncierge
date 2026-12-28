# Cluster fleet

Which of my clusters needs me first, and what to do next?

With no cluster at all, the home page shows a super administrator the two doors of the [wizard](../2-install/add-a-cluster.md): the simulated cluster or their own.

## What the screen shows

![The cluster fleet](../../assets/home.png)

At the top, the verdict (the cluster to handle, or “All 4 clusters are well”), the clusters to watch, the messages produced
and read per second, how full the disks are and the brokers. The **Clusters** line filters by environment, and the view is
**Drawing** or **Table**.

- **Drawing**: sickest first. Each cluster shows its racks and brokers with the disk of each, the ribbons and curves of what
  is produced and read, its main points of attention, the share of the disks used and a health band over 24 h or 7 d. With
  more clusters, the rows become cards, then tiles by environment.
- **Table**: one line per cluster, ten sortable columns.

The health band counts brokers, partitions, replicas and disks only, not consumer groups: a green band under a red cluster
is normal. A cluster that is unreachable, or was never reached, says so and shows no zero in place of its figures.

On the right, **What to do?** names the first point to handle, then the chosen cluster (its points, topics, partitions,
consumer groups, partitions off their preferred broker, disks, lag being absorbed, time of the reading), and the **Points of
attention** of all clusters.

## What you can do

- Click a cluster to choose it, its name to enter it (or **Enter ↗** on the right).
- Search a cluster by name: the field also searches its points of attention.
- **Declare a cluster…** (super administrators), which opens [Settings](settings.md).
- At the foot of the column: photo and annotation of the chosen cluster, export of the lines shown.
- Turn off the **Mesh background** in the account menu.
- Ask the [assistant](assistant.md): the fleet tool returns the health band (`levels_strip`, parameter `span`), the rates
  (`rates`) and the topology (`topology`).

The home page reads the collection, never the clusters themselves.

## Shortcuts

**Its alerts ↗** opens the alerts of the chosen cluster; a point of attention opens the screen that shows it.

## See also

- [Using Koncierge](README.md)
- [Alerts](operations/alerts.md)
- [Add a cluster](../2-install/add-a-cluster.md)
