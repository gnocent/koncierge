<script lang="ts">
  // The channel chosen, on the right: its state, what it is set to, its trial, the shape of its message, its headers and its cap.
  // A super administrator writes (the page does, and says what came of it); the others read.
  import { untrack } from 'svelte';
  import Blocks, { type Choice } from '../../../components/Blocks.svelte';
  import Info from '../../../components/Info.svelte';
  import ChannelTemplate from '../../../components/alerts/ChannelTemplate.svelte';
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import { api, ApiError, type ChannelTrial, type ChannelType } from '../../../lib/api';
  import { CAP_MAX, CHANNEL_TYPES, TEMPLATE_START, capChoices, capValid, type ChannelEntry } from '../../../lib/channels';
  import { duration, timeOfDay } from '../../../lib/format';
  import { t, type Key } from '../../../lib/i18n';
  import { href } from '../../../lib/router.svelte';
  import type { Channel, Screen } from './read';
  import { backWords, every, nameOf, stateShort, type Words } from './top';

  interface Props {
    screen: Screen;
    channel: Channel;
    words: Words;
    canWrite: boolean;
    canTry: boolean;
    busy: boolean;
    /** Writes a change of the channel; false when it was refused. */
    onset: (change: Partial<ChannelEntry>) => Promise<boolean>;
  }
  let { screen, channel: c, words, canWrite, canTry, busy, onset }: Props = $props();

  const s = $derived(c.setting);
  const webhook = $derived(s.kind === 'webhook');
  const read = $derived(c.kind !== 'unread');
  const at = (ms: number) => (new Date(ms).toDateString() === new Date(screen.at).toDateString() ? words.hour(ms) : words.day(ms));
  const reason = (r?: string) => t(`al.reason.${r || 'other'}` as Key);

  type Row = { label: string; value: string | number; tone?: 'ok' | 'warn' | 'bad'; testid?: string; whole?: boolean };
  const rows = $derived.by(() => {
    const out: Row[] = [];
    const row = (label: Key, value: string | number, more: Partial<Row> = {}) => out.push({ label: t(label), value, ...more });
    // A channel that sends again is not down: its state says when it came back, then what it gave up, then its last message.
    const back = c.kind === 'restarted';
    const failing = back ? undefined : c.out?.failing;
    row('chan.d.state', back ? backWords(c, screen, words) : stateShort(c, screen, words), { tone: c.tone === 'mute' ? undefined : c.tone, testid: 'channel-state', whole: true });
    if (failing) {
      row('chan.d.since', at(failing.since), { tone: 'bad', testid: 'channel-failing' });
      row('chan.d.cause', reason(failing.reason), { tone: 'bad', whole: true });
      row('chan.d.waiting', c.waiting ?? t('chan.d.notRead'), { tone: c.waiting ? 'bad' : undefined });
      if (c.givenUp) row('chan.d.givenUp', c.givenUp, { tone: 'bad' });
      if (failing.next) row('chan.d.next', at(failing.next));
    } else {
      if (back && c.lost) row('chan.d.lost', c.lost, { tone: 'warn', testid: 'channel-lost' });
      if (back && c.givenUp) row('chan.d.givenUp', c.givenUp, { tone: 'warn' });
      if (read) row('chan.d.last', c.last ? t(new Date(c.last).toDateString() === new Date(screen.at).toDateString() ? 'chan.d.lastAt' : 'chan.d.lastOn', { at: at(c.last) }) : t('chan.d.never'));
    }
    if (c.lost && !back) row('chan.d.lost', c.lost, { tone: 'bad', testid: 'channel-lost' });
    if (c.refused) row('chan.d.refused', c.refused, { tone: 'warn' });
    row('chan.d.by', webhook ? t(`al.ch.type.${s.type || 'generic'}` as Key) : t('chan.d.mail'));
    row('chan.d.to', s.destination, { testid: 'channel-dest' });
    row('chan.d.min', t(`events.severity.${s.min_severity}` as Key), { testid: 'channel-min-read' });
    row('chan.d.every', every(s.reminder_ms, words), { testid: 'channel-every-read' });
    if (!canWrite) out.push({ label: t('al.ch.cap'), value: s.max_per_hour || t('chan.col.noLimit'), testid: 'channel-cap-read' });
    if (s.capped) row('chan.d.held', t(s.capped.n === 1 ? 'al.ch.capped1' : 'al.ch.capped', { n: s.capped.n, at: timeOfDay(s.capped.until) }), { testid: 'channel-capped', whole: true });
    return out;
  });

  // The trials sent from here, by channel: each replaces the last one the server keeps.
  let trials = $state<Record<string, { at: number; res?: ChannelTrial; gone?: boolean }>>({});
  const trial = $derived(trials[c.id]);
  async function send(id: string) {
    trials[id] = { at: Date.now() };
    try {
      trials[id] = { at: Date.now(), res: await api.channelTest(id) };
    } catch (e) {
      trials[id] = { at: Date.now(), gone: e instanceof ApiError && e.status === 404, res: { ok: false, duration_ms: 0, reason: 'other' } };
    }
  }
  const kept = $derived(c.out?.last_trial);

  // The type Gabarit chosen with no template saved: the editor opens, nothing is sent until a valid one is saved.
  let editing = $state<Record<string, boolean>>({});
  let open = $state<Record<string, boolean>>({});
  const type = $derived<ChannelType>(editing[c.id] ? 'template' : s.type || 'generic');
  const types: Choice<ChannelType>[] = $derived(CHANNEL_TYPES.map((v) => ({ value: v, text: t(`al.ch.type.${v}` as Key) })));
  function pickType(v: ChannelType) {
    editing[c.id] = v === 'template' && !s.template;
    if (editing[c.id]) open[c.id] = true;
    else void onset({ type: v });
  }
  async function saveTemplate(id: string, template: string) {
    if (await onset({ type: 'template', template })) editing[id] = false;
  }

  // The cap: the steps, the value set when it is none of them, and "Autre…" which opens the field to type one.
  const OTHER = -1;
  let typing = $state<Record<string, string | undefined>>({});
  const caps: Choice<number>[] = $derived([...capChoices(s.max_per_hour).map((n) => ({ value: n, text: n === 0 ? t('al.ch.cap.none') : String(n) })), { value: OTHER, text: t('al.ch.cap.other') }]);
  const typed = $derived(typing[c.id]);
  // An empty field is not a cap: it would read as 0, which removes it.
  const typedOk = $derived(typed != null && String(typed).trim() !== '' && capValid(Number(typed)));
  function pickCap(v: number) {
    typing[c.id] = v === OTHER ? String(s.max_per_hour || '') : undefined;
    if (v !== OTHER) void onset({ max_per_hour: v });
  }
  function setCap(e: SubmitEvent) {
    e.preventDefault();
    if (!typedOk) return;
    void onset({ max_per_hour: Number(typed) });
    typing[c.id] = undefined;
  }

  // What a webhook carries, on an example of the server: its route is closed to whoever is not super administrator.
  let example = $state<{ id: string; text?: { title: string; lines: string[] } } | null>(null);
  $effect(() => {
    const id = c.id;
    const of = s.type || 'generic';
    const template = of === 'template' ? s.template : undefined;
    if (!webhook || !canWrite) return;
    let left = false;
    untrack(() => api.channelPreview(of, template)).then(
      (r) => !left && (example = { id, text: r.text }),
      () => !left && (example = { id }),
    );
    return () => (left = true);
  });
  const paper = $derived(example?.id === c.id ? example : null);
