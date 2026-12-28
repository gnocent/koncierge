<script lang="ts">
  // The table of the list of the Streams applications: one line each, what is wrong first. A click chooses the application, its name opens it.
  import Broken from '../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import Pic from '../../components/group/draw/DrawPicto.svelte';
  import type { StreamItem } from '../../lib/api/ecosystem';
  import { bytes } from '../../lib/format';
  import { lateLevel } from '../../lib/groupFacts';
  import { count, DASH, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { enc } from '../../lib/router.svelte';
  import { recoveryShare } from '../../lib/streams';
  import { backRange } from '../../lib/streamsBack';
  import { keptWhy, lagBubble, quiet, wrongs } from './facts';
  import { instancesOf } from './instances';
  import { sorted, type Col } from './table';

  let { stale = false, items, now, chosen, asked = null, onpick, open }: { /** The application the address chooses: a second click opens it. */ asked?: string | null; /** The reading or its pass is old: nothing is said green. */ stale?: boolean; items: StreamItem[]; now: number; chosen: string | null; onpick: (name: string) => void; open: (path: string) => string } = $props();

  let sort = $state<Col>('wrong');
  let down = $state(true);
  let width = $state(1100);
  const rows = $derived(sorted(items, sort, down));
  const narrow = $derived(width < 1100);

  const stopped = (a: StreamItem) => a.state === 'Empty' || a.state === 'Dead';
  const back = (a: StreamItem) => (stopped(a) ? DASH : a.back ? backRange(a.back, t('streams.back.to')) : t('streams.back.unknown'));
  // For the guard of the identifiers, which does not read them in `rowAttrs`: testid: 'stream-table-row'.
  // The first column is drawn by `name`, the others by their snippet.
  const CELLS: Partial<Record<Col, Column<StreamItem>['cell']>> = { wrong: wrongCell, topics: topicsCell, steps: stepsCell, states: statesCell, kept: keptCell, back: backCell, instances: instancesCell, lag: lagCell, oldest: oldestCell };
  const columns = $derived(
    (
      [
        ['app', false], ['wrong', false], ['topics', true], ['steps', true], ['states', true], ['kept', true], ['back', true], ['instances', true], ['lag', true], ['oldest', true],
      ] as const
    ).map(([id, num]): Column<StreamItem> => ({ id, label: t(`slist.col.${id}`), sort: id, num, fold: id === 'app' || id === 'wrong' ? undefined : true, text: () => '', cell: CELLS[id] })),
  );
</script>

{#snippet name(a: StreamItem)}
  <span class="app">
    <svg width="16" height="16" aria-hidden="true"><Pic name="streams" x={0} y={0} size={16} /></svg>
    <a class="name" class:narrow href={open(enc(a.name))} title={a.name} data-testid="stream-table-open"><Broken text={a.name} /></a>
    {#if a.confidence === 'probable'}<span class="muted">{t('slist.probable')}</span>{/if}
  </span>
{/snippet}

{#snippet wrongCell(a: StreamItem)}
  {@const all = wrongs(a, now, { t, tn })}
  {#if all.length}
    <span class="said" class:narrow class:bad={all[0].level === 'bad'} title={all.map((w) => w.text).join('\n')}>{narrow ? all[0].short : all[0].text}</span>
    {#if all.length > 1}<span class="muted">+{all.length - 1}</span>{/if}
  {:else}
    {@const q = quiet([a], stale)}
    {#if q === 'clean'}<span class="ok">{t('slist.nothing')}</span>
    {:else}<span class="muted">{q === 'unjudged' ? t('slist.unjudged') : DASH}</span>{/if}
  {/if}
{/snippet}
{#snippet topicsCell(a: StreamItem)}<span title={a.sources.join('\n')}>{a.sources.length}</span>{/snippet}
{#snippet stepsCell(a: StreamItem)}{a.steps.length ? t('slist.atLeast', { n: a.steps.length }) : DASH}{/snippet}
{#snippet statesCell(a: StreamItem)}{a.steps.reduce((n, s) => n + s.stores.length, 0)}{/snippet}
{#snippet keptCell(a: StreamItem)}<span title={keptWhy(a, { t, tn })}>{a.kept_total != null ? bytes(a.kept_total) : DASH}</span>{/snippet}
{#snippet backCell(a: StreamItem)}
  {@const share = stopped(a) ? undefined : recoveryShare(a)}
  <span data-testid="stream-table-back" title={stopped(a) ? t('streams.back.stopped') : undefined}>{back(a)}</span>
  {#if share !== undefined}<span class="muted" data-testid="stream-table-recovery" data-share={share.toFixed(2)}>{Math.round(share * 100)} %</span>{/if}
{/snippet}
{#snippet instancesCell(a: StreamItem)}
  {@const i = instancesOf(a)}
  <span data-testid="stream-table-inst">{#if i.here === null}{DASH}{:else}<b class:bad={!i.here} class:warn={!!i.here && i.before !== null && !i.old}>{i.here}</b>{#if i.before !== null}<span class="muted">&nbsp;{t('slist.inst.of', { n: '', m: i.before }).trim()}</span>{/if}{/if}</span>
{/snippet}
{#snippet lagCell(a: StreamItem)}
  {@const tone = lateLevel(a.behind_ms)}
  <span class:bad={tone === 'bad'} class:warn={tone === 'warn'} title={lagBubble(a, { t, tn })}>{a.lag_known ? count(a.lag) : DASH}</span>
{/snippet}
{#snippet oldestCell(a: StreamItem)}
  {@const tone = lateLevel(a.behind_ms)}
  {#if a.behind_ms != null && a.behind_ms >= 60_000}<b class:bad={tone === 'bad'} class:warn={tone === 'warn'}>{span(a.behind_ms / 1000)}</b>
  {:else}{a.behind_ms != null || (a.lag_known && a.lag === 0) ? t('slist.upToDate') : DASH}{/if}
{/snippet}

<div class="streams-table" bind:clientWidth={width}>
  <DataTable
    columns={columns}
    {rows}
    cle={(a) => a.name}
    {name}
    {sort}
    {down}
    onsort={(k, d) => ((sort = k as Col), (down = d))}
    testid="streams-table"
    rowAttrs={(a) => ({ 'data-testid': 'stream-table-row', 'data-app': a.name, 'data-confidence': a.confidence, 'data-state': a.state })}
    choisi={chosen ?? undefined}
    zoom={asked ? { key: asked, name: asked, open: true } : undefined}
    onchoisi={onpick}
  />
</div>

<style>
  .streams-table :global(table.data.dense th),
  .streams-table :global(table.data.dense td) {
    padding: var(--s1) var(--s2);
    font-size: var(--t2);
    white-space: nowrap;
  }
  .streams-table :global(table.data.dense th) {
    font-size: var(--t1);
  }
  .app {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  /* A phone holds the name and what is wrong, whole. */
  @media (max-width: 700px) {
    .streams-table :global(table.data.dense td) {
      white-space: normal;
    }
    .app {
      flex-wrap: wrap;
    }
    .name {
      max-width: 9rem;
    }
  }
  svg {
    flex: none;
  }
  /* A name of a hundred characters keeps its line: cut, the whole of it in the bubble. */
  .name,
  .said {
    display: inline-block;
    max-width: 16rem;
    overflow: hidden;
    text-overflow: ellipsis;
    vertical-align: bottom;
    font-weight: 600;
  }
  .said {
    max-width: 22rem;
    font-weight: 400;
  }
  /* The line chooses, the name stays a way in: it reads as a name, not as a link. */
  .name {
    color: var(--text);
  }
  .name.narrow {
    max-width: 12rem;
  }
  .said.narrow {
    max-width: 13rem;
  }
  .muted {
    color: var(--muted);
  }
  .ok {
    color: var(--ok-ink);
  }
  .warn {
    color: var(--warn-ink);
  }
  .bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
</style>
