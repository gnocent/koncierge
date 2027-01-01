// The names a sentence says stand out in bold, and a name too long for its line is cut where it reads. Pure: no Svelte, no DOM.

/** A sentence cut around the names it says: the odd parts are the names. « broker 1 » is not found in « broker 12 ». */
export function bolded(text: string, names: (string | null | undefined)[]): string[] {
  const said = [...new Set(names.filter((n): n is string => !!n))].sort((a, b) => b.length - a.length).map((n) => n.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'));
  return said.length ? text.split(new RegExp(`(?<![\\p{L}\\p{N}])(${said.join('|')})(?![\\p{L}\\p{N}])`, 'u')) : [text];
}

/** What a line never starts with: the signs that French sets apart, the arrow of a link. The space before them does not break. */
export const held = (text: string): string => text.replace(/ (?=[:;?!»↗])/g, '\u00a0').replace(/« /g, '«\u00a0');

/** The reverse of `held`, for what leaves the screen as a text to paste: ordinary spaces. */
export const loose = (text: string): string => text.replace(/\u00a0/g, ' ');

/** A figure keeps its unit on its line: « 3 min », « 24 / h »; a duration of two units stays whole: « 6 j 4 h ». */
export const measured = (text: string): string => text.replace(/(\d) (?=[\p{L}/%])/gu, '$1\u00a0').replace(/(?<=\u00a0\/) (?=\p{L})/gu, '\u00a0').replace(/(\u00a0(?:j|d|h|min)) (?=\d+\u00a0(?:h|min|s)(?!\p{L}))/gu, '$1\u00a0');

/** Where a name may go to the next line: after dots, dashes or underscores that follow a word, never inside it. */
export const breakable = (name: string): string[] => name.split(/(?<=[^-._][-._]+)(?![-._])/);
