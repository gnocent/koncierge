<script lang="ts">
  // The groups that read a topic, side by side: how far behind each one is, in
  // messages and in time, whether it reads, with how many members. One of them
  // is the reference, the least behind at first; then what to do with the
  // others: erase their positions on the topic, set them where the reference
  // stands, or pass the reading of the reference to another group. Each way is
  // an action of offsets that exists, with its preview, its confirmation and
  // its journal; Kafka changes no group that has members, which the preview
  // says. Aligning is off when there is nothing to align, and no way is then
  // chosen for the user: keeping one group only erases positions.
  import { api, type ActionBody, type TopicReader } from '../lib/api';
  import { catchView } from '../lib/catchup';
  import { behindWords, windowHelp } from '../lib/flow';
  import { duration, num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { activityOf } from '../lib/lag';
  import { alignOff } from '../lib/topicAlign';
  import { tip } from '../lib/tip';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks from './Blocks.svelte';
  import NamePicker from './NamePicker.svelte';

  let { cluster, topic, onclose }: { cluster: string; topic: string; onclose: () => void } = $props();

  // The groups a transfer may go to, every one of the cluster.
  const TARGETS = 10_000;
  // Past this many readers, a filter; past that many, the first ones only.
  const FILTER = 8;
  const SHOWN = 200;

  type Mode = 'keep' | 'align' | 'transfer';

  let readers = $state.raw<TopicReader[] | null>(null);
  let failed = $state('');
  let chosen = $state<string | null>(null);
  let spread = $state.raw<{ spread_ms?: number; undated_readers?: number }>({});
  let taken = $state<Mode | null>(null);
  let target = $state('');
  let erase = $state(false);
  let groups = $state.raw<{ name: string; members?: number; active?: string }[]>([]);
  let q = $state('');

  $effect(() => {
    const ctrl = new AbortController();
    api
      .topicReaders(cluster, topic, undefined, ctrl.signal)
      .then((r) => {
        spread = r;
        readers = r.items ?? [];
      })
      .catch((e) => {
        if (!ctrl.signal.aborted) failed = (e as Error).message;
      });
    api
      .groups(cluster, { limit: TARGETS, offset: 0 }, ctrl.signal)
      .then((r) => (groups = (r.items ?? []).map((g) => ({ name: g.name, members: g.members, active: g.active }))))
      .catch(() => {});
    return () => ctrl.abort();
  });

  // The least behind first; a group without a position cannot be the reference.
  const sorted = $derived(
    [...(readers ?? [])].sort((a, b) => (a.lag ?? Number.MAX_SAFE_INTEGER) - (b.lag ?? Number.MAX_SAFE_INTEGER) || a.group.localeCompare(b.group)),
  );
  const placed = $derived(sorted.filter((g) => g.lag !== undefined));
  const ref = $derived(chosen && placed.some((g) => g.group === chosen) ? chosen : (placed[0]?.group ?? null));
  // The others, those with a position on the topic: the only ones there is something to change on.
  const others = $derived(placed.filter((g) => g.group !== ref).map((g) => g.group));
  const found = $derived(q ? sorted.filter((g) => g.group.toLowerCase().includes(q.toLowerCase())) : sorted);
  // Marked active: with members, or, for a group that assigns its partitions itself, committing.
  const busy = $derived(groups.filter((g) => (g.members ?? 0) > 0 || g.active === 'active').map((g) => g.name));

  const off = $derived(alignOff(placed.length, spread.spread_ms, spread.undated_readers));
  const mode = $derived(taken ?? (off ? null : 'align'));

  const request = $derived.by((): ActionBody | null => {
    if (!ref || !mode) return null;
    if (mode === 'transfer') return target && target !== ref ? { kind: 'offsets.transfer', group: target, source: ref, topic, ...(erase ? { erase } : {}) } : null;
    if (!others.length) return null;
    if (mode === 'keep') return { kind: 'offsets.delete', groups: others, topics: [topic] };
    return { kind: 'offsets.align', groups: others, source: ref, topics: [topic] };
  });

  // What each way changes and what it does not, in one sentence.
  const help = $derived.by(() => {
    if (!ref) return t('align.nobody', { topic });
    if (mode === 'transfer') return t('action.help.transfer', { group: ref, topic });
    if (off === 'alone') return t('align.alone', { ref, topic });
    if (!mode) return t(`align.help.${off === 'close' ? 'close' : 'unknown'}`, { topic });
    const vars = { ref, topic, groups: tn('flow.groupCount', others.length) };
    return t(mode === 'keep' ? 'align.help.keep' : 'align.help.align', vars);
  });
  const label = $derived(t(mode === 'keep' ? 'align.confirm.keep' : mode === 'align' ? 'align.confirm.align' : 'action.confirm.transfer'));
  const choices = $derived(
    (['keep', 'align', 'transfer'] as const).map((v) => {
      const shut = v === 'align' ? off : v === 'keep' && off === 'alone' ? off : null;
      const text = v === 'transfer' ? t('align.mode.transfer') : t(`align.mode.${v}`, { ref: ref ?? '…' });
      return { value: v, text, off: !!shut, why: shut ? t(`align.why.${shut}`) : undefined };
    }),
  );

  /** How far behind, in messages. */
  function lagWords(g: TopicReader): string {
    if (g.lag === undefined) return t('consumers.noPosition');
    return g.lag === 0 ? t('flow.upToDate') : tn('align.lag', g.lag);
  }

  /** Its lag in time: the true one when known, bounded, else the estimate (the lag over the speed it reads at); nothing more for a group up to date. */
  function timeWords(g: TopicReader): string {
    if (g.lag === 0) return '';
    if (g.behind) return behindWords(g.behind);
    if (g.delay === undefined) return '';
    return g.delay === 0 ? t('flow.upToDate') : duration(Math.max(1, g.delay) * 1000);
  }

  /** When it catches up, in a word: nothing for a group up to date, or whose speed is not measured. */
  function catchOf(g: TopicReader): string {
    const v = g.lag === 0 ? undefined : catchView(g.catchup, 'flux');
    return v && v.word !== '—' ? v.word : '';
  }

  const catchHelp = (g: TopicReader) => {
    const v = catchView(g.catchup, 'flux');
    return [t('col.catchup'), v?.base || v?.note, windowHelp('flux')].filter(Boolean).join('\n');
  };

  const stateWords = (g: TopicReader) => {
    if (g.coordination === 'manual') {
      const a = activityOf(g);
      return a === 'active' ? t('align.active') : a === 'stopped' ? t('align.stopped') : t(a === 'unknown' ? 'group.manual.badge.unknown' : 'activity.notJudged');
    }
    return g.members > 0 ? `${t('align.active')} · ${tn('align.members', g.members)}` : t('align.stopped');
  };
</script>

<ActionPanel {cluster} title={t('align.title', { topic })} {request} {label} {help} {onclose}>
  <div class="refs" data-testid="align-refs">
    <div class="top">
      <span class="title">{t('align.ref')}</span>
      {#if (readers?.length ?? 0) > FILTER}
        <input type="search" autocomplete="off" spellcheck="false" placeholder={t('names.filter')} aria-label={t('names.filter')} bind:value={q} data-testid="align-refs-filter" />
      {/if}
      <span class="spacer"></span>
      {#if readers}<span class="count">{tn('flow.groupCount', readers.length)}</span>{/if}
    </div>
    {#if failed}
      <p class="banner warn">{t('common.error', { msg: failed })}</p>
    {:else if !readers}
      <p class="muted loading">{t('common.loading')}</p>
    {:else if !readers.length}
      <p class="muted" data-testid="align-none">{t('topic.noReader')}</p>
    {:else}
      <div class="grid" role="group" aria-label={t('align.ref')}>
        {#each found.slice(0, SHOWN) as g (g.group)}
          <button
            type="button"
            class="ref"
            class:active={activityOf(g) === 'active'}
            aria-pressed={g.group === ref}
            disabled={g.lag === undefined}
            onclick={() => (chosen = g.group)}
            data-testid={`align-ref-${g.group}`}
            data-lag={g.lag ?? ''}
            data-active={activityOf(g) === 'active'}
          >
            <span class="name">{g.group}</span>
            <span class="lag">{lagWords(g)}</span>
            {#if timeWords(g)}<span class="delay" use:tip={t('consumers.delay')}>{timeWords(g)}</span>{/if}
            {#if catchOf(g)}<span class="delay" data-testid={`align-catchup-${g.group}`} use:tip={catchHelp(g)}>{catchOf(g)}</span>{/if}
            <span class="state">{stateWords(g)} <span class="kafka">{g.state}</span></span>
          </button>
        {:else}
          <p class="muted">{t('names.nothing')}</p>
        {/each}
      </div>
      {#if found.length > SHOWN}<p class="muted more">{t('names.more', { n: num(found.length - SHOWN) })}</p>{/if}
    {/if}
  </div>

  {#if ref}
    <Blocks label={t('align.mode')} {choices} value={mode} onchange={(v: Mode) => (taken = v)} name="align-mode" />
    {#if mode === 'transfer'}
      <NamePicker title={t('action.transfer.to')} names={groups.map((g) => g.name).filter((n) => n !== ref)} picked={target ? [target] : []} onchange={(v) => (target = v[0] ?? '')} single free marked={new Set(busy)} markWord={t('action.transfer.active')} name="align-target" />
      <p class="note">{t('action.transfer.stopped')}</p>
      <label class="check"><input type="checkbox" bind:checked={erase} data-testid="align-erase" /> {t('action.transfer.erase', { group: ref })}</label>
    {:else if mode && others.length}
      <p class="note" data-testid="align-others">{t('align.others', { groups: others.slice(0, 12).join(', ') + (others.length > 12 ? ` ${tn('issue.others', others.length - 12)}` : '') })}</p>
    {/if}
  {/if}
</ActionPanel>

<style>
  .refs {
    flex: 1 1 100%;
    min-width: 0;
  }
  .top {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .top input {
    width: 16rem;
    font-size: var(--t1);
    color: var(--text);
  }
  .count {
    font-variant-numeric: tabular-nums;
    color: var(--text);
    font-weight: 500;
  }
  .grid {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
    max-height: 16rem;
    overflow-y: auto;
  }
  /* A group each, what it reads of the topic under its name. */
  .ref {
    display: grid;
    justify-items: start;
    gap: 0;
    min-width: 11rem;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    font-size: var(--t1);
    font-weight: 400;
    text-align: left;
    background: var(--surface);
    border-color: var(--border-strong);
    font-variant-numeric: tabular-nums;
  }
  .ref[aria-pressed='true'] {
    color: var(--pick-ink);
    background: var(--pick-bg);
    border-color: var(--pick-border);
    box-shadow: var(--pick-shadow);
  }
  .ref:disabled {
    opacity: 0.5;
    cursor: not-allowed;
  }
  .name {
    font-size: var(--t1);
    font-weight: 600;
    word-break: break-all;
  }
  .lag {
    font-weight: 500;
  }
  .delay,
  .state {
    color: var(--muted);
  }
  .ref[aria-pressed='true'] .delay,
  .ref[aria-pressed='true'] .state {
    color: inherit;
    opacity: 0.85;
  }
  .kafka {
    font-size: var(--t1);
  }
  .note,
  .more {
    flex: 1 1 100%;
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
</style>
