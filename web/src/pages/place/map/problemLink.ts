// The words of the link of a problem to its first object. Pure: `npm run test:unit`.

/** A broker is named « Broker 3 », not by its number alone; anything else keeps its own name. */
export const linkName = (path: string, name: string, broker: (id: string) => string): string => (path.endsWith(`/b/${encodeURIComponent(name)}`) ? broker(name) : name);
