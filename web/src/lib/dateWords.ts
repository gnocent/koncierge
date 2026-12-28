// A date takes its words from the sentence it is put in. The functions that write one give « 25/12 03:00 » or « le 25/12 à 03:00 »
// without knowing the word before it. Once the sentence is filled, « à 25/12 03:00 » reads « le 25/12 à 03:00 », and « jusqu’à le
// 25/12 à 03:00 » reads « jusqu’au 25/12 à 03:00 ». An hour alone, which is of today, changes nothing.

const DAY = String.raw`(\d\d\/\d\d(?:\/\d{4})?)`;
const HOUR = String.raw`(\d\d:\d\d(?::\d\d)?)`;
/** A day with its hour, whichever function wrote it. */
const MOMENT = `(?:le )?${DAY}(?: à|,)? ${HOUR}`;
type Rule = [RegExp, (...groups: string[]) => string];
const rule = (pattern: string, by: Rule[1]): Rule => [new RegExp(String.raw`(?<![\p{L}\p{N}’'])${pattern}`, 'gu'), by];
/** « le », with the capital of the word it takes the place of. */
const the = (word: string) => (/^\p{Lu}/u.test(word) ? 'Le' : 'le');

const FR: Rule[] = [
  // Two dates of one day say it once. « 25/12 06:54 à 25/12 07:25 », alone or after a mark, is read as « de … à … ».
  rule(`(?<=^|[·:,;(–] ?)${MOMENT} à (?=(?:le )?\\d\\d/)`, (_, a, from) => `de ${a} ${from} à `),
  rule(`([Dd])e ${MOMENT} à ${MOMENT}`, (_, d, a, from, b, to) => (a === b ? `${the(d)} ${a} de ${from} à ${to}` : `${d}u ${a} à ${from} au ${b} à ${to}`)),
  rule(`([Ee]ntre) ${MOMENT} et ${MOMENT}`, (_, w, a, from, b, to) => (a === b ? `${the(w)} ${a} entre ${from} et ${to}` : `${w} le ${a} à ${from} et le ${b} à ${to}`)),
  rule(`([Dd]e) ${MOMENT} à ${HOUR}`, (_, w, a, from, to) => `${w} ${from} le ${a} à ${to}`),
  rule(`([Dd]e) ${HOUR} à ${MOMENT}`, (_, w, from, b, to) => `${w} ${from} au ${b} à ${to}`),
  rule(`([Ee]ntre) ${HOUR} et ${MOMENT}`, (_, w, from, b, to) => `${w} ${from} et le ${b} à ${to}`),
  rule(`([Dd])e ${MOMENT}`, (_, d, day, hour) => `${d}u ${day} à ${hour}`),
  rule(`([Jj]usqu’|comparée?s? )à ${MOMENT}`, (_, w, day, hour) => `${w}au ${day} à ${hour}`),
  rule(`(à|À) ${MOMENT}`, (_, w, day, hour) => `${the(w)} ${day} à ${hour}`),
  rule(`([Ee]ntre|[Dd]epuis|[Vv]ers|[Aa]vant|[Aa]près|[Dd]ès) ${MOMENT}`, (_, w, day, hour) => `${w} le ${day} à ${hour}`),
  rule(String.raw`([Dd]epuis) ${DAY}(?![\d/])`, (_, w, day) => `${w} le ${day}`),
];
const EN: Rule[] = [rule(`([Aa])t ${DAY}(?: at|,)? ${HOUR}`, (_, a, day, hour) => `${a === 'A' ? 'On' : 'on'} ${day} at ${hour}`)];

/** What the functions of `format` and `groupSay` write for another day than today. */
const DATE = new RegExp(String.raw`^(?:le )?${DAY}(?:(?: à| at|,)? ${HOUR})?$`);

/** `text`, once filled with `vars`: only the sentences given a date are read again. */
export function dateWords(text: string, vars: Record<string, string | number>, lang: 'fr' | 'en'): string {
  if (!Object.values(vars).some((v) => typeof v === 'string' && DATE.test(v))) return text;
  return (lang === 'fr' ? FR : EN).reduce((s, [from, to]) => s.replace(from, to), text);
}
