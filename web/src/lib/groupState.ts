// The state of a group in Kafka, in words: the technical names, with a bubble in French (« Vide » for Empty, « Inconnu » for
// Unknown). A name that Koncierge does not list is counted and filtered under Unknown by the server; the row keeps the raw name, which
// the bubble gives. An unknown state is never coloured as an alert: it is not known to be wrong.

/** The states of the list, as the server enumerates them (`GET /groups`, parameter `state`). */
export const GROUP_STATES = ['Stable', 'PreparingRebalance', 'CompletingRebalance', 'Empty', 'Dead', 'Assigning', 'Reconciling', 'NotReady', 'Unknown'] as const;

/** The five states of the classic protocol: their blocks are always there. */
export const CLASSIC_STATES = GROUP_STATES.slice(0, 5);

export const isKnownState = (s: string): boolean => (GROUP_STATES as readonly string[]).includes(s);

/** The state a row is ranged under in the counts and the filter. */
export const stateKey = (s: string): string => (isKnownState(s) ? s : 'Unknown');

/** Whether the group is rebalancing: the two states of the classic protocol, and those of the consumer protocol (KIP-848). */
export const isRebalancing = (s: string): boolean => s === 'PreparingRebalance' || s === 'CompletingRebalance' || s === 'Assigning' || s === 'Reconciling';

/** The tone of a state in a table: only a state that is known to be wrong has one. Unknown, and a name not listed, none. */
export function stateTone(s: string): 'warn' | undefined {
  return isRebalancing(s) ? 'warn' : undefined;
}

/**
 * The tone of the state of a group of Kafka Streams in a list: Stable is well, Empty and Dead are not running, the others are in motion (warn).
 * A state that is Unknown, or that Koncierge does not list, is not known to be wrong: neutral, never an alert colour.
 */
export function streamsStateTone(s: string): 'ok' | 'bad' | 'warn' | 'unk' {
  if (s === 'Stable') return 'ok';
  if (s === 'Empty' || s === 'Dead') return 'bad';
  return isKnownState(s) && s !== 'Unknown' ? 'warn' : 'unk';
}
