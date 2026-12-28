<script lang="ts">
  // Who reads the messages shown: at the left of the rail (`rail`), in the piece « lus par » of the sentence (`panel`), and under the
  // chosen message (`message`). Those that wait are large, the others are squares.
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import type { Message, ReadBy } from '../../../lib/api/messages';
  import type { TopicLog } from '../../../lib/api/messages';
  import { num, shortTime } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import type { Frame } from './frame';
  import { hasRead } from './facts';
  import { enc, href, router } from '../../../lib/router.svelte';
  import type { again } from '../../../lib/again.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import { tip } from '../../../lib/tip';
  import { boxesOf, cellsOf, groupsOf, isLate, waitingAt, worstOf, type Group } from './readers';

  let { mode, by, items, frame, message, onat, cluster = '', log, ag }: {
    mode: 'rail' | 'panel' | 'message';
    by: ReadBy;
    items: Message[];
    frame?: Frame;
    message?: Message;
    /** The panel: the partitions of the topic and where each consumer group stands on them. */
    cluster?: string;
    log?: TopicLog | null;
    /** « Lire où il en est »: at the position of the group. */
    onat?: (partition: number, offset: number) => void;
    /** The rail: the clicks on a consumer group (see lib/again.svelte.ts). */
    ag?: ReturnType<typeof again>;
  } = $props();
  const chosen = $derived(router.query.get('lu'));

  const groups = $derived(groupsOf(by, items, log?.partitions));
  const width = $derived(frame?.narrow ? 160 : 174);
  const boxes = $derived(frame ? boxesOf(groups, { top: frame.top, bottom: frame.bottom, width }) : []);
  const untold = $derived(by.groups_total - groups.length);

  const partsOf = (g: Group) => (g.parts.length > 3 ? tn('mread.readers.lateParts', g.parts.length, { n: num(g.parts.length) }) : t('mread.readers.late', { list: g.parts.map((p) => `p${p}`).join(', ') }));
  const said = (g: Group) =>
    g.state === 'done' ? t('mread.readers.allRead') : g.state === 'unknown' ? t('mread.readers.unknown') : tn(isLate(g) ? 'mread.readers.unread' : 'mread.readers.fresh', g.unread, { n: num(g.unread) });
  const bubble = (g: Group) => `${g.group}, ${said(g)}`;

  /** The groups drawn with their boxes; the others are names. */
  const DRAWN = 6;
  /** Past this many partitions, only those that are not read to the end have a box, this many at most. */
  const BOXES = 48;
  const rows = $derived(
    mode !== 'panel'
      ? []
      : groups.slice(0, DRAWN).map((g) => {
          const c = cellsOf(log?.partitions ?? [], g.group, log?.offsets_at);
          const open = c.cells.length > BOXES ? c.cells.filter((x) => x.state !== 'done') : c.cells;
          const worst = worstOf(c.cells);
          const state = worst === 'bad' || worst === 'warn' ? worst : g.state;
          return { g, c, state, at: waitingAt(log?.partitions ?? [], g.group), shown: open.slice(0, BOXES), more: open.length - Math.min(open.length, BOXES) };
        }),
  );
  const rest = $derived(groups.slice(DRAWN));
  function waits({ g, c, state }: { g: Group; c: ReturnType<typeof cellsOf>; state: Group['state'] }): string {
    if (!c.unread) return said(g);
    const n = tn('mread.readers.unread', c.unread, { n: num(c.unread) });
    return c.since !== null && (state === 'bad' || state === 'warn') ? t('mread.readers.since', { what: n, time: shortTime(c.since) }) : n;
  }

  // For the chosen message: those that have not read it first.
  const seen = $derived.by(() => {
    if (!message) return [];
    const of = groups.map((g) => ({ g, read: hasRead(by, by.groups.indexOf(g.group), message) }));
    const rank = (r: boolean | null) => (r === false ? 0 : r === null ? 1 : 2);
    return of.sort((a, b) => rank(a.read) - rank(b.read));
  });
  const known = $derived(seen.filter((s) => s.read !== null));
  const done = $derived(known.filter((s) => s.read));

  // The ribbons: a group that waits goes down to the hour of its oldest message not read.
  const ribbon = (y: number, to: number) => {
    const a = 14 + width;
    const b = frame!.x.rail0;
    return `M${a} ${y}C${(a + b) / 2} ${y} ${(a + b) / 2} ${to} ${b} ${to}`;
  };
</script>

