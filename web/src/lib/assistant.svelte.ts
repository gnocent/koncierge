// The chat panel: the conversation lives in this tab only (sessionStorage),
// and goes whole to the server with each question.
import { stream, ApiError } from './api';
import type { Chart } from './chart';
import { t } from './i18n';
import { endLive, onLive } from './dashboard.svelte';
import { boardPath, shouldOpen } from './dashboardPage';
import { prefs } from './prefs.svelte';
import { isScreen, router } from './router.svelte';
import { session } from './session.svelte';

export interface Step {
  tool: string;
  args?: Record<string, unknown>;
  ok: boolean;
  error?: string;
}

export interface ChatMessage {
  role: 'user' | 'assistant';
  content: string;
  steps?: Step[];
  /** The model that answered: its name, and its label for the person. */
  model?: string;
  label?: string;
  /** The charts the server placed in the answer, in the order of their markers, and those it left out. */
  charts?: Chart[];
  omitted?: number;
  /** On a question: why it got no answer (an error, or the answer stopped). Kept with the conversation, never sent to the server. */
  failed?: string;
}

interface ChatAnswer {
  reply: string;
  navigate?: string;
  steps: Step[];
  charts?: Chart[];
  charts_omitted?: number;
  rounds: number;
  model: string;
  label: string;
}

/** A line of an answer in the making. */
type ChatEvent =
  | { type: 'round' }
  | { type: 'text'; text: string }
  | { type: 'call'; tool: string }
  | { type: 'step'; step: Step; chart?: Chart; dashboard?: { scope: string; block: string; op: 'set' | 'move' | 'resize' | 'remove' | 'undo' } }
  | { type: 'done'; answer: ChatAnswer }
  | { type: 'error'; error: string };

/** An answer in the making: its text so far, the tool being called, those called. */
export interface Live {
  text: string;
  tool: string;
  steps: Step[];
  /** The kind of each chart a tool has deposited, by id: what the skeleton of its marker looks like. The values are not drawn before the answer is done. */
  kinds: Record<string, Chart['type']>;
}

const KEY = 'koncierge.assistant';
// The model chosen outlives the tab: a choice of the person, not of a conversation.
const MODEL = 'koncierge.assistant.model';
const HISTORY = 20;

function load(): { open: boolean; messages: ChatMessage[] } {
  try {
    const v = JSON.parse(sessionStorage.getItem(KEY) ?? '');
    if (Array.isArray(v.messages)) return { open: !!v.open, messages: v.messages };
  } catch {
    // nothing kept, or storage closed
  }
  return { open: false, messages: [] };
}

class Assistant {
  open = $state(false);
  messages = $state<ChatMessage[]>([]);
  busy = $state(false);
  error = $state('');
  /** The model that failed the last question, to offer it to another one. */
  failedModel = $state('');
  live = $state<Live | null>(null);
  /** The question being typed: kept when the block is folded, not persisted. */
  draft = $state('');
  /** The name of the model chosen; the default of the server when empty. */
  model = $state('');
  /** The answer on its way, to give up with the panel. */
  private ctrl: AbortController | null = null;

  constructor() {
    const kept = load();
    this.open = kept.open;
    this.messages = kept.messages;
    try {
      this.model = localStorage.getItem(MODEL) ?? '';
    } catch {
      // the default then
    }
  }

  /** The speech-to-text of the dictation is configured: the microphone is offered. */
  get dictation(): boolean {
    return session.info?.assistant?.dictation === true;
  }

  /** The models of the panel, the default first. */
  get models(): { name: string; label: string }[] {
    return session.info?.assistant?.models ?? [];
  }

  /** The model asked: the one chosen while it is still configured, else the default. */
  get chosen(): string {
    return this.models.some((m) => m.name === this.model) ? this.model : (this.models[0]?.name ?? '');
  }

  /** The label of the model asked, to offer the question to it again. */
  get chosenLabel(): string {
    return this.models.find((m) => m.name === this.chosen)?.label ?? this.chosen;
  }

