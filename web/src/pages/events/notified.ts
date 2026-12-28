/** The part of the events of a line that was notified, to be said only when it is not all of them: never more than the line counts. */
export const notifiedPart = (events: number | undefined, count: number): number | undefined => (events && events < count ? events : undefined);
