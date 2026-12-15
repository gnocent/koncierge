import type { Segment } from './assistant.svelte';

// The order of a finished answer that holds a chart: the first chart first, then the text, folded after its first paragraph.

// A line that only announces the chart ("Voici la courbe :"): short, ends with a colon, without a figure (else it is a conclusion), last of the text before the chart.
const announce = /(<p>|<br\s*\/?>\s*)([^<]{1,60}:)(<\/p>)?\s*$/;

/** The first chart moved to the head of the answer, the line that announces it removed. Without a chart, the answer as it is. */
export function arrange(parts: Segment[]): Segment[] {
  const at = parts.findIndex((s) => s.kind === 'chart');
  if (at < 0) return parts;
  const out = parts.slice(0, at);
  const before = out[out.length - 1];
  if (before?.kind === 'md') {
    const m = announce.exec(before.html);
    if (m && !/\d/.test(m[2])) {
      const html = before.html.slice(0, m.index) + (m[1] === '<p>' ? '' : m[3] ?? '');
      out.pop();
      if (html.trim()) out.push({ kind: 'md', html });
    }
  }
  return [parts[at], ...out, ...parts.slice(at + 1)];
}

/** What is shown at first and what the detail holds: after the chart, the first block of the text is shown, the rest is folded. */
export function fold(parts: Segment[]): { shown: Segment[]; hidden: Segment[] } {
  if (!parts.some((s) => s.kind === 'chart')) return { shown: parts, hidden: [] };
  const i = parts.findIndex((s) => s.kind === 'md');
  if (i < 0) return { shown: parts, hidden: [] };
  const md = parts[i] as { kind: 'md'; html: string };
  // A block ends at its closing tag; a table is wrapped in a div, taken with it. A block that is only a heading goes with the next one.
  const end = (from: number): number => {
    const m = /<\/(?:p|ul|ol|pre|blockquote|h[1-6]|table)>/.exec(md.html.slice(from));
    if (!m) return md.html.length;
    let e = from + m.index + m[0].length;
    if (m[0] === '</table>') {
      const d = /^\s*<\/div>/.exec(md.html.slice(e));
      if (d) e += d[0].length;
    }
    return e;
  };
  const heading = /^\s*(?:<h[1-6][^>]*>[\s\S]*<\/h[1-6]>|<p>\s*<strong>(?:(?!<\/strong>)[\s\S])*<\/strong>\s*<\/p>)\s*$/;
  let cut = end(0);
  if (heading.test(md.html.slice(0, cut)) && cut < md.html.length) cut = end(cut);
  const rest = md.html.slice(cut).trim();
  const shown = [...parts.slice(0, i), { kind: 'md' as const, html: md.html.slice(0, cut) }];
  const hidden: Segment[] = rest ? [{ kind: 'md', html: rest }] : [];
  return { shown, hidden: [...hidden, ...parts.slice(i + 1)] };
}
