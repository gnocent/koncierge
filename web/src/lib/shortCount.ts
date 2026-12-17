// A count written short for a curve or a tile: « 4,38 M msg » in French, « 4.38M msg » in English. The browser's compact
// notation writes a million « m » in English (« 4.38m »); a million is « M » everywhere, so the letter is set right here.
export function shortCount(n: number, lang: string): string {
  const out = new Intl.NumberFormat(lang === 'fr' ? 'fr-FR' : 'en-GB', { notation: 'compact', maximumFractionDigits: n >= 1e6 ? 2 : 1 }).format(n);
  return out.replace(/(\d)m$/, '$1M');
}
