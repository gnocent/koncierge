// What a line of the journal says of a reading of messages. One of several partitions has "all" for target and no offset to
// say from where to where: its details list the partitions read.

/** The words of the reading; `list` is the partitions, when they are not all. */
export function readLine(details: Record<string, unknown>): { key: 'journal.read' | 'journal.readAll' | 'journal.readPartitions'; list?: string } {
  const list = details.partitions;
  if (typeof list !== 'string') return { key: 'journal.read' };
  return list === 'all' ? { key: 'journal.readAll' } : { key: 'journal.readPartitions', list };
}

export function readTarget(target: string, details: Record<string, unknown>): string {
  const line = readLine(details);
  return line.list ? target.replace(/\/all$/, `/${line.list}`) : target;
}