  choose(name: string) {
    this.model = name;
    try {
      localStorage.setItem(MODEL, name);
    } catch {
      // chosen for this page only
    }
  }

  private save() {
    try {
      sessionStorage.setItem(KEY, JSON.stringify({ open: this.open, messages: this.messages }));
    } catch {
      // the conversation only lives in memory then
    }
  }

  toggle(open = !this.open) {
    this.open = open;
    this.save();
  }

  /** Stops the answer in the making: the server drops the call to the model with the request. */
  stop() {
    if (!this.ctrl) return;
    this.ctrl.abort();
    this.error = t('assistant.stopped');
    this.markFailed(this.error);
  }

  /** Puts the failure on the last question, or takes it off when empty. */
  private markFailed(failed: string) {
    const i = this.messages.map((m) => m.role).lastIndexOf('user');
    if (i < 0) return;
    this.messages = this.messages.map((m, j) => (j === i ? { ...m, failed: failed || undefined } : m));
  }

  reset() {
    this.ctrl?.abort();
    this.messages = [];
    this.error = '';
    this.save();
  }

  async send(text: string) {
    const content = text.trim();
    if (!content || this.busy) return;
    this.messages = [...this.messages, { role: 'user', content }];
    this.save();
    await this.ask(this.messages);
  }

  /** Asks the last question again, to the model chosen now, without the answers given since: a fair comparison. */
  async again() {
    if (this.busy) return;
    const last = this.messages.map((m) => m.role).lastIndexOf('user');
    if (last >= 0) await this.ask(this.messages.slice(0, last + 1));
  }

  /** Asks the model chosen with this history, and adds its answer to the conversation. */
  private async ask(history: ChatMessage[]) {
    this.error = '';
    this.failedModel = '';
    this.markFailed('');
    this.busy = true;
    this.live = { text: '', tool: '', steps: [], kinds: {} };
    const ctrl = new AbortController();
    this.ctrl = ctrl;
    let answer = null as ChatAnswer | null;
    let failed = '';
    let wroteBoard = false;
    try {
      const body = {
        messages: alternate(history).slice(-HISTORY).map((m) => ({ role: m.role, content: m.content })),
        page: location.pathname + location.search,
        tz: Intl.DateTimeFormat().resolvedOptions().timeZone,
        offset: -new Date().getTimezoneOffset(),
        lang: prefs.lang,
        stream: true,
        ...(this.chosen ? { model: this.chosen } : {}),
      };
      await stream('/assistant/chat', body, (v) => {
        const e = v as ChatEvent;
        const live = this.live;
        if (!live) return;
        if (e.type === 'round') live.text = ''; // what came before a call was a preamble
        else if (e.type === 'text') [live.text, live.tool] = [live.text + e.text, ''];
        else if (e.type === 'call') live.tool = e.tool;
        else if (e.type === 'step') {
          [live.steps, live.tool] = [[...live.steps, e.step], ''];
          if (e.chart) live.kinds[e.chart.id] = e.chart.type;
          if (e.dashboard) {
            wroteBoard = true;
            onLive(e.dashboard);
            // Show the board being written; the panel stays open over it.
            if (this.open && shouldOpen(location.pathname, e.dashboard.scope)) router.go(boardPath(e.dashboard.scope));
          }
        }
        else if (e.type === 'done') answer = e.answer;
        else if (e.type === 'error') failed = e.error;
      }, ctrl.signal);
      if (failed) throw new Error(failed);
      if (!answer) throw new Error(t('assistant.broken'));
      const a: ChatAnswer = answer;
      this.messages = [...this.messages, { role: 'assistant', content: a.reply || '…', steps: a.steps, model: a.model, label: a.label, charts: a.charts, omitted: a.charts_omitted }];
      // The screen the assistant opened, else the one link of the answer,
      // whatever its length: only a screen of Koncierge, and not the one
      // shown. The panel stays open over it; closed, nothing moves.
      const target = wroteBoard ? null : a.navigate ? internal(a.navigate) : onlyLink(a.reply);
      if (this.open && target && target !== location.pathname + location.search) router.go(target);
    } catch (err) {
      // Given up with the panel: nothing to say.
      if (!ctrl.signal.aborted) {
        this.error = err instanceof ApiError || err instanceof Error ? err.message : String(err);
        this.failedModel = this.chosen;
        this.markFailed(this.error);
      }
    } finally {
      if (this.ctrl === ctrl) this.ctrl = null;
      this.busy = false;
      this.live = null;
      if (wroteBoard) endLive();
      this.save();
    }
  }
}

