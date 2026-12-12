<script lang="ts">
  // The subjects of the registry as blocks: one column per subject, grouped by family, tall by its versions, colored by its level.
  // Each column is a link to its subject, with a full bubble; the legend counts the subjects by level (`levels` of the list).
  import { t, tn } from '../../lib/i18n';
  import { dateTime, num } from '../../lib/format';
  import { tip } from '../../lib/tip';
  import { blocksOf, colorOf, DENSITIES, densityOf, heightIn, scaleOf, type Column, type LevelColor, type SchemaSort } from '../../lib/schemas/blocks';
  import type { SchemaItem } from '../../lib/api/ecosystem';

  let {
    items,
    total,
    levels = {},
    selected = '',
    hrefOf,
    changedSince,
    by = 'name',
  }: {
    items: SchemaItem[];
    /** How many subjects the registry has for the filters; beyond the 500 columns they are counted as "others". */
    total: number;
    /** The listed subjects by family of level (the list's `levels`). */
    levels?: Record<string, number>;
    selected?: string;
    hrefOf: (subject: string) => string;
    /** The start of the period of the "changed" marks (ms). */
    changedSince: number;
    /** The sort of the address: it orders the families and the columns. */
    by?: SchemaSort;
  } = $props();

  const blocks = $derived(blocksOf(items, total, changedSince, by));
  const density = $derived(densityOf(blocks.shown));
  const shape = $derived(DENSITIES[density]);
  // Large drawing only: the heights follow the most versions shown; the other two keep the fixed scale.
  const scale = $derived(density === 'large' ? scaleOf(Math.max(0, ...blocks.families.flatMap((f) => f.columns.map((c) => c.versions)))) : undefined);
  const LEGEND: { color: LevelColor; level: string }[] = [
    { color: 'b', level: 'BACKWARD' },
    { color: 'f', level: 'FORWARD' },
    { color: 'u', level: 'FULL' },
    { color: 'n', level: 'NONE' },
  ];
  const count = (level: string) => Object.entries(levels).reduce((n, [k, v]) => (colorOf(k) === colorOf(level) ? n + v : n), 0);

  function bubble(c: Column): string {
    const parts = [c.subject];
    if (c.type) parts.push(c.type);
    if (!c.unread) parts.push(tn('sujets.col.versions', c.versions));
    if (c.level) parts.push(`${c.level} (${t(c.inherited ? 'sujets.col.inherited' : 'sujets.col.own')})`);
    if (c.topics !== undefined) parts.push(tn('sujets.col.topics', c.topics));
    if (c.changedAt) parts.push(t('sujets.col.changed', { date: dateTime(c.changedAt) }));
    if (c.deleted) parts.push(t('sujets.col.deleted'));
    if (c.unread) parts.push(t('sujets.col.unread'));
    return parts.join(' · ');
  }
</script>

<div class="ciel {density}" style:--col="{shape.col}px" style:--piste="{shape.track}px" data-density={density} role="group" aria-label={t('sujets.blocks.aria')} data-testid="schemas-blocks">
  {#each blocks.families as f (f.name)}
    <div class="famille" data-family={f.name}>
      <div class="colonnes">
        {#each f.columns as c (c.subject)}
          <a
            class="col {c.color}"
            class:herite={c.inherited}
            class:sup={c.deleted}
            class:lect={c.unread}
            class:on={c.subject === selected}
            style:height="{heightIn(c.versions, shape.track, scale)}px"
            href={hrefOf(c.subject)}
            aria-label={c.subject}
            aria-current={c.subject === selected ? 'true' : undefined}
            data-testid="schemas-col"
            data-menu-node={`s:${c.subject}`}
            data-subject={c.subject}
            use:tip={bubble(c)}
          >
            {#if shape.names && !c.unread}<em>{num(c.versions)}</em>{/if}
            {#if c.capped}<s></s>{/if}
            {#if c.changed}<u></u>{/if}
          </a>
        {/each}
      </div>
      {#if shape.names}
        <div class="noms" aria-hidden="true">
          {#each f.columns as c (c.subject)}<span>{c.short}</span>{/each}
        </div>
      {/if}
      <small>{f.name} <b>{num(f.columns.length)}</b></small>
    </div>
  {/each}
</div>
{#if blocks.others > 0}
  <p class="autres" data-testid="schemas-blocks-others" data-n={blocks.others}>{tn('sujets.blocks.others', blocks.others, { shown: num(blocks.shown), total: num(blocks.shown + blocks.others) })}</p>
{/if}
<div class="legende" data-testid="schemas-legend">
  <span>{t('sujets.blocks.height')}</span>
  {#each LEGEND as l (l.level)}
    <span data-level={l.level}><i class="sw {l.color}"></i>{l.level} <b>{num(count(l.level))}</b></span>
  {/each}
  <span><i class="sw u herite"></i>{t('sujets.blocks.inherited')}</span>
  <span><i class="sw sup"></i>{t('sujets.blocks.deleted')}</span>
  <span><i class="sw point"></i>{t('sujets.blocks.changed')}</span>
  <span>{t('sujets.blocks.capped')}</span>
  <span><i class="sw lect"></i>{t('sujets.blocks.unread')}</span>
</div>

<style>
  .ciel {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s3);
    align-items: flex-end;
  }
  .famille {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .famille small {
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
  }
  .colonnes {
    display: flex;
    align-items: flex-end;
    gap: var(--s1);
    height: var(--piste, 50px);
    border-bottom: 1px solid var(--border-strong);
  }
  .col {
    --c: var(--accent);
    position: relative;
    display: block;
    width: var(--col, 8px);
    flex: none;
    background: var(--c);
    cursor: pointer;
  }
  .col.f,
  .sw.f {
    --c: var(--accent-2);
  }
  .col.u,
  .sw.u {
    --c: var(--ok);
  }
  .col.n,
  .sw.n {
    --c: var(--bad);
  }
  .col.x,
  .sw.lect {
    --c: var(--mute);
  }
  .col.herite,
  .sw.herite {
    background: color-mix(in srgb, var(--c) 40%, var(--surface));
  }
  .col.sup,
  .sw.sup {
    background: var(--surface-2);
    outline: 1px dashed var(--mute);
  }
  .col.lect,
  .sw.lect {
    background: repeating-linear-gradient(135deg, transparent 0 3px, var(--surface) 3px 5px), color-mix(in srgb, var(--c) 40%, var(--surface));
  }
  .col:hover {
    filter: brightness(1.2);
  }
  .col.on {
    outline: 2px solid var(--text);
    outline-offset: 1px;
  }
  .col:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .noms {
    display: flex;
    gap: var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .noms span {
    width: var(--col);
    flex: none;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    text-align: center;
  }
  em {
    position: absolute;
    bottom: 100%;
    left: 0;
    right: 0;
    font-style: normal;
    font-size: var(--t1);
    font-weight: 600;
    text-align: center;
    color: var(--text);
  }
  .large u {
    top: var(--s1);
    left: auto;
    right: var(--s1);
    outline: 1px solid var(--surface);
  }
  u {
    position: absolute;
    top: -8px;
    left: 1px;
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--warn);
  }
  s {
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
    height: 3px;
    background: var(--text);
  }
  .autres {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .legende {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin-top: var(--s3);
    font-size: var(--t1);
    color: var(--muted);
    align-items: center;
  }
  .legende span {
    display: inline-flex;
    gap: var(--s1);
    align-items: center;
  }
  .sw {
    --c: var(--accent);
    display: inline-block;
    width: 10px;
    height: 10px;
    background: var(--c);
    flex: none;
  }
  .sw.point {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--warn);
  }
</style>
