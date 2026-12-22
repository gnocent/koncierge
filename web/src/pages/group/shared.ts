/** The most rows a view of a group draws: past it, the most behind only, and a line says how many are left out. */
export const MAX_ROWS = 200;

/** The sub-views of the members and topics views. */
export type Sub = 'chain' | 'balance' | 'treemap' | 'machines' | 'messages' | 'time' | 'retention' | 'curves' | 'heatmap' | 'map' | 'trajectory';
