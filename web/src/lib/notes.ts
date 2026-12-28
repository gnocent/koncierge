// The notes of the organization: the bounds the server keeps to, and the Markdown of a
// note as HTML. A note is written by a third party and read by people (and by the
// assistant, as data): its HTML is never interpreted, it is shown as the text it is.

/** The text of a note, in bytes of UTF-8 (the server answers 413 above). */
export const NOTE_BYTES = 16384;
/** The counter says it is close from here. */
export const NOTE_NEAR = 0.95;
export const NOTE_TITLE = 200;
export const NOTE_KEYWORDS = 20;
export const NOTE_KEYWORD = 32;

const encoder = new TextEncoder();
/** The size of a text as the server counts it. */
export const byteLength = (s: string) => encoder.encode(s).length;
const chars = (s: string) => [...s].length;

/** The keywords typed, separated by commas: trimmed, lower case, without blanks or doubles, as the server keeps them. */
export function parseKeywords(text: string): string[] {
  const out: string[] = [];
  for (const k of text.split(',')) {
    const w = k.trim().toLowerCase();
    if (w && !out.includes(w)) out.push(w);
  }
  return out;
}

/** What is wrong with the keywords, if anything: too many, or one too long. */
export const keywordsTooMany = (k: string[]) => k.length > NOTE_KEYWORDS;
export const keywordsTooLong = (k: string[]) => k.some((w) => chars(w) > NOTE_KEYWORD);

// --- Markdown ------------------------------------------------------------------------------

const escape = (s: string) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');

/** Bold and italic, on text that is already escaped. */
const emphasis = (s: string) => s.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>').replace(/\*([^*\s](?:[^*]*[^*\s])?)\*/g, '<em>$1</em>');

/**
 * A line of text as HTML. All of it is escaped first; what is built after (code,
 * links to http and https, emphasis) is built from that escaped text only. Code
 * and links are set aside while the rest is formatted, so that nothing is
 * formatted inside a link's address.
 */
function inline(raw: string): string {
  const held: string[] = [];
  const hold = (html: string) => `${held.push(html) - 1}`;
  let s = escape(raw.replace(/[]/g, ''));
  s = s.replace(/`([^`]+)`/g, (_, code: string) => hold(`<code>${code}</code>`));
  s = s.replace(/\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)/g, (_, label: string, url: string) => hold(`<a href="${url}" target="_blank" rel="noopener noreferrer">${emphasis(label)}</a>`));
  s = emphasis(s);
  // A link may hold code: restored twice.
  for (let i = 0; i < 2; i++) s = s.replace(/(\d+)/g, (_, n: string) => held[Number(n)] ?? '');
  return s;
}

/**
 * The Markdown of a note as HTML: headings, paragraphs, lists, blocks of code, bold,
 * italic, code and links to http and https. Nothing else is Markdown, and no HTML is
 * kept: `<b>` comes out as the text `<b>`.
 */
export function markdown(md: string): string {
  const out: string[] = [];
  let para: string[] = [];
  let list = null as { tag: 'ul' | 'ol'; items: string[] } | null;
  const flush = () => {
    if (para.length) out.push(`<p>${inline(para.join(' '))}</p>`);
    if (list) out.push(`<${list.tag}>${list.items.map((i) => `<li>${inline(i)}</li>`).join('')}</${list.tag}>`);
    para = [];
    list = null;
  };
  const lines = md.replace(/\r\n?/g, '\n').split('\n');
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (/^\s*```/.test(line)) {
      flush();
      const code: string[] = [];
      for (i++; i < lines.length && !/^\s*```/.test(lines[i]); i++) code.push(lines[i]);
      out.push(`<pre><code>${escape(code.join('\n'))}</code></pre>`);
      continue;
    }
    if (!line.trim()) {
      flush();
      continue;
    }
    const heading = /^(#{1,6})\s+(.*)$/.exec(line);
    if (heading) {
      flush();
      // The title of the note is the heading of the page: these start below it.
      const n = Math.min(heading[1].length + 2, 5);
      out.push(`<h${n}>${inline(heading[2])}</h${n}>`);
      continue;
    }
    const item = /^\s*([-*]|\d+\.)\s+(.*)$/.exec(line);
    if (item) {
      const tag = item[1] === '-' || item[1] === '*' ? 'ul' : 'ol';
      if (para.length || (list && list.tag !== tag)) flush();
      list ??= { tag, items: [] };
      list.items.push(item[2]);
      continue;
    }
    if (list) flush();
    para.push(line.trim());
  }
  flush();
  return out.join('');
}

/**
 * The names a note speaks of, in the HTML that markdown() built: those of `links` become links, those of `dead` are struck.
 * Whole words only, as the server reads them; neither a tag nor the text of a link is touched.
 */
export function markNames(html: string, links: ReadonlyMap<string, string>, dead: ReadonlySet<string>): string {
  if (!links.size && !dead.size) return html;
  let inLink = false;
  return html.replace(/<[^>]*>|&#?\w+;|[^<&\s/\\,;:!?()[\]{}'"«»’|=+*`]+/g, (token) => {
    if (token[0] === '<') {
      if (/^<\/?a\b/.test(token)) inLink = token[1] !== '/';
      return token;
    }
    if (inLink || token[0] === '&') return token;
    const known = (w: string) => links.has(w) || dead.has(w);
    const name = known(token) ? token : token.replace(/[._-]+$/, '');
    const rest = token.slice(name.length);
    if (dead.has(name)) return `<s class="name">${name}</s>${rest}`;
    const href = links.get(name);
    return href === undefined ? token : `<a class="name" href="${escape(href)}">${name}</a>${rest}`;
  });
}
