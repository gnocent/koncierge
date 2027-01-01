# Cluster fleet

Which of my clusters needs me first, and what to do next?

With no cluster at all, the home page shows a super administrator the two doors of the [wizard](../2-install/add-a-cluster.md): the simulated cluster or their own.

## What the screen shows

![The cluster fleet](../../assets/home.png)

At the top, the verdict (the cluster to handle, or “All 4 clusters are well”), the clusters to watch, the messages produced
and read per second, how full the disks are and the brokers. The **Clusters** line filters by environment, and the view is
**Drawing** or **Table**.

- **Drawing**: one card per cluster, sickest first. From top to bottom:
  - the **ring**: the number of points of attention, split by severity. Beside it, how many are to handle (red), to watch
    (orange) and upcoming (hatched);
  - the **racks**: coloured boxes that hold their machines, which hold their brokers. A stopped broker bears a red cross. A disk
    almost full turns its broker orange, then red;
  - the first subjects, as many as fit, and all of them on hover;
  - the messages produced and read over 24 h or 7 d, set on the health band, with the two rates of the moment. Over the curve, each rate is said in messages and, when the size of the messages is known, in bytes per second (“≈”, or “≥” when some have no known size, as in a compacted topic).
- **Table**: one line per cluster, twelve sortable columns.

The size of the cards follows the number of clusters and the size of the window. With few clusters the cards are large: each
broker has its number and the gauge of its disk. When they no longer all fit, the sickest keep a card and the others have a
tile, by environment; an unreachable cluster is dashed there, first of its own.

“To handle” counts the severe subjects, already there or announced; “upcoming”, the medium ones announced, such as a disk soon
full. Each curve has the scale of its cluster: to compare two clusters, read their rates, not the height of the curves.

The health band counts brokers, partitions, replicas and disks only, not consumer groups: a green band under a red cluster
is normal. A cluster that is unreachable, or was never reached, says so and shows no zero in place of its figures.

On the right, with no cluster chosen, **What to do?** says where to start in the whole fleet:

- **To handle now**: one line per cluster, with its most severe subject;
- **Upcoming**: what is announced;
- **To watch**: one line per subject, with the clusters it touches. Those about an object marked critical come first, then those
  of the brokers, the partitions and the disks.

Each line leads to the screen where you can act, or unfolds into its clusters. With a cluster chosen, the column is only about
it: its first points, its topics, partitions, consumer groups, brokers, racks and disks, its lag being absorbed, what is under
way and the time of the reading.

## What you can do

- Click a cluster to choose it, a second time or its name to enter it. **Escape**, a click on the empty space or
  **← The whole fleet** cancel the choice.
- Search a cluster by name: the field also searches its points of attention.
- **Declare a cluster…** (super administrators), which opens [Settings](settings.md).
- At the foot of the column: export of the clusters shown and, with a cluster chosen, its photo and its annotation.
- Turn off the **Mesh background** in the account menu.
- Ask the [assistant](assistant.md): the fleet tool returns the health band (`levels_strip`, parameter `span`), the rates
  (`rates`) and the topology (`topology`).

The home page reads the collection, never the clusters themselves.

## Shortcuts

**Alerts ↗**, at the foot of the column, opens the alerts of the chosen cluster; a point of attention opens the screen that shows it.

## See also

- [Using Koncierge](README.md)
- [Alerts](operations/alerts.md)
- [Add a cluster](../2-install/add-a-cluster.md)
