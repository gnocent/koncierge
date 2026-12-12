// The words key of a departure told by an issue. Pure: no text, no page.

/** `clean` is told as a controlled shutdown only when the log of the metadata proved it (`how_by` shutdown); deduced from a fetch it says so; with no source it says nothing more. */
export function departureKey(dep: { how: string; how_by?: string }): string {
  if (dep.how !== 'clean') return `issue.departure.${dep.how}`;
  if (dep.how_by === 'fetch') return 'issue.departure.clean.fetch';
  return dep.how_by === 'shutdown' ? 'issue.departure.clean' : 'issue.departure.clean.unknown';
}
