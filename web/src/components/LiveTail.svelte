<script lang="ts">
  // What is written on the topic, as it is written: a reading like the others,
  // asked for and journaled, that stops by itself. The newest message comes first
  // and the screen keeps a hundred; what a screen cannot follow is counted.
  import { api, MASKING_UNAVAILABLE, type Message } from '../lib/api';
  import { num } from '../lib/format';
  import { t } from '../lib/i18n';
  import Icon from './Icon.svelte';
  import MessageRow from './MessageRow.svelte';

  let { cluster, name, keyFilter, valueFilter, headerFilter, fieldFilter, decodedFilter = '', whereFilter = '', keyAsFilter = '', partition }: { cluster: string; name: string; keyFilter: string; valueFilter: string; headerFilter: string; fieldFilter: string; decodedFilter?: string; whereFilter?: string; keyAsFilter?: string; partition?: number } = $props();

  const KEPT = 100;

  let stream: EventSource | null = null;
  let running = $state(false);
  // The server has opened the stream: before, the button says that the connection is being made, not that there is something to stop.
  let connected = $state(false);
  let rows = $state.raw<Message[]>([]);
  let read = $state(0);
  let skipped = $state(0);
  // Messages that passed the filters, among the ones read.
  let passed = $state(0);
  // The display is held: the reading goes on, what arrives is counted and not drawn.
  let frozen = $state(false);
  let held = $state(0);
  // Messages that could not be read (not JSON): skipped, the flow goes on.
  let unreadable = $state(0);
  let ended = $state('');
  let opened = $state<string | null>(null);

  const id = (m: Message) => `${m.partition}:${m.offset}`;

  function stop() {
    stream?.close();
    stream = null;
    running = connected = false;
  }

  /** An EventSource does not read the body of a refusal: when it fails before it ever opened, one request says whether the masking rules are not in force (503 masking_unavailable), the only refusal that has a sentence of its own. */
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

  function start() {
    stop();
    rows = [];
    read = skipped = passed = held = unreadable = 0;
    frozen = false;
    ended = '';
    running = true;
    const url = api.tailUrl(cluster, name, keyFilter, valueFilter, headerFilter, fieldFilter, partition, whereFilter, decodedFilter, keyAsFilter);
    stream = new EventSource(url);
    let opened = false;
    stream.onopen = () => (opened = connected = true);
    stream.onmessage = (e) => {
      let m: Message;
      try {
        m = JSON.parse(e.data) as Message;
      } catch {
        unreadable++;
        return;
      }
      if (frozen) held++;
      else rows = [m, ...rows].slice(0, KEPT);
    };
    stream.addEventListener('stats', (e) => {
      let s: { read: number; passed?: number; skipped: number };
      try {
        s = JSON.parse((e as MessageEvent).data);
      } catch {
        unreadable++;
        return;
      }
      read = s.read;
      passed = s.passed ?? s.read;
      skipped = s.skipped;
    });
    stream.addEventListener('end', (e) => {
      let s: { reason: string; error?: string };
      try {
        s = JSON.parse((e as MessageEvent).data);
      } catch {
        s = { reason: 'error' };
      }
      // The masking changed: what the tail showed was masked by the rules of before, and it does not go on under the rules of after.
      ended = s.reason === 'time' ? t('tail.over') : s.reason === 'masking_changed' ? t('tail.masking') : s.reason === 'session_ended' ? t('tail.session') : t('common.error', { msg: s.error ?? '' });
      stop();
    });
    // Closed by the server or the network: left open, it would start over.
    stream.onerror = () => {
      const was = running;
      stop();
      if (!was) return;
      const lost = t('tail.lost');
      ended = lost;
      // Not replaced if the tail was started again meanwhile.
      if (!opened)
        void whyNotOpened(url).then((why) => {
          if (!running && ended === lost) ended = why;
        });
    };
  }

  /** Starts the tail (the form's « Suivre en continu » does), over the one that goes on if there is one: the filters may have changed. */
  export function begin() {
    start();
  }

  $effect(() => stop);
</script>

<div class="tail">
  <button class="live" aria-pressed={running} onclick={() => (running ? stop() : start())} data-testid="tail-toggle">
    <Icon name={running ? 'pause' : 'play'} size={14} />
    {running ? (connected ? t('tail.stop') : t('tail.connecting')) : t('tail.start')}
  </button>
  {#if running}
    <button aria-pressed={frozen} onclick={() => ((frozen = !frozen), (held = 0))} data-testid="tail-freeze">{t(frozen ? 'tail.unfreeze' : 'tail.freeze')}</button>
  {/if}
  {#if running || read}
    <span class="muted small" data-testid="tail-stats">{t('tail.stats', { read: num(read), skipped: num(skipped) })}{passed !== read ? ` · ${t('tail.passed', { n: num(passed) })}` : ''}</span>
  {/if}
  {#if unreadable > 0}<span class="muted small" data-testid="tail-unreadable">{t('tail.unreadable', { n: num(unreadable) })}</span>{/if}
  {#if frozen}<span class="muted small" data-testid="tail-frozen">{t('tail.frozen', { n: num(held) })}</span>{/if}
  {#if ended}<span class="muted small" data-testid="tail-ended">{ended}</span>{/if}
</div>

{#if rows.length}
  <ol data-testid="tail">
    {#each rows as m (id(m))}
      <MessageRow message={m} {cluster} topic={name} rawOff={!m.raw} open={opened === id(m)} ontoggle={() => (opened = opened === id(m) ? null : id(m))} />
    {/each}
  </ol>
{/if}

<style>
  .tail {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-bottom: var(--s1);
  }
  .live {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
  ol {
    margin: 0 0 var(--s2);
    padding: 0;
    list-style: none;
  }
</style>