export const assistant = new Assistant();

/**
 * The conversation as a model reads it: a question, then one answer. After
 * the same question put to several models, only the last answer is kept;
 * some models refuse two answers in a row.
 */
function alternate(history: ChatMessage[]): ChatMessage[] {
  return history.filter((m, i) => !(m.role === 'assistant' && history[i + 1]?.role === 'assistant'));
}

/** A part of an answer: Markdown as HTML, a chart, or the place of one that is not drawn yet. */
export type Segment = { kind: 'md'; html: string } | { kind: 'chart'; chart: Chart } | { kind: 'pending'; chart: Chart['type'] };

// A chart is designated by a marker alone on its line; one anywhere else is no marker the server kept. The forms
// near the marker are read as it is, as the server does (internal/assistant/chart.go): the keyword in English, an
// id of 1 to 16 characters, a closing bracket missing at the end of the line.
const marker = /^\s*\[\[(?:graphique|chart):([a-z0-9]{1,16})\]{0,2}\s*$/i;
const anyMarker = /\[\[(?:graphique|chart):(?:[^\]\n]*\]\]|[a-z0-9]{0,16}\]?)/gi;
// The end of a text written so far that is the start of a marker: it is not shown, whatever comes next.
const word = (w: string, rest = ''): string => (w ? `${w[0]}(?:${word(w.slice(1), rest)})?` : rest);
const markerStart = new RegExp(`\\[(?:\\[(?:${word('graphique', ':[^\\]\\n]*\\]?')}|${word('chart', ':[^\\]\\n]*\\]?')})?)?$`, 'i');

/**
 * An answer cut at its markers: the text between them rendered, each marker replaced by its chart. A
 * marker that names no chart of the answer leaves nothing, and a marker is never shown as written.
 * While the answer is written, `kinds` gives each marker its skeleton: the charts come with the end.
 */
export function segments(text: string, charts: Chart[] = [], kinds?: Record<string, Chart['type']>): Segment[] {
  const out: Segment[] = [];
  let md: string[] = [];
  const flush = () => {
    const html = render(md.join('\n'));
    if (html) out.push({ kind: 'md', html });
    md = [];
  };
  for (const line of (kinds ? text.replace(markerStart, '') : text).split('\n')) {
    const id = marker.exec(line)?.[1].toLowerCase();
    if (id === undefined) {
      md.push(line.replace(anyMarker, ''));
      continue;
    }
    const chart = charts.find((c) => c.id.toLowerCase() === id);
    if (!chart && !kinds) continue;
    flush();
    out.push(chart ? { kind: 'chart', chart } : { kind: 'pending', chart: kinds?.[id] ?? 'line' });
  }
  flush();
  return out;
}

