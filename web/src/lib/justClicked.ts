/** A click or a key just made (dates in ms): what shows up then answers it. Later, it comes from the data, a late load or an answer of the assistant. */
export const justClicked = (touchedAt: number, now: number): boolean => now - touchedAt < 1000;
