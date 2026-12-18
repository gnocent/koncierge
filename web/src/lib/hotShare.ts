// When a share of a broker is hot: the CPU and the RAM from a fixed share (the server does not judge them), the disk from the objective of filling of its cluster.
/** An absolute share (CPU, RAM) is hot from here; also the disk until the objective of its cluster is known. */
export const HOT_SHARE = 0.85;

/** The disk is hot from the objective of its cluster (`alerts.disk_target`, served with the clusters), as the server judges it. */
export const isHotDisk = (disk: number | null, target: number = HOT_SHARE): boolean => disk !== null && disk >= target;
