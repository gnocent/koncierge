// A sum or a maximum that misses members is a floor, never a total.
export const atLeast = (o: { value_partial?: unknown; at_least?: boolean }, text: string) => (o.value_partial || o.at_least ? `≥ ${text}` : text);
