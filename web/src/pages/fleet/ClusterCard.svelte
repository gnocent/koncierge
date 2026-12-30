<script lang="ts">
  // A cluster as a card of the fleet (small, middle, big) or as a tile: its name, the ring of its points of attention, its racks, the words
  // of its points, and its day over its health band. One button over the whole card chooses it; the name, a link, is its sibling.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { FleetAction, FleetBlock, FleetItem } from '../../lib/api/home';
  import { nextSaid } from '../../lib/again.svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { part, per } from '../../lib/groupSay';
  import { t, tn, type Key } from '../../lib/i18n';
  import { clusterLevel } from '../../lib/level';
  import { diskTone } from '../../lib/limits';
  import type { Picto } from '../../lib/pictos';
  import { enc, href } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { rowKey } from './address';
  import Band from './Band.svelte';
  import { content, LINE, type Size } from './cards';
  import Day from './Day.svelte';
  import { faults, figures as columnFigures, type Morning } from './detail';
  import { GRAVITIES } from './gravity';
  import { countsOf, linesOf } from './park';
  import Racks from './Racks.svelte';
  import { firstCurve } from './rates';
  import Ring from './Ring.svelte';
  import { fullest } from './shape';
  import { noPoint, point, sayAt, statePoint, tight, type Words } from './says';

  interface Props {
    c: FleetItem;
    block: FleetBlock | undefined;
    /** The points of the list of the server: they stand in for a block that has not come. */
    actions: FleetAction[];
    words: Words;
    morning: Morning;
    size: Size | 't';
    /** The width and the height of the card or of the tile. */
    w: number;
    h: number;
    /** The name without what all the names share. */
    short: string;
    /** The clusters in order, for the arrows. */
    ids: string[];
    /** Chosen: a second click enters it. */
    chosen: boolean;
    axis: { end: number; period: number };
    /** `moving`: by an arrow, which chooses and never enters. */
    onpick: (id: string | null, moving?: boolean) => void;
  }

  let { c, block, actions, words, morning, size, w, h, short, ids, chosen, axis, onpick }: Props = $props();

  // What a card takes on its sides, border included.
  const PAD = { s: 26, m: 26, l: 34, t: 0 };
  const tile = $derived(size === 't');
  const small = $derived(size === 's');
  const env = $derived(t(`home.environment.${c.environment || 'none'}` as Key));
  const level = $derived(clusterLevel(c).niveau);
  const lost = $derived(c.state !== 'ok');
  const stale = $derived(!!c.failing_since);
  const since = $derived(sayAt(c.memo_at ?? c.failing_since ?? 0));
  const lines = $derived(linesOf(c, block, actions));
  const counts = $derived(countsOf(c, block, actions));
  const topology = $derived(block?.topology);
  const fault = $derived(faults(c, block?.summary ?? c.summary, morning, lines, words));
  const unread = $derived(noPoint(c, words));
  const objective = $derived(clusters.diskTarget(c.id));

  type Said = { text: string; say: string; short: string; picto: Picto | undefined; tone: 'bad' | 'warn' | 'two' | 'mu' };
  const points = $derived.by((): Said[] => {
    const out: Said[] = [];
    const s = statePoint(c, words);
    if (s) out.push({ text: s.text, say: s.text, short: s.short, picto: s.picto, tone: c.state === 'never' ? 'warn' : c.state === 'reading' ? 'mu' : 'bad' });
    for (const l of lines) {
      const p = point(l, words);
      out.push({ text: p.text, say: small ? tight(l, words) : p.text, short: p.short, picto: p.picto, tone: l.severity === 'severe' ? 'bad' : out.length ? 'two' : 'warn' });
    }
    return out;
  });
  const k = $derived(content(tile ? 's' : (size as Size), w, h, points.length));
  const shown = $derived.by(() => {
    const out: { say: string; picto?: Picto; tone: string }[] = points.slice(0, k.shown);
    if (fault && out.length < k.shown) out.push({ say: fault, tone: 'mu' });
    if (!out.length) out.push(unread ? { say: unread, tone: 'mu' } : { say: t('park.row.clear'), tone: 'ok' });
    return out;
  });

  const all = $derived.by(() => {
    const racks = topology?.racks ?? [];
    return { r: racks.filter((r) => r.name).length, m: racks.reduce((a, r) => a + r.hosts.length, 0), b: racks.reduce((a, r) => a + r.hosts.reduce((s, x) => s + x.brokers.length, 0), 0) };
  });
  const brokers = (n: number) => tn('park.top.brokers', n, { n });
  const machines = $derived(all.b ? `${tn('park.cards.machines', all.m, { n: all.m })}, ${brokers(all.b)}` : t('park.cards.racksUnread'));
  const racksSaid = $derived(
    all.b ? [all.r ? tn('park.row.racks', all.r, { n: all.r }) : '', tn('park.cards.machines', all.m, { n: all.m }), brokers(all.b)].filter(Boolean).join(', ') + (c.partial ? `, ${t('park.row.partial')}` : '') : t('park.cards.racksUnread'),
  );
  const top = $derived(lost ? null : fullest(topology));
  const tone = $derived(top === null ? '' : diskTone(top / 100, objective));
  const used = (v: number) => (v < 1 ? '< 1 %' : `${Math.round(v)} %`);
  const bubble = $derived(
    [c.name, env, stale && t('park.row.stale', { time: since }), ...points.map((p) => p.text), fault, tile ? null : racksSaid, (tile || small) && top !== null ? t('park.row.disks', { v: part(top, 100) }) : null].filter(Boolean).join('\n'),
  );
  const label = $derived(t('park.row.label', { name: c.name, env: env + (c.sim ? `, ${t('home.sim')}` : ''), level: t(`park.row.level.${level}` as Key) }));

  const cfg = $derived(!!fault && points.length > 0);
  const pad = $derived(PAD[size]);
  // The first that holds: the whole name, the environment in short, then the name without what they all start with; at last the name is cut.
  const head = $derived.by(() => {
    if (tile) return { name: fitMiddle(short, w - 48, '600 12px sans-serif'), said: '' };
    const face = '600 15px sans-serif', small12 = '12px sans-serif', room = w - pad - 4 - (cfg ? 18 : 0);
    const ends = stale ? [t('park.cards.stale', { time: since })] : [env, t(`park.env.${c.environment || 'none'}` as Key)];
    for (const name of [c.name, short]) for (const said of ends) if (textWidth(name, face) + textWidth(said, small12) <= room) return { name, said };
    return { name: fitMiddle(short, room - textWidth(ends[ends.length - 1], small12), face), said: ends[ends.length - 1] };
  });
  const rates = $derived(block?.rates);
  const why = $derived(rates ? (firstCurve(c.state, rates, clusters.byId(c.id)?.history_from, Date.now(), axis.period) ? ('first' as const) : undefined) : block?.rates_state);
  const mid = $derived(k.middle);
  const ring = $derived(k.ring);
  // A cluster that is not read keeps its last rates, pale and dated.
  const rate = $derived(lost ? c.last : c.summary);
  const nowhere = $derived(rate?.produce === undefined && rate?.read === undefined);
  // The figures of the column, bubbles included, not counted again.
  const facts = $derived(columnFigures(c, block?.summary ?? c.summary, { now: Date.now(), writable: true, info: 0, topology }, words));
  const fact = (id: string) => facts.find((x) => x.id === id);
  const levels = $derived(GRAVITIES.filter((g) => counts[g]));
  const KIND = { act: 'bad', watch: 'warn', ahead: 'soon' } as const;
  const sub = $derived(
    points[0]?.short ?? unread ?? (fault ? t('park.foot.config.short') : t('park.cards.msgs', { v: per(c.summary.produce) })),
  );

  const key = (e: KeyboardEvent) => {
    const to = rowKey(ids, c.id, e.key);
    if (to === undefined || (to === c.id && e.key !== 'Enter' && e.key !== ' ')) return;
    e.preventDefault();
    onpick(to, e.key.startsWith('Arrow'));
    if (to !== null) (e.currentTarget as HTMLElement).closest('[data-testid="fleet-card"]')?.querySelector<HTMLElement>(`[data-row="${CSS.escape(to)}"]`)?.focus();
  };
  let band = $state(0);