const escapes: Record<string, string> = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };
const escape = (s: string) => s.replace(/[&<>"']/g, (c) => escapes[c]);

/** A link of an answer, kept only when it leads to a screen of Koncierge. */
export function internal(href: string): string | null {
  try {
    const u = new URL(href, location.origin);
    if (u.origin !== location.origin || u.pathname.startsWith('/api/')) return null;
    const path = u.pathname + u.search;
    // "/.//evil.example" keeps the origin but its path, "//evil.example",
    // would lead elsewhere: the path must resolve here again.
    if (path.startsWith('//') || path.includes('\\') || new URL(path, location.origin).origin !== location.origin) return null;
    // A link a model wrote itself, such as /c/x/topic/y, leads to no screen.
    if (!isScreen(u.pathname)) return null;
    return path;
  } catch {
    return null;
  }
}

/** The one screen of Koncierge an answer links to, null when it links to none or to several. */
function onlyLink(md: string): string | null {
  const found = new Set<string>();
  for (const m of md.matchAll(/\[[^\]]+\]\(\s*([^)\s]+)\s*\)/g)) {
    const target = internal(m[1]);
    if (target) found.add(target);
  }
  return found.size === 1 ? [...found][0] : null;
}

function inline(s: string): string {
  // Escaped first: an answer may repeat names written by third parties.
  let out = escape(s);
  // Some models put spaces inside the parentheses: ]( /c/x ).
  out = out.replace(/\[([^\]]+)\]\(\s*([^)\s]+)\s*\)/g, (whole, label: string, href: string) => {
    const target = internal(href.replace(/&amp;/g, '&'));
    return target ? `<a href="${escape(target)}">${label}</a>` : label;
  });
  out = out.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>');
  out = out.replace(/`([^`]+)`/g, '<code>$1</code>');
  return out;
}

// The line under the head of a table: |---|:---:|.
const separator = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;

/** The cells of a row of a table, the pipes at its ends set aside. */
function cells(line: string): string[] {
  const s = line.trim().replace(/^\|/, '').replace(/\|$/, '');
  return s.split('|').map((c) => c.trim());
}

/** The Markdown of an answer as HTML: paragraphs, lists, tables, code, bold, and links to the screens only. */
export function render(md: string): string {
  const blocks: string[] = [];
  let list: string[] = [];
  const flush = () => {
    if (list.length) blocks.push(`<ul>${list.map((i) => `<li>${inline(i)}</li>`).join('')}</ul>`);
    list = [];
  };
  const lines = md.split('\n').map((l) => l.trimEnd());
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    // A block of code, in a fixed font, as it is.
    if (line.trim().startsWith('```')) {
      flush();
      const code: string[] = [];
      for (i++; i < lines.length && !lines[i].trim().startsWith('```'); i++) code.push(lines[i]);
      blocks.push(`<pre><code>${escape(code.join('\n'))}</code></pre>`);
      continue;
    }
    // A table: a head, its separator, then the rows that follow.
    if (line.includes('|') && i + 1 < lines.length && separator.test(lines[i + 1])) {
      flush();
      const head = cells(line);
      const align = cells(lines[i + 1]).map((c) => (c.startsWith(':') && c.endsWith(':') ? 'center' : c.endsWith(':') ? 'right' : ''));
      const style = (j: number) => (align[j] ? ` style="text-align:${align[j]}"` : '');
      const rows: string[] = [];
      for (i += 2; i < lines.length && lines[i].includes('|') && lines[i].trim(); i++) {
        const row = cells(lines[i]);
        rows.push(`<tr>${head.map((_, j) => `<td${style(j)}>${inline(row[j] ?? '')}</td>`).join('')}</tr>`);
      }
      i--;
      blocks.push(`<div class="table"><table><thead><tr>${head.map((h, j) => `<th${style(j)}>${inline(h)}</th>`).join('')}</tr></thead><tbody>${rows.join('')}</tbody></table></div>`);
      continue;
    }
    const item = /^\s*(?:[-*]|\d+\.)\s+(.*)$/.exec(line);
    if (item) {
      list.push(item[1]);
      continue;
    }
    flush();
    if (!line.trim()) continue;
    const heading = /^#{1,6}\s+(.*)$/.exec(line);
    blocks.push(heading ? `<p><strong>${inline(heading[1])}</strong></p>` : `<p>${inline(line)}</p>`);
  }
  flush();
  return blocks.join('');
}