{#snippet squares(list: Group[])}
  <span class="squares">{#each list as g (g.group)}<i class={g.state} title={bubble(g)}></i>{/each}</span>
{/snippet}

{#snippet large(g: Group)}
  <b class="name" title={g.group}><CurveIcon name="people" size={16} />{g.group}</b>
  {#if isLate(g)}
    <small>{t('mread.readers.upToDate', { n: num(g.of - g.parts.length), total: num(g.of) })}</small>
    <small class={g.state}>{partsOf(g)}</small>
  {:else}
    <small class={g.state}>{said(g)}</small>
  {/if}
{/snippet}

{#if mode === 'rail' && frame}
  <svg width={frame.width} height={frame.height} aria-hidden="true">
    {#each boxes as b (b.y)}
      {#if b.kind === 'group'}
        {#if isLate(b.group) && b.group.at !== null}
          <path class={b.group.state} d={ribbon(b.y + b.h / 2, frame.rail[b.group.at].y)} />
        {:else if b.group.state !== 'unknown'}
          <path d={ribbon(b.y + b.h / 2, frame.top + 12)} />
        {/if}
      {:else if b.kind === 'many'}
        <path d={ribbon(b.y + b.h / 2, frame.top + 12)} />
      {/if}
    {/each}
  </svg>
  <div data-testid="messages-readers">
    {#if !groups.length}
      <div class="box none" style={`top:${frame.top}px;width:${width}px`}><b>{t(by.incomplete ? 'mread.say.readersUnknown' : 'mread.readers.none')}</b></div>
    {/if}
    {#each boxes as b (b.y)}
      {@const lu = b.kind === 'group' ? `group:${b.group.group}` : ''}
      <!-- svelte-ignore a11y_no_static_element_interactions (a button when it has a click, a plain box otherwise) -->
      <svelte:element this={b.kind === 'group' && ag ? 'button' : 'div'} type={b.kind === 'group' && ag ? 'button' : undefined} class="box {b.kind === 'group' ? b.group.state : b.kind === 'more' ? 'bad' : ''}" class:pick={b.kind === 'group' && !!ag} class:on={!!lu && chosen === lu} onclick={b.kind === 'group' && ag ? () => ag.pick(lu) : undefined} data-testid={b.kind === 'group' ? `messages-rail-reader-${b.group.group}` : undefined} style={`top:${b.y}px;height:${b.h}px;width:${width}px`}>
        {#if b.kind === 'group'}
          {@render large(b.group)}
          {#if ag?.opens(lu)}<span class="glass" use:tip={t('mread.before.againGroup')} data-testid="messages-rail-glass"><svg width="20" height="20" aria-hidden="true"><Loupe x={10} y={10} /></svg></span>{/if}
        {:else if b.kind === 'more'}
          <small class="bad">{tn('mread.readers.moreLate', b.n, { n: num(b.n) })}</small>
        {:else}
          <b class="name"><CurveIcon name="people" size={16} />{tn('mread.readers.others', b.groups.length + b.hidden + untold, { n: num(b.groups.length + b.hidden + untold) })}</b>
          <small>{t(b.groups.every((g) => g.state === 'done') && !b.hidden && !untold ? 'mread.readers.allReadMany' : 'mread.readers.notLate')}</small>
          {@render squares(b.groups)}
          {#if b.hidden + untold}<small>{tn('mread.readers.more', b.hidden + untold, { n: num(b.hidden + untold) })}</small>{/if}
        {/if}
      </svelte:element>
    {/each}
  </div>
{:else if mode === 'panel'}
  <div class="lines" data-testid="messages-readers-panel">
    {#if !groups.length}<p>{t(by.incomplete ? 'mread.say.readersUnknown' : 'mread.readers.none')}</p>{/if}
    {#each rows as r (r.g.group)}
      <div class="line {r.state}" data-testid="messages-readers-group">
        <div class="who">
          <a class="name" title={r.g.group} href={href(`/c/${enc(cluster)}/g/${enc(r.g.group)}`)}><CurveIcon name="people" size={16} /><span class="label">{r.g.group}</span><span>↗</span></a>
          <small class={r.state}>{waits(r)}</small>
        </div>
        <div class="cells">
          {#each r.shown as x (x.partition)}<span class="cell {x.state}" title={x.state === 'unknown' ? t('mread.readers.unknown') : undefined}>p{x.partition}</span>{/each}
          {#if r.more}<small>{tn('mread.readers.more', r.more, { n: num(r.more) })}</small>{/if}
        </div>
        {#if onat && r.at}{@const at = r.at}<button type="button" class="btn" onclick={() => onat(at.partition, at.offset)}>{t('mread.readers.readThere')}</button>{/if}
      </div>
    {/each}
    {#if rest.length}
      {@const late = rest.filter(isLate)}
      {#if late.length}<p class="bad">{tn('mread.readers.moreLate', late.length, { n: num(late.length) })}</p>{@render squares(late)}{/if}
      <ul>{#each rest.filter((g) => !isLate(g)) as g (g.group)}<li title={bubble(g)}><i class={g.state}></i><span>{g.group}</span></li>{/each}</ul>
    {/if}
    {#if untold}<p>{tn('mread.readers.more', untold, { n: num(untold) })}</p>{/if}
  </div>
{:else if message && groups.length}
  <div data-testid="messages-read-by">
    <h4>{t('mread.readers.title')} {known.length ? t('mread.readers.ofN', { n: num(done.length), total: num(known.length) }) : '–'}</h4>
    {#each seen.filter((s) => !s.read).slice(0, 3) as s (s.g.group)}
      <p class="by"><i class={s.read === null ? 'unknown' : isLate(s.g) ? 'bad' : 'fresh'}></i><span>{s.g.group}<small>{t(s.read === null ? 'mread.readers.unknown' : 'mread.readers.notRead')}</small></span></p>
    {/each}
    {#if done.length > 3}
      <p class="by"><i class="done"></i><span>{tn('mread.readers.others', done.length, { n: num(done.length) })}<small>{t('mread.readers.read')}</small></span></p>
    {:else}
      {#each done as s (s.g.group)}<p class="by"><i class="done"></i><span>{s.g.group}<small>{t('mread.readers.read')}</small></span></p>{/each}
    {/if}
  </div>
{/if}

<style>
  svg {
    position: absolute;
    top: 0;
    left: 0;
    pointer-events: none;
  }
  path {
    fill: none;
    stroke: var(--series-2);
    stroke-width: 6;
    opacity: 0.45;
  }
  path.warn {
    stroke: var(--warn);
  }
  path.bad {
    stroke: var(--bad);
  }
  .box {
    display: flex;
    flex-direction: column;
    gap: 0;
    box-sizing: border-box;
    overflow: hidden;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    background: var(--surface);
    font-size: var(--t2);
  }
  [data-testid='messages-readers'] .box {
    position: absolute;
    left: 14px;
  }
  button.box {
    color: inherit;
    font-family: inherit;
    text-align: left;
    cursor: pointer;
  }
  .box.on {
    box-shadow: 0 0 0 2px var(--series-2);
  }
  .glass {
    position: absolute;
    right: 0;
    bottom: 0;
    display: inline-flex;
  }
  .box.warn {
    border: 2px solid var(--warn);
  }
  .box.bad {
    border: 2px solid var(--bad);
  }
  .none {
    border-style: dashed;
  }
  .name {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .label {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  [data-testid='messages-readers'] .name {
    font-size: var(--t1);
  }
  /* A long name of a consumer group is said whole, on two lines. */
  .box .name,
  .who .name {
    white-space: normal;
    overflow-wrap: anywhere;
  }
  small {
    display: block;
    font-size: var(--t1);
    color: var(--muted);
  }
  small.warn {
    color: var(--warn-ink);
  }
  small.bad,
  p.bad {
    color: var(--bad-ink);
  }
  .squares {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  i {
    flex: none;
    width: 11px;
    height: 11px;
    box-sizing: border-box;
    border: 1px solid var(--series-2);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--series-2) 35%, var(--surface));
  }
  i.fresh {
    background: var(--surface);
  }
  i.unknown {
    border-color: var(--muted);
    background: repeating-linear-gradient(45deg, var(--muted) 0 1px, transparent 1px 3px);
  }
  i.warn {
    border-color: var(--warn);
    background: var(--surface);
  }
  i.bad {
    border-color: var(--bad);
    background: var(--surface);
  }
  .lines {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    width: min(76rem, 86vw);
    max-height: 60vh;
    overflow: auto;
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--s3);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    font-size: var(--t2);
  }
  .line.warn {
    border: 2px solid var(--warn);
  }
  .line.bad {
    border: 2px solid var(--bad);
  }
  .who {
    flex: 0 0 15rem;
    min-width: 0;
  }
  .who a {
    display: flex;
    color: var(--text);
    font-weight: 600;
  }
  .cells {
    display: flex;
    flex: 1;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .cell {
    min-width: 2.6rem;
    padding: 0 var(--s1);
    border: 1px solid var(--series-2);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--series-2) 22%, var(--surface));
    text-align: center;
  }
  .cell.warn {
    border: 2px solid var(--warn);
    background: var(--surface);
  }
  .cell.bad {
    border: 2px solid var(--bad);
    background: var(--surface);
  }
  .cell.unknown {
    border: 1px dashed var(--muted);
    background: none;
    color: var(--muted);
  }
  .line .btn {
    flex: none;
  }
  @media (max-width: 700px) {
    .line {
      flex-wrap: wrap;
    }
  }
  ul {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(14rem, 1fr));
    gap: var(--s1) var(--s2);
    margin: 0;
    padding: 0;
    list-style: none;
  }
  li,
  .by {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  li span,
  .by span {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  p,
  h4 {
    margin: 0 0 var(--s1);
  }
</style>