</script>

{#snippet pic(name: Picto, s: number)}<svg width={s} height={s} aria-hidden="true"><DrawPicto {name} x={0} y={0} size={s} /></svg>{/snippet}

{#snippet figures(extra: boolean)}
  {#if !nowhere}
    <div class="fg" class:vieux={lost}>
      <div><i class="p"></i><span><b>{per(rate?.produce)}</b> {lost && c.summary_at ? t('park.row.at', { time: sayAt(c.summary_at) }) : t('park.row.produced')}</span></div>
      <div><i class="r"></i><span><b>{per(rate?.read)}</b> {lost && c.summary_at ? t('park.row.at', { time: sayAt(c.summary_at) }) : t('park.row.read')}</span></div>
      {#if extra && top !== null}<div><i class="d"></i><span>{t('park.cards.diskMax')} <b class={tone}>{used(top)}</b></span></div>{/if}
    </div>
  {/if}
{/snippet}

{#snippet day(curve: number, thick: number)}
  <Day {rates} levels={c.levels} h={curve} band={thick} axisEnd={axis.end} period={axis.period} {why} {small} />
{/snippet}

{#snippet racksOf(width: number, height: number)}
  <Racks {topology} width={Math.max(24, width)} height={Math.max(20, height)} size={tile ? 's' : (size as Size)} card={w} {lost} {objective} label={racksSaid} />
{/snippet}

<div class="cc {size} {level}" class:low={k.low} class:lost class:stale class:on={chosen} data-testid={`fleet-block-${c.id}`} data-level={level} data-anchor="carte" data-objet={c.name} role="presentation" onclick={(e) => !(e.target as Element).closest('a') && onpick(c.id)}>
  <div class="pick" data-row={c.id} role="button" tabindex="0" aria-pressed={chosen} use:tip={chosen ? nextSaid({ name: c.name, open: true }) : ''} aria-label={label} title={bubble} onkeydown={key}></div>
  {#if tile}
    <Ring state={c.state} {counts} size={26} />
    <div class="tx">
      <a class="nm" href={href(`/c/${enc(c.id)}`)} data-testid={`fleet-enter-${c.id}`} title={c.name}>{head.name}</a>
      <p class="su {points[0]?.tone === 'bad' ? 'bad' : 'mu'}"><span>{sub}</span></p>
    </div>
    <div class="bd" bind:clientWidth={band}>
      <svg width={Math.max(10, band)} height="4" aria-hidden="true"><g data-anchor="sante"><Band levels={c.levels} x={0} y={0} w={Math.max(10, band)} h={4} /></g></svg>
    </div>
  {:else}
    <header>
      <a class="nm" href={href(`/c/${enc(c.id)}`)} data-testid={`fleet-enter-${c.id}`} title={c.name}>{head.name}</a>
      <span class="env">
        {#if cfg}<span class="cfg">{@render pic('checklist', 14)}</span>{/if}
        {#if chosen}
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="var(--accent)" stroke-width="2.2" stroke-linecap="round" aria-hidden="true"><circle cx="10" cy="10" r="6.2" /><path d="M15 15l5.5 5.5M10 7.4v5.2M7.4 10h5.2" /></svg>
        {:else}{head.said}{/if}
      </span>
    </header>
    <div class="mid">
      <Ring state={c.state} {counts} size={ring} />
      <ul class="lv">
        {#if lost}
          <li>{c.state === 'reading' ? t('park.short.reading') : t('park.legend.none')}</li>
        {:else if !levels.length}
          <li><i class="pt ok"></i>{t('park.row.level.ok')}</li>
        {:else}
          {#each levels as g (g)}<li><i class="pt {KIND[g]}"></i><b>{counts[g]}</b>{t(`park.gravity.${g}`)}</li>{/each}
        {/if}
        {#if small && levels.length < 3 && all.b && !lost}<li class="mu">{brokers(all.b)}</li>{/if}
      </ul>
      {#if size === 's'}
        {@render racksOf(Math.min(130, w - pad - 114 - ring), Math.min(66, mid))}
      {:else if size === 'm'}
        {@const rw = Math.min(200, w - pad - ring - 124)}
        <div class="tp">
          {@render racksOf(rw, mid - (rw < 138 ? 0 : 14))}
          {#if rw >= 138}<div class="cap">{machines}</div>{/if}
        </div>
      {:else}
        <div class="tp">
          {@render racksOf(w - pad - ring - 146, mid - 14)}
          <div class="cap">{racksSaid}</div>
        </div>
      {/if}
    </div>
    <div class="sj" class:two={k.columns > 1} style:grid-template-rows={k.columns > 1 ? `repeat(${k.lines}, ${LINE}px)` : undefined}>
      {#each shown as p, i (i)}
        <p class="su {p.tone}">{#if p.picto}{@render pic(p.picto, 16)}{/if}<span>{p.say}</span></p>
      {/each}
    </div>
    {#if size === 'l' && !lost && fact('topics')}
      <div class="inv">
        <span title={fact('topics')?.title}>{@render pic('cylinder', 16)}<b>{fact('topics')?.value}</b> {t('park.cards.topics')}</span>
        <span title={fact('partitions')?.title}>{@render pic('queue', 16)}<b>{fact('partitions')?.value}</b> {t('park.cards.partitions')}</span>
        <span title={fact('groups')?.title}>{@render pic('people', 16)}<b>{fact('groups')?.value}</b> {t('park.cards.groups')}</span>
      </div>
    {/if}
    <div class="jr">
      {#if size === 's'}
        {@render day(k.curve, 5)}
        {@render figures(false)}
      {:else if size === 'm'}
        {@render day(k.curve, 6)}
        {@render figures(true)}
      {:else}
        {@render day(k.curve, 6)}
        <div>
          {@render figures(false)}
          {#if top !== null}
            <div class="gau">
              <svg width="40" height="9" aria-hidden="true"><rect x=".5" y=".5" width="39" height="8" rx="4" fill="var(--surface)" stroke="var(--border-strong)" /><rect x="1.5" y="1.5" width={Math.max(3, (37 * top) / 100)} height="6" rx="3" fill={tone ? `url(#gd-unit-${tone})` : 'var(--kept)'} opacity={tone ? 1 : 0.62} /></svg>
              <span>{t('park.row.disks', { v: used(top) })}</span>
            </div>
          {/if}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .cc {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    min-width: 0;
    box-sizing: border-box;
    background: linear-gradient(180deg, var(--surface), color-mix(in srgb, var(--surface) 86%, var(--bg)));
    border: 1px solid var(--border-strong);
    border-radius: var(--r2);
    box-shadow: var(--shadow);
    color: var(--text);
    text-align: left;
    overflow: hidden;
    cursor: pointer;
  }
  .cc:hover {
    border-color: var(--accent);
  }
  .cc.bad {
    border-color: color-mix(in srgb, var(--bad) 62%, var(--surface));
    background: linear-gradient(180deg, color-mix(in srgb, var(--bad) 6%, var(--surface)), var(--surface) 70%);
  }
  .cc.lost {
    border-style: dashed;
  }
  .cc.on {
    border-color: var(--accent);
    box-shadow: 0 0 0 2px var(--accent-ring), var(--shadow);
  }
  .cc:has(.pick:focus-visible) {
    outline: 2px solid var(--accent-ring);
    outline-offset: 1px;
  }
  .cc.stale {
    filter: grayscale(1);
  }
  /* The button is the whole card; what is drawn over it lets the pointer through to its bubble, but for the name, the racks and the curve, which say their own. */
  .pick {
    position: absolute;
    inset: 0;
  }
  .cc > :not(.pick) {
    pointer-events: none;
  }
  .cc :global(.jour),
  .cc :global(svg.tp[role='img']),
  .nm {
    position: relative; /* above the button, which is positioned */
    pointer-events: auto;
  }
  .cc :global(svg) {
    display: block;
    flex: none;
  }
  .nm {
    font-size: var(--t3);
    font-weight: 600;
    color: var(--text);
    text-decoration: none;
    white-space: nowrap;
    overflow: hidden;
    min-width: 0;
  }
  .nm:hover {
    color: var(--accent);
    text-decoration: underline;
  }
  .env {
    color: var(--muted);
    font-size: var(--t1);
    white-space: nowrap;
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    align-self: center;
  }
  .cfg {
    display: inline-flex;
  }
  header {
    display: flex;
    align-items: baseline;
    gap: var(--s1);
    justify-content: space-between;
    min-width: 0;
  }
  .mid {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .mid > :global(.tp) {
    margin-left: auto;
  }
  .cap {
    font-size: var(--t1);
    color: var(--muted);
    text-align: center;
    white-space: nowrap;
    line-height: 14px;
  }
  .m .cap {
    text-align: right;
  }
  .jr {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .jr > :global(.jour) {
    flex: 1;
  }
  .lv {
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: var(--t1);
    line-height: 15px;
    white-space: nowrap;
  }
  .lv li {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .lv b {
    font-size: var(--t2);
    font-weight: 600;
    min-width: 8px;
    text-align: right;
  }
  .lv .mu {
    color: var(--muted);
  }
  .pt {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    flex: none;
  }
  .pt.bad {
    background: var(--bad);
  }
  .pt.warn {
    background: var(--warn);
  }
  .pt.soon {
    background: repeating-linear-gradient(45deg, var(--up-ink) 0 1.5px, color-mix(in srgb, var(--up-ink) 22%, var(--surface)) 1.5px 3px);
  }
  .pt.ok {
    background: var(--ok);
  }
  .su {
    margin: 0;
    display: flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t2);
    line-height: 17px;
    white-space: nowrap;
    overflow: hidden;
    min-width: 0;
  }
  .su span {
    overflow: hidden;
    text-overflow: ellipsis;
    min-width: 0;
  }
  .su.bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .su.warn {
    color: var(--text);
    font-weight: 500;
  }
  .su.ok {
    color: var(--ok-ink);
  }
  .su.mu,
  .su.two {
    color: var(--muted);
  }
  .sj.two {
    display: grid;
    grid-template-columns: 1fr 1fr;
    grid-auto-flow: column;
    gap: 0 var(--s5);
  }
  .sj {
    min-width: 0;
  }
  .fg {
    font-size: var(--t1);
    line-height: 14px;
    color: var(--muted);
    white-space: nowrap;
  }
  .fg b {
    color: var(--text);
    font-weight: 600;
    font-size: var(--t2);
  }
  .fg > div {
    height: 14px;
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .fg i {
    width: 8px;
    height: 3px;
    border-radius: 999px;
    flex: none;
  }
  .fg .p {
    background: var(--series-1);
  }
  .fg .r {
    background: var(--series-2);
  }
  .fg .d {
    background: var(--kept);
    height: 6px;
  }
  .fg b.warn {
    color: var(--warn-ink);
  }
  .fg b.bad {
    color: var(--bad-ink);
  }
  .vieux {
    opacity: 0.5;
  }
  .gau {
    display: flex;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
    line-height: 17px;
    color: var(--muted);
    white-space: nowrap;
  }
  .inv {
    display: flex;
    gap: var(--s4);
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
  }
  .inv b {
    color: var(--text);
    font-size: var(--t2);
    font-weight: 600;
  }
  .inv span {
    pointer-events: auto;
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .s {
    grid-template-rows: 17px minmax(0, 1fr) auto auto;
    gap: var(--s1);
    padding: var(--s1) var(--s3) var(--s2);
  }
  .s .lv {
    line-height: 14px;
  }
  /* As many lines of cards as the window can hold: the least height, everything still read. */
  .low {
    padding-bottom: var(--s1);
  }
  .low .lv {
    line-height: 13px;
  }
  .m {
    grid-template-rows: 19px minmax(0, 1fr) auto auto;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
  }
  .m .mid {
    gap: var(--s3);
  }
  .m .lv,
  .l .lv {
    font-size: var(--t2);
    line-height: 18px;
  }
  .m .fg,
  .l .fg {
    line-height: 17px;
  }
  .l {
    grid-template-rows: 21px minmax(0, 1fr) auto auto auto;
    gap: var(--s2);
    padding: var(--s3) var(--s4);
  }
  .l .mid {
    gap: var(--s4);
  }
  /* The tile. */
  .t {
    grid-template-columns: auto minmax(0, 1fr);
    grid-template-rows: 1fr auto;
    gap: var(--s1);
    padding: var(--s1) var(--s1) var(--s1) var(--s2);
    align-items: center;
    border-radius: var(--r1);
    box-shadow: none;
  }
  .t .nm {
    font-size: var(--t1);
    line-height: 15px;
    display: block;
  }
  .t .su {
    font-size: var(--t1);
    line-height: 14px;
    font-weight: 400;
  }
  .t .su.bad {
    color: var(--bad-ink);
  }
  .t .tx {
    min-width: 0;
  }
  .t .bd {
    grid-column: 1 / -1;
    border-radius: 999px;
    overflow: hidden;
  }
</style>
