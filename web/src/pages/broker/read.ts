// How the tabs of a broker read: what stays when a reading fails, and what is read beside one. Pure: no Svelte, no DOM.

/** Nothing came: one reading at least failed and no other gave anything (one that was not asked gives nothing). */
export const noneRead = (results: PromiseSettledResult<unknown>[]): boolean => results.some((r) => r.status === 'rejected') && !results.some((r) => r.status === 'fulfilled' && r.value !== undefined);

/** The hour of what stands, once the last reading was lost and the server has not answered since. */
export const staleOf = (lost: boolean, status: string, at: number | undefined): number | undefined => (lost && status !== 'ok' && status !== 'idle' ? at : undefined);

/** A reading beside another one, which does not wait for it: one at a time, and a failure gives null. */
export function besideReader<T>() {
  let busy = false;
  return (read: () => Promise<T>, keep: (got: T | null) => void): void => {
    if (busy) return;
    busy = true;
    void read()
      .then(keep, () => keep(null))
      .finally(() => (busy = false));
  };
}
