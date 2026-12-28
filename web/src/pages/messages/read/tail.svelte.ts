// What is written on the topic, as it is written: a reading like the others, asked for and journaled, that stops by itself after
// 10 minutes. The newest message comes first and a hundred are kept; what the screen cannot follow is counted.
import { api, MASKING_UNAVAILABLE, type Message } from '../../../lib/api';
import { t } from '../../../lib/i18n';
import type { ReadRequest } from '../../../lib/messages/reader.svelte';

const KEPT = 100;

export class Tail {
  /** Lire was clicked, and what came is still shown. */
  started = $state(false);
  running = $state(false);
  /** The server opened the stream; until then the screen says it is connecting. */
  opened = $state(false);
  rows = $state.raw<Message[]>([]);
  read = $state(0);
  skipped = $state(0);
  /** Messages that passed the filters, among the ones read. */
  passed = $state(0);
  unreadable = $state(0);
  /** The display is held: the reading goes on, what arrives is counted and not drawn. */
  frozen = $state(false);
  held = $state(0);
  /** Why it stopped by itself. */
  ended = $state('');
  private stream: EventSource | null = null;

  start(r: ReadRequest) {
    this.clear();
    this.started = this.running = true;
    const url = api.tailUrl(r.cluster, r.name, r.key, r.value, r.header, r.field, r.partition === 'all' ? undefined : r.partition, r.where, r.decoded, r.keyAs, r.valueAs, r.schemaContext);
    const stream = (this.stream = new EventSource(url));
    stream.onopen = () => (this.opened = true);
    stream.onmessage = (e) => {
      const m = this.parsed<Message>(e.data);
      if (!m) return;
      if (this.frozen) this.held++;
      else this.rows = [m, ...this.rows].slice(0, KEPT);
    };
    stream.addEventListener('stats', (e) => {
      const s = this.parsed<{ read: number; passed?: number; skipped: number }>((e as MessageEvent).data);
      if (!s) return;
      this.read = s.read;
      this.passed = s.passed ?? s.read;
      this.skipped = s.skipped;
    });
    stream.addEventListener('end', (e) => {
      const s = this.parsed<{ reason: string; error?: string }>((e as MessageEvent).data) ?? { reason: 'error', error: '' };
      // What the tail showed was masked by the rules of before: it does not go on under the rules of after.
      this.ended = s.reason === 'time' ? t('tail.over') : s.reason === 'masking_changed' ? t('tail.masking') : s.reason === 'session_ended' ? t('tail.session') : t('common.error', { msg: s.error ?? '' });
      this.stop();
    });
    // Closed by the server or the network: left open, it would start over.
    stream.onerror = () => {
      if (this.stream !== stream) return;
      this.stop();
      const lost = t('tail.lost');
      this.ended = lost;
      if (!this.opened)
        void whyNotOpened(url).then((why) => {
          if (!this.running && this.ended === lost) this.ended = why;
        });
    };
  }

  private parsed<T>(data: string): T | null {
    try {
      return JSON.parse(data) as T;
    } catch {
      this.unreadable++;
      return null;
    }
  }

  freeze() {
    this.frozen = !this.frozen;
    this.held = 0;
  }

  /** « Arrêter »: what was shown stays. */
  stop() {
    this.stream?.close();
    this.stream = null;
    this.running = false;
  }

  clear() {
    this.stop();
    this.started = this.frozen = this.opened = false;
    this.rows = [];
    this.read = this.skipped = this.passed = this.unreadable = this.held = 0;
    this.ended = '';
  }
}

/** An EventSource does not read the body of a refusal: when it fails before it ever opened, one request says why. */
async function whyNotOpened(url: string): Promise<string> {
  try {
    const res = await fetch(url, { credentials: 'same-origin', headers: { Accept: 'text/event-stream' } });
    const closed = res.status === 503 && (await res.json().catch(() => null))?.code === MASKING_UNAVAILABLE;
    if (res.status === 429) return t('tail.busy');
    if (!res.ok) return closed ? t('masking.closed') : t('tail.lost');
    void res.body?.cancel();
  } catch {
    /* the network: the same sentence as any interruption */
  }
  return t('tail.lost');
}
