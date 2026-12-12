<script lang="ts">
  // The messages of a partition around where the group stands: those already processed, the blocking one (the one at the position of
  // the group), and those the jump would cross. A click on a message, or Previous and Next, moves the arrival of the jump to it (that
  // message included); "last processed + blocking" sets those two apart and opens their reading, without skipping anything. The reading
  // starts on a click, goes to the audit trail like any other reading of messages, and is bare: the size and the key, never the value.
  import { untrack } from 'svelte';
  import { errorText } from '../lib/actions';
  import { api, type Message } from '../lib/api';
  import { bytes, num, timeOfDay } from '../lib/format';
  import { t } from '../lib/i18n';

  let {
    cluster,
    topic,
    partition,
    position,
    arrival,
    zone,
    onselect,
    readHref,
  }: {
    cluster: string;
    topic: string;
    partition: number;
    /** Where the group stands: the offset of the blocking message. */
    position: number;
    /** The offset of the last message the jump crosses, that one included. */
    arrival: number;
    /** From the position, how many messages the suspect zone covers (the group reads them again after a restart), or none. */
    zone?: number;
    onselect: (offset: number) => void;
    /** The address of the reading of messages around an offset, for the link of the two messages. */
    readHref: (q: { around: number; before: number; after: number }) => string;
  } = $props();

  const BEFORE = 4;
  const AFTER_MIN = 7;
  const AFTER_MAX = 60;
  const SETTLE_MS = 400;
  // Reading messages is a reading of the contents of the topic, which goes to the audit trail: it starts on a click, never on its own (a link that
  // carries a plan opens this panel without reading anything), and it is bare, with no value and no header.
  let started = $state(false);
  // The last offset the arrival asks to see, once the typing stopped, and the last offset read: the window is read again only when the arrival
  // leaves what is read, never on each keystroke.
  const wanted = $derived(Math.min(position + AFTER_MAX, Math.max(position + AFTER_MIN, arrival + 3)));
  let settled = $state(0);
  $effect(() => {
    const w = wanted;
    if (!started) return;
    const timer = setTimeout(() => (settled = w), SETTLE_MS);
    return () => clearTimeout(timer);
  });
  let items = $state.raw<Message[]>([]);
  let failure = $state('');
  let loading = $state(false);
  let readTo = $state(-1);
  let readKey = '';
  function start() {
    settled = wanted;
    started = true;
  }
  $effect(() => {
    if (!started) return;
    const [name, p, around, to] = [topic, partition, position, settled];
    const key = `${name}/${p}/${around}`;
    // What is read already covers the window asked: nothing is read again.
    if (untrack(() => key === readKey && to <= readTo)) return;
    const ctrl = new AbortController();
    untrack(() => (loading = true));
    api
      .messages(cluster, name, { partition: p, around, before: BEFORE, after: to - around, limit: BEFORE + (to - around) + 1, bare: true }, ctrl.signal)
      .then((page) => {
        items = page.items ?? [];
        failure = '';
        readKey = key;
        readTo = to;
      })
      .catch((e) => {
        if (!ctrl.signal.aborted) failure = errorText(e);
      })
      .finally(() => {
        if (!ctrl.signal.aborted) loading = false;
      });
    return () => ctrl.abort();
  });

  const last = $derived(items.length ? Math.max(...items.map((m) => m.offset)) : position);
  // A message much bigger than the others of the window is the first suspect.
  const usual = $derived.by(() => {
    const sizes = items.map((m) => m.value.size).sort((a, b) => a - b);
    return sizes.length ? sizes[Math.floor(sizes.length / 2)] : 0;
  });
  const big = (m: Message) => usual > 0 && m.value.size >= Math.max(usual * 5, usual + 4096);
  const move = (by: number) => onselect(Math.min(Math.max(arrival + by, position), Math.max(last, position)));
  let pair = $state(false);
  const mark = (o: number) => (o === position - 1 ? 'last' : o === position ? 'blocking' : '');
  const zoneEnd = $derived(zone ? position + zone - 1 : -1);
</script>

