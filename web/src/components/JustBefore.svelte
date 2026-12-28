<script lang="ts">
  // « Juste avant » (v33, lot D4a, step 33), full width, at the head of the Activity tab: what stood on the object, next to it and elsewhere in
  // the minutes before a date. Time and distance only: it says what is close in time, never that one thing caused another.
  import { untrack } from 'svelte';
  import { api, type ChronicleAnswer, type ChronicleBefore, type ChronicleItem, type ChronicleKind } from '../lib/api';
  import { Poll } from '../lib/poll.svelte';
  import { markKind, MARK_COLOURS } from '../lib/marks';
  import { layout, type Entry } from '../lib/ribbon';
  import { eventLabel } from '../lib/events';
  import { activityHref } from '../lib/marksLinks';
  import { dateTime, duration, timeOfDay } from '../lib/format';
  import { t, tn, tk, type Key, type PluralKey } from '../lib/i18n';
  import { reloadMarks } from '../lib/marksRead.svelte';
  import { reloadRails } from './TimeRail.svelte';
  import ChronicleNotes from './ChronicleNotes.svelte';
  import ActivityItem from './ActivityItem.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';

  let { cluster, kind, name, before, refresh = 0, onchanged }: { cluster: string; kind: ChronicleKind; name: string; /** The date, ms. */ before: number; /** Changes when the page read again what the section shows. */ refresh?: number; onchanged?: () => void } = $props();

  /** Two dots closer than this are a pile (the mock-up: under 36 px). */
  const PILE = 36;
  type Back = '30m' | '2h' | '24h';
  const BACKS: Back[] = ['30m', '2h', '24h'];
  let back = $state<Back>('30m');
  let answer = $state.raw<ChronicleAnswer | null>(null);
  let failed = $state(false);
  let again = $state(0);
  let width = $state(0);
  let open = $state<Entry[] | null>(null);
  const poll = new Poll();

  // One reading per date and window; no repeat (the date is a date, not now).
  $effect(() => {
    const [c, k, n, b, w] = [cluster, kind, name, before, back];
    void again;
    void refresh;
    untrack(() => {
      answer = null;
      failed = false;
      open = null;
      poll.reset();
      poll.start(
        async (signal) => {
          try {
            const r = await api.chronicle(c, { kind: k, name: n, before: b, back: w, near: 'near' }, signal);
            if (signal.aborted) return;
            answer = r;
          } catch {
            if (!signal.aborted) failed = true;
          }
        },
        false,
        60_000,
      );
    });
    return () => poll.stop();
  });

  const b = $derived<ChronicleBefore | undefined>(answer?.before);
  const worded = (what: 'on' | 'this') => {
    const k = kind === 'topic' || kind === 'group' || kind === 'cluster' ? kind : 'other';
    return t(`before.${what}.${k}` as Key, { name });
  };
  const isSelf = (i: ChronicleItem) => i.object.kind === kind && i.object.name === name;
  const lo = $derived(b ? b.at - b.back : 0);
  const x = (ms: number) => (b && b.back > 0 ? Math.min(width, Math.max(0, ((ms - lo) / b.back) * width)) : 0);
  const entries = (items: ChronicleItem[], prefix: string): Entry[] =>
    items
      .flatMap((it, i) => {
        const k = markKind(it);
        return k ? [{ key: `${prefix}:${it.key ?? [it.source, it.week, it.ref ?? `#${i}`].filter((x) => x !== undefined && x !== '').join(':')}`, kind: k, item: it, at: it.ts, from: it.ts_lo && it.ts_lo < it.ts ? it.ts_lo : 0 } satisfies Entry] : [];
      })
      .sort((p, q) => p.at - q.at || (p.key < q.key ? -1 : 1));
  const late = $derived(b?.late ?? []);
  const selfEntries = $derived(entries([...(b?.self ?? []), ...late.filter(isSelf)], 'self'));
  // The ACL that cover the object are counted apart: a campaign of them must not read as a hundred changes of the object.
  const aclN = $derived(selfEntries.filter((e) => e.item.covers).length);
  const nearEntries = $derived(entries([...(b?.near ?? []), ...late.filter((i) => !isSelf(i))], 'near'));
  const selfLay = $derived(layout(selfEntries, x, PILE));
  const nearLay = $derived(layout(nearEntries, x, PILE));
  const elsewhere = $derived(Object.entries(b?.elsewhere ?? {}).sort((p, q) => q[1] - p[1] || (p[0] < q[0] ? -1 : 1)));
  const elsewhereN = $derived(elsewhere.reduce((s, [, n]) => s + n, 0));
  const total = $derived(selfEntries.length + nearEntries.length + elsewhereN);
  // « 3 topics, 3 brokers »: the neighbours by kind of object.
  const KINDS = ['broker', 'topic', 'group', 'connector', 'schema', 'team', 'cluster'];
  // What an annotation, an operation or a job is, said in the words of the marks; an event, in those of the events.
  const elseLabel = (k: string) => tk(`event.${k}`, {}, tk(`marks.kind.${k}`, {}, t('marks.kind.change')));
  const nearWords = $derived.by(() => {
    const per = new Map<string, Set<string>>();
    for (const e of nearEntries) per.set(e.item.object.kind, (per.get(e.item.object.kind) ?? new Set()).add(e.item.object.name));
    return [...per].map(([k, s]) => (KINDS.includes(k) ? tn(`act.kind.${k}` as PluralKey, s.size) : `${s.size} ${k}`)).join(', ');
  });
  const ticks = $derived(b ? [3, 2, 1].map((i) => (b.back * i) / 3) : []);
  const scale = (ms: number) => (ms < 3_600_000 ? t('before.scale', { n: Math.round(ms / 60_000) }) : t('before.scale.long', { d: duration(ms) }));
  const first = $derived(b?.gaps?.[0]);
  const none = $derived(!!b && total === 0);
  // An annotation removed or moved from a card: this section, the marks of the page and the rail read again.
  const changed = () => {
    again++;
    reloadMarks();
    reloadRails();
    onchanged?.();
  };
  const picked = $derived(open?.[0]?.key ?? '');
  const href = $derived(activityHref(cluster, kind, name));
  const choices = $derived<Choice<Back>[]>(BACKS.map((v) => ({ value: v, text: t(`before.back.${v}` as Key) })));
</script>

{#snippet row(label: string, sub: string, lay: ReturnType<typeof layout>, id: string)}
  <div class="lane" data-testid={`jb-lane-${id}`}>
    <span class="head"><b>{label}</b>{#if sub}<span class="muted small">{sub}</span>{/if}</span>
    <div class="track">
      {#each b?.gaps ?? [] as g, i (i)}<span class="gap" style:left="{x(g.ts_lo && g.ts_lo < g.ts ? g.ts_lo : g.ts)}px" style:width="{Math.max(2, x(g.ts) - x(g.ts_lo && g.ts_lo < g.ts ? g.ts_lo : g.ts))}px"></span>{/each}
      {#each lay.spans as s (s.entry.key)}
        <button class="span" class:on={picked === s.entry.key} style:left="{s.x0}px" style:width="{Math.max(6, s.x1 - s.x0)}px" style:--c={MARK_COLOURS[s.entry.kind]} data-testid="jb-span" data-kind={s.entry.kind} data-count="1" aria-label={t(`marks.kind.${s.entry.kind}` as Key)} onclick={() => (open = [s.entry])}></button>
      {/each}
      {#each lay.piles as p (p.entries[0].key)}
        <button class="dot" class:on={p.entries.some((e) => e.key === picked)} style:left="{p.x}px" style:--c={MARK_COLOURS[p.entries[0].kind]} data-testid="jb-pile" data-kind={p.entries[0].kind} data-count={p.entries.length} aria-label={p.entries.length > 1 ? `${p.entries.length}` : t(`marks.kind.${p.entries[0].kind}` as Key)} onclick={() => (open = p.entries)}>{#if p.entries.length > 1}{p.entries.length}{/if}</button>
      {/each}
    </div>
  </div>
{/snippet}

<section class="jb" data-testid="just-before" aria-label={t('before.title')}>
  {#if failed || poll.status === 'failed'}
    <div class="co" role="status" data-testid="jb-error"><b>{t('before.error.title')}</b><p>{t('before.error.body')}</p><button onclick={() => again++} data-testid="jb-retry">{t('before.retry')}</button></div>
  {:else if b}
    <h3>{t('before.title')}</h3>
    <p class="muted small" data-testid="jb-sub">{t('before.sub', { back: t(`before.back.${back}` as Key), at: timeOfDay(b.at) })}</p>
    <ChronicleNotes {answer} prefix="jb" />
    {#if first}
      <div class="co" role="status" data-testid="jb-partial"><b>{t('before.partial.title')}</b><p>{t('before.partial.body', { from: timeOfDay(first.ts_lo && first.ts_lo < first.ts ? first.ts_lo : first.ts), to: timeOfDay(first.ts) })}</p></div>
    {/if}
    {#if none}
      <p data-testid="jb-empty">{t('before.empty', { back: t(`before.back.${back}` as Key), at: timeOfDay(b.at) })}</p>
      {#if b.older}<p data-testid="jb-last">{t('before.last', { what: worded('this'), at: dateTime(b.older.ts), type: eventLabel(b.older.type ?? '') })}</p>{/if}
      <p class="muted" data-testid="jb-blind">{t('before.blind')}</p>
    {:else}
      <p data-testid="jb-head">{t('before.head', { back: t(`before.back.${back}` as Key), n: tn('before.count', total), m: selfEntries.length - aclN, what: worded('this') })}</p>
      <div class="rib">
        <div class="axis">
          <span class="head"></span>
          <div class="track" bind:clientWidth={width}>
            {#each ticks as ms, i (i)}<span class="tick" style:left="{x(b.at - ms)}px">{scale(ms)}</span>{/each}
            <span class="tick now" style:left="{width}px">{timeOfDay(b.at)}</span>
          </div>
        </div>
        {@render row(t('before.self', { what: worded('on') }), '', selfLay, 'self')}
        {@render row(t('before.near'), nearWords, nearLay, 'near')}
        <div class="lane" data-testid="jb-lane-elsewhere">
          <span class="head"><b>{t('before.elsewhere')}</b></span>
          <div class="chips">
            {#each elsewhere as [type, n] (type)}<span class="chip" data-testid="jb-elsewhere">{elseLabel(type)} {n}</span>{:else}<span class="muted">0</span>{/each}
          </div>
        </div>
      </div>
      <!-- No key: two changes of one source may have the same date. -->
      {#each late as l}
        {#if l.ts_lo && l.ts_lo < l.ts}<p class="muted small" data-testid="jb-interval">{t('before.interval', { from: timeOfDay(l.ts_lo), to: timeOfDay(l.ts), late: duration(Math.max(0, l.ts - b.at)), at: timeOfDay(b.at) })}</p>{/if}
      {/each}
      {#if aclN}<p class="muted small" data-testid="jb-acl">{t('before.acl', { what: worded('this'), n: aclN })}</p>{/if}
      {#if open}<ActivityItem entries={open} {cluster} gestures={answer?.gestures !== false} onclose={() => (open = null)} onchanged={changed} />{/if}
    {/if}
    <div class="bar">
      <Blocks label={t('before.back')} {choices} value={back} onchange={(v) => (back = v)} name="jb-back" />
      <a class="xl" {href} data-testid="jb-activity">{t('before.activity', { what: t(`before.of.${kind === 'topic' || kind === 'group' || kind === 'cluster' ? kind : 'other'}` as Key) })} <span class="ext">↗</span></a>
    </div>
  {:else}
    <p class="muted" data-testid="jb-loading">{t('before.loading')}</p>
  {/if}
</section>

<style>
  .jb {
    /* In a narrow column (the detail of a sheet) the name of a lane takes its own line: its track keeps the whole width. */
    container-type: inline-size;
    display: grid;
    gap: var(--s2);
    padding: var(--s3) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
  }
  h3,
  p {
    margin: 0;
  }
  .co {
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
  }
  .rib {
    display: grid;
    gap: var(--s2);
  }
  .axis,
  .lane {
    display: grid;
    grid-template-columns: 13rem minmax(0, 1fr);
    gap: var(--s3);
    align-items: center;
  }
  .head {
    display: grid;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .track {
    position: relative;
    height: 2rem;
    border-bottom: 1px solid var(--border);
  }
  .axis .track {
    height: 1.1rem;
    border: 0;
  }
  .tick {
    position: absolute;
    font-size: var(--t1);
    color: var(--muted);
    transform: translateX(-50%);
  }
  .tick.now {
    transform: translateX(-100%);
    color: var(--text);
  }
  .dot,
  .span {
    position: absolute;
    top: 50%;
    padding: 0;
    border: 2px solid var(--surface);
    background: var(--c);
    color: #fff;
    cursor: pointer;
  }
  .dot {
    width: 1.4rem;
    height: 1.4rem;
    margin: calc(-1 * var(--s2)) 0 0 calc(-1 * var(--s2));
    border-radius: 50%;
    font-size: var(--t1);
    line-height: 1;
  }
  .span {
    height: 0.6rem;
    margin-top: calc(-1 * var(--s1));
    border-radius: var(--r1);
  }
  .on {
    outline: 2px solid var(--text);
  }
  .gap {
    position: absolute;
    top: 0;
    bottom: 0;
    background: repeating-linear-gradient(45deg, color-mix(in srgb, var(--muted) 35%, transparent) 0 2px, transparent 2px 6px);
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  .chip {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r2);
  }
  .bar {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s5);
    align-items: center;
  }
  .small {
    font-size: var(--t1);
  }
  @container (max-width: 34rem) {
    .axis,
    .lane {
      grid-template-columns: minmax(0, 1fr);
      gap: var(--s1);
    }
  }
</style>