</script>

{#snippet below()}
  <div class="more">
    {#if webhook}
      <div class="seen" data-testid="channel-paper">
        {#if canWrite}
          <span class="tag">{t('chan.d.example')}</span>
          {#if paper?.text}
            {#if paper.text.title}<b>{paper.text.title}</b>{/if}
            {#each paper.text.lines as line, i (i)}<span>{line}</span>{/each}
          {:else if paper}
            <span class="muted">{t('chan.d.exampleUnread')}</span>
          {/if}
        {:else if c.lastReceived}
          <span class="tag">{t('chan.d.received')}</span><b>{c.lastReceived}</b>
        {:else}
          <span class="muted">{read ? t('chan.d.nothing') : t('chan.state.unread')}</span>
        {/if}
      </div>
    {/if}

    {#if canTry}
      <p><button type="button" class="act" onclick={() => send(c.id)} disabled={!!trial && !trial.res} data-testid="channel-try">{trial && !trial.res ? t('al.ch.try.busy') : t('al.ch.try')}</button></p>
    {/if}
    {#if trial?.res}
      <p class="res" class:ko={!trial.res.ok} data-testid="channel-result" data-ok={trial.res.ok}>
        {#if trial.gone}{t('al.ch.try.no')}
        {:else if trial.res.ok}{t('al.ch.try.ok', { at: timeOfDay(trial.at), d: duration(trial.res.duration_ms), detail: trial.res.detail ? ` (${trial.res.detail})` : '' })}
        {:else}{t('al.ch.try.ko', { at: timeOfDay(trial.at), why: reason(trial.res.reason), detail: trial.res.detail ? ` (${trial.res.detail})` : '' })}{/if}
      </p>
    {:else if read}
      <p class="res" class:ko={kept && !kept.ok} data-testid="channel-last-trial">
        {#if !kept}{t('chan.d.noTry')}{:else if kept.ok}{t('chan.d.tried', { d: words.day(kept.at) })}{:else}{t('chan.d.refusedTry', { d: words.day(kept.at), why: reason(kept.reason) })}{/if}
      </p>
    {/if}

    {#if canWrite}
      <div class="field">
        <Blocks label={t('al.ch.cap')} choices={caps} value={typed !== undefined ? OTHER : s.max_per_hour} onchange={pickCap} name={`channel-cap-${c.id}`} />
        <Info text={t('al.ch.cap.tip')} />
        {#if typed !== undefined}
          <form onsubmit={setCap}>
            <input type="number" min="0" max={CAP_MAX} bind:value={typing[c.id]} aria-label={t('al.ch.cap.value')} data-testid="channel-cap-input" />
            <button type="submit" disabled={busy || !typedOk} data-testid="channel-cap-set">{t('al.ch.cap.set')}</button>
            {#if typed == null || String(typed).trim() === ''}<span class="muted" data-testid="channel-cap-empty">{t('al.ch.cap.empty')}</span>{/if}
          </form>
        {/if}
      </div>
    {/if}

    {#if webhook}
      <div class="field">
        {#if canWrite}
          <Blocks label={t('al.ch.type')} choices={types} value={type} onchange={pickType} name={`channel-type-${c.id}`} />
        {:else}
          <span class="muted">{t('al.ch.type')}</span> <b data-testid="channel-type-read">{t(`al.ch.type.${s.type || 'generic'}` as Key)}</b>
          {#if s.type === 'template'}<span class="muted" data-testid="channel-template-read">{t('al.ch.tpl.read')}</span>{/if}
        {/if}
        <Info text={t('al.ch.type.tip')} />
      </div>
      <div class="field" data-testid="channel-headers">
        <span class="muted">{t('al.ch.headers')}</span>
        <b class="mono">{s.header_names?.length ? s.header_names.join(', ') : t('al.ch.headers.none')}</b>
        <Info text={t('al.ch.headers.tip')} />
        {#if canWrite && s.header_files}
          {#each Object.entries(s.header_files) as [name, path] (name)}
            <span class="muted" data-testid="channel-header-file">{t('al.ch.headers.file', { name, path })}</span>
          {/each}
        {/if}
      </div>
      {#if canWrite}
        <details bind:open={open[c.id]}>
          <summary>{t('chan.d.shape')}</summary>
          {#key c.id}
            <ChannelTemplate channel={c.id} {type} template={s.template || TEMPLATE_START} {busy} onsave={(x) => saveTemplate(c.id, x)} />
          {/key}
        </details>
      {/if}
    {/if}
  </div>
{/snippet}

<ObjectDetail icon={webhook ? 'plug' : 'mail'} title={nameOf(c, words)} {rows} {below} links={[{ href: href('/courriers', { ch: c.id }), more: t('xway.sentHere'), testid: 'channel-sent' }]} />

<style>
  .more {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    margin-bottom: var(--s3);
    font-size: var(--t2);
    min-width: 0;
  }
  p {
    margin: 0;
  }
  /* The lines of a template keep their indent. */
  .seen span {
    white-space: pre-wrap;
  }
  .seen b,
  .seen span:not(.tag) {
    display: -webkit-box;
    -webkit-box-orient: vertical;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    overflow: hidden;
  }
  .seen {
    display: grid;
    gap: var(--s1);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-left: 4px solid var(--accent);
    border-radius: var(--r2);
    background: var(--surface);
    overflow-wrap: anywhere;
  }
  .tag {
    color: var(--muted);
  }
  .res {
    line-height: 1.35;
  }
  .res.ko {
    color: var(--bad-ink);
  }
  .field {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
    overflow-wrap: anywhere;
  }
  .field form {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .field input {
    width: 6rem;
  }
  summary {
    cursor: pointer;
    margin-bottom: var(--s2);
  }
</style>
