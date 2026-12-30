// Which words a shipped threshold says when it is not measured on every broker. Pure.

/** `broker_restarts` is counted in the log of the metadata, not by an agent: the agents' rules file has nothing to do with it. */
export const unmeasuredKey = (name: string, measured: number): 'rules.thr.noMeasureWhy' | 'rules.thr.measured' | 'rules.thr.noMeasureWhy.journal' | 'rules.thr.measured.journal' =>
  `rules.thr.${measured === 0 ? 'noMeasureWhy' : 'measured'}${name === 'broker_restarts' ? '.journal' : ''}` as never;

/** « The worst » of a rule: a 0 that crosses nothing is the absence of a figure, not a worst. */
export const worstSaid = (worst: { value: number } | undefined | null, state: string | undefined): boolean => !!worst && (worst.value !== 0 || state === 'crossed');