<section class="ribbon" aria-label={t('action.ribbon.title')} data-testid="skip-ribbon">
  <h3>{t('action.ribbon.title')}</h3>
  <p class="note">{t('action.ribbon.help', { partition: String(partition) })}</p>
  {#if !started}
    <p>
      <button type="button" onclick={start} data-testid="skip-ribbon-read">{t('action.ribbon.read')}</button>
      <span class="muted small" data-testid="skip-ribbon-journal">{t('action.ribbon.journal')}</span>
    </p>
  {:else}
    <p class="muted small" data-testid="skip-ribbon-journal">{t('action.ribbon.journal')}</p>
    <div class="tools">
      <button type="button" disabled={arrival <= position} onclick={() => move(-1)} data-testid="skip-prev">{t('action.ribbon.prev')}</button>
      <button type="button" disabled={arrival >= last} onclick={() => move(1)} data-testid="skip-next">{t('action.ribbon.next')}</button>
      <button type="button" class:on={pair} aria-pressed={pair} onclick={() => (pair = !pair)} data-testid="skip-pair">{t('action.ribbon.pair')}</button>
      {#if pair}
        <a href={readHref({ around: position, before: 1, after: 0 })} data-testid="skip-pair-read">{t('action.ribbon.pairRead')} ↗</a>
      {/if}
    </div>
    {#if failure}
      <p class="banner warn" role="alert" data-testid="skip-ribbon-error">{failure}</p>
    {:else if loading && !items.length}
      <p class="muted loading">{t('common.loading')}</p>
    {:else if !items.length}
      <p class="muted" data-testid="skip-ribbon-empty">{t('action.ribbon.empty')}</p>
    {:else}
      <ol class="msgs">
        {#each items as m (m.offset)}
          {@const own = mark(m.offset)}
          <li>
            <button
              type="button"
              class="msg"
              class:done={m.offset < position}
              class:block={m.offset === position}
              class:skip={m.offset >= position && m.offset <= arrival}
              class:zone={m.offset >= position && m.offset <= zoneEnd}
              class:pair={pair && (own === 'last' || own === 'blocking')}
              disabled={m.offset < position}
              onclick={() => onselect(m.offset)}
              data-testid="skip-msg"
              data-offset={m.offset}
              data-skipped={m.offset >= position && m.offset <= arrival}
              data-suspect={m.offset >= position && m.offset <= zoneEnd}>
              <span class="mono off">{num(m.offset)}</span>
              <span class="mono small">{timeOfDay(m.timestamp, true)}</span>
              <span class="small">{bytes(m.value.size)}</span>
              <span class="mono small mkey">{m.key.text}</span>
              {#if own === 'last'}<span class="tag">{t('action.ribbon.last')}</span>{/if}
              {#if own === 'blocking'}<span class="tag bad">{t('action.ribbon.blocking')}</span>{/if}
              {#if big(m)}<span class="tag warn" data-testid="skip-big">{t('action.ribbon.big')}</span>{/if}
              {#if m.offset === arrival}<span class="tag arrival">{t('action.ribbon.arrival')}</span>{/if}
            </button>
          </li>
        {/each}
      </ol>
      <p class="key" aria-hidden="true">
        <span><i class="done"></i>{t('action.ribbon.done')}</span>
        <span><i class="block"></i>{t('action.ribbon.blocking')}</span>
        <span><i class="skip"></i>{t('action.ribbon.skipped')}</span>
        {#if zone}<span><i class="zone"></i>{t('action.ribbon.zone')}</span>{/if}
      </p>
    {/if}
  {/if}
</section>

<style>
  .ribbon {
    flex: 1 1 100%;
    min-width: 0;
    display: grid;
    gap: var(--s1);
  }
  h3 {
    margin: 0;
    font-size: var(--t2);
  }
  .note {
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .tools {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    align-items: center;
  }
  .tools .on {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .msgs {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
  }
  .msg {
    width: 100%;
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    align-items: baseline;
    text-align: left;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--tile-border);
    border-left-width: 4px;
    border-radius: var(--r1);
    background: var(--panel);
    color: var(--text);
    cursor: pointer;
    font-family: inherit; font-size: inherit; font-weight: inherit; line-height: inherit;
    font-size: var(--t1);
  }
  .msg:disabled {
    cursor: default;
    opacity: 1;
  }
  .msg.done {
    border-left-color: var(--ok, #2e9e5b);
  }
  .msg.block {
    border-left-color: var(--bad, #c0392b);
  }
  .msg.skip {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 22%, transparent) 0 4px, transparent 4px 8px);
  }
  .msg.zone:not(.skip) {
    background: color-mix(in srgb, var(--warn) 14%, transparent);
  }
  .msg.pair {
    outline: 2px solid var(--accent);
  }
  .off {
    min-width: 6rem;
  }
  .mkey {
    color: var(--muted);
    max-width: 14rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .tag {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border: 1px solid var(--tile-border);
    border-radius: 999px;
  }
  .tag.bad {
    color: var(--bad, #c0392b);
    border-color: currentColor;
  }
  .tag.warn {
    color: var(--warn-ink);
    border-color: currentColor;
  }
  .tag.arrival {
    color: var(--accent);
    border-color: currentColor;
  }
  p.key {
    margin: 0;
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s3);
    font-size: var(--t1);
    color: var(--muted);
    max-width: none;
  }
  p.key span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  p.key i {
    display: inline-block;
    width: 0.9rem;
    height: 0.7rem;
    border: 1px solid var(--tile-border);
    border-left-width: 4px;
  }
  p.key i.done {
    border-left-color: var(--ok, #2e9e5b);
  }
  p.key i.block {
    border-left-color: var(--bad, #c0392b);
  }
  p.key i.skip {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 30%, transparent) 0 4px, transparent 4px 8px);
  }
  p.key i.zone {
    background: color-mix(in srgb, var(--warn) 14%, transparent);
  }
</style>
