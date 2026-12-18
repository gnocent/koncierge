<script lang="ts">
  // The map of the topics (v34 D1 a13, a14): one zone per family with its header, one tile per topic (area = the measure), « N others » for the
  // small ones of a family (a click filters the family by the address parameter `family`), the legend. The rows are those of the page (the same
  // as `OrgBlocks` receives); nothing but the series of the visible tiles is asked here, by `grid`, at the date and the window of the page.
  import { untrack } from 'svelte';
  import { api, type TopicRow } from '../../lib/api';
  import { producedWords, readWords } from '../../lib/flow';
  import { bytes, duration, num } from '../../lib/format';
  import { t, tk, tn, type Key } from '../../lib/i18n';
  import { bubbleFill, bubbleRetention } from '../../lib/retentionEffective';
  import { keep } from '../../lib/links';
  import { periodColumns } from '../../lib/period';
  import { router } from '../../lib/router.svelte';
  import { isFaulty, isUnread } from '../../lib/topics/state';
  import { levelOf as served } from '../../lib/level';
  import { placeMap, valueOf, type MapColor, type MapMeasure, type OthersTile, type Tile } from '../../lib/topics/map';
  import { packets, visibleKeys } from '../../lib/topics/series';
  import { padLevels } from './TopicCells.svelte';
  import TopicTile, { type TileSeries } from './TopicTile.svelte';

  /** The row of the page; its `family` is the server's. */
  type Row = TopicRow;

  let {
    rows,
    total,
    cluster,
    base,
    measure = 'size',
    color = 'state',
    at,
    win = null,
    height = 520,
    mute = false,
  }: {
    rows: Row[];
    /** How many topics the list holds in all (the rows are the first ones); the others are in the table. */
    total?: number;
    cluster: string;
    /** The path of the cluster, to which `/t/<name>` is added. */
    base: string;
    measure?: MapMeasure;
    /** The layer of colour: the state of the topic (edge only), or a tint by the traffic, the lag, the under-replication, the retention fill or the lack of readers. */
    color?: MapColor;
    at?: number;
    win?: string | null;
    height?: number;
    /** The source is silent: the tiles are hatched and the bubble says the figures are the last known ones. */
    mute?: boolean;
  } = $props();

  const say = (key: string, params?: Record<string, string | number>) => t(key as Key, params);
  const SORT: Record<MapMeasure, string> = { size: 'bytes', produced: 'rate', read: 'read', lag: 'lag' };
  const familyOf = (r: Row) => r.family ?? '';

  let width = $state(960);
  const byName = $derived(new Map(rows.map((r) => [r.name, r])));
  const all = $derived(rows.map((r) => ({ name: r.name, family: familyOf(r), value: valueOf(r, measure), partitions: r.partitions, bytes: r.bytes ?? 0 })));
  // A topic with no figure of the measure is not drawn (nothing produced, nobody reading), as the blocks of v33 did.
  const items = $derived(all.some((i) => i.value > 0) ? all.filter((i) => i.value > 0) : all);
  // None with a figure: they take the partitions as their area, as the blocks of v33 do when no size is known.
  const fell = $derived(rows.length > 0 && !all.some((i) => i.value > 0));
  const zeros = $derived(rows.length - items.length);
  const zones = $derived(placeMap(fell ? items.map((i) => ({ ...i, value: i.partitions })) : items, { width, height }));
  const maxRate = $derived(Math.max(0, ...rows.map((r) => r.rate ?? 0)));
  const maxLag = $derived(Math.max(0, ...rows.map((r) => r.lag ?? 0)));
  /** The weight of the tint of a tile, 0 to 1, for the layer; nothing when the layer has no figure for it (the tile stays plain). */
  const heatOf = (r: Row): number | undefined => {
    if (color === 'throughput') return maxRate > 0 ? (r.rate ?? 0) / maxRate : undefined;
    if (color === 'lag') return maxLag > 0 ? (r.lag ?? 0) / maxLag : undefined;
    if (color === 'under_replicated') return r.under_replicated > 0 ? 1 : 0;
    if (color === 'retention') return r.retention_fill;
    if (color === 'unread') return isUnread(r) ? 1 : 0;
    return undefined;
  };
  const tiles = $derived(zones.flatMap((z) => z.tiles));
  const wanted = $derived(visibleKeys(tiles));

  let series = $state.raw(new Map<string, TileSeries>());
  $effect(() => {
    const [c, names, d, w] = [cluster, wanted, at, win];
    if (!names.length) {
      untrack(() => (series = new Map()));
      return;
    }
    const ctl = new AbortController();
    untrack(() => {
      const { cols, step } = periodColumns(w);
      const to = d ?? Date.now();
      Promise.all(packets(names).map((ks) => api.grid(c, 'topic_end', { keys: ks }, to - cols * step * 1000, to, cols, d, ctl.signal).catch(() => null))).then((grids) => {
        if (ctl.signal.aborted) return;
        const m = new Map<string, TileSeries>();
        for (const g of grids) for (const r of g?.rows ?? []) m.set(r.key, { from: g!.from, step: g!.step, intake: r.cells, read: [] });
        series = m;
      });
    });
    return () => ctl.abort();
  });

  // The level is the one the server served for the topic; the note says why (a topic nobody reads is advice, not a level).
  const levelOf = (r: Row) => (mute ? 'mute' : served(r).niveau);
  const noteOf = (r: Row) => (isFaulty(r) ? { text: t('donnees.map.faulty'), niveau: levelOf(r) } : isUnread(r) ? { text: t('donnees.map.unread'), niveau: levelOf(r) } : undefined);
  // A rate says its gesture (v29): produced into the topic, or read by its groups.
  const phraseOf = (r: Row) => (measure === 'lag' ? t('donnees.map.lag', { n: num(r.lag ?? 0) }) : measure === 'read' && r.readers ? readWords(r.read ?? 0, r.readers) : producedWords(r.rate ?? 0));
  const retentionOf = (r: Row) => (r.retention_fill === undefined ? undefined : { fill: Math.round(r.retention_fill * 100), text: r.retention_kept_ms ? duration(r.retention_kept_ms) : `${Math.round(r.retention_fill * 100)} %` });
  // The bubble of a tile: the name, the partitions, and what the retention adds (live only: absent at a date), as the bubble of a block of v33.
  const saidOf = (r: Row) =>
    [
      r.name,
      ...(mute ? [t('donnees.map.mute')] : []),
      tn('unit.partitions', r.partitions),
      ...(r.rate !== undefined ? [producedWords(r.rate)] : []),
      ...(r.readers && r.read !== undefined ? [readWords(r.read, r.readers)] : []),
      ...(r.nature && r.nature !== 'user' ? [tk(`nature.badge.${r.nature}`)] : []),
      ...(r.retention_by && r.retention_by !== 'unknown' ? [`${t('topiclist.col.retention')} : ${bubbleRetention(r)}`] : []),
      ...(r.retention_fill !== undefined ? [`${t('topiclist.col.fill')} : ${bubbleFill(r)}`] : []),
    ].join('\n');
  const pads = (n: number, k: 'ok' | 'warn' | 'bad' | 'mute') => Array.from({ length: n }, () => ({ niveau: k }));
  const filterFamily = (family: string) => router.set({ family, offset: null });
  const othersName = (o: OthersTile) => o.names.slice(0, o.content.list);
  const shown = $derived(rows.length);
  const grand = $derived(total ?? rows.length);
</script>

<p class="muted note" data-testid="org-blocks-note">
  {#if grand > shown}{t('org.top', { n: num(shown), total: num(grand) })}{:else}{t('org.count', { n: num(grand) })}{/if}
  {#if zeros > 0}· <button class="link" onclick={() => router.set({ as: 'table', sort: SORT[measure], dir: 'asc', offset: null })} data-testid="org-zero">{t('org.zero', { n: num(zeros) })}</button>{/if}
  {#if fell}· {t('org.sizeNote')}{/if}
  {#if grand > shown}· <button class="link" onclick={() => router.set({ as: 'table', sort: SORT[measure], dir: 'desc', offset: null })} data-testid="org-blocks-rest">{t('org.restTable', { n: num(grand - shown) })}</button>{/if}
</p>

{#if !rows.length}
  <p class="muted" data-testid="topics-map-empty">{t('donnees.map.empty')}</p>
{:else}
  <div class="carte" bind:clientWidth={width} style:height={`${height}px`} data-testid="org-blocks">
    {#each zones as z (z.family)}
      <section class="zone" data-testid="topics-map-zone" data-family={z.family} style:left={`${(z.x / width) * 100}%`} style:top={`${(z.y / height) * 100}%`} style:width={`${(z.w / width) * 100}%`} style:height={`${(z.h / height) * 100}%`}>
        <header class="entete">
          {#if z.reach === 'header'}
            <button type="button" class="entete-lien" data-testid="topics-map-family" data-family={z.family} title={t('donnees.map.familyTip', { name: z.family, n: z.topics })} onclick={() => filterFamily(z.family)}><b>{z.family}</b></button>
          {:else}
            <b>{z.family}</b>
          {/if}
          <span class="petit">{tn('donnees.map.topics', z.topics)} · {tn('donnees.tile.partitions', z.partitions)} · {bytes(z.bytes)}</span>
        </header>
        <div class="dedans" style:height={`${z.h - z.inner.h > 0 ? (z.inner.h / z.h) * 100 : 100}%`}>
          {#each z.tiles as tile (tile.kind === 'topic' ? tile.name : `others:${tile.family}`)}
            {#if tile.kind === 'topic'}
              {@const r = byName.get(tile.name)}
              {#if r}
                <TopicTile
                  name={r.name}
                  said={saidOf(r)}
                  tier={tile.tier}
                  href={keep(`${base}/t/${encodeURIComponent(r.name)}`)}
                  niveau={levelOf(r)}
                  phrase={phraseOf(r)}
                  series={series.get(r.name)}
                  pads={padLevels(r).map((niveau) => ({ niveau }))}
                  groups={pads(r.readers ?? 0, levelOf(r))}
                  retention={retentionOf(r)}
                  size={r.bytes === undefined ? undefined : bytes(r.bytes)}
                  partitions={r.partitions}
                  team={r.team}
                  note={noteOf(r)}
                  heat={heatOf(r)}
                  box={{ x: tile.x, y: tile.y, w: tile.w, h: tile.h, innerW: z.inner.w, innerH: z.inner.h }} />
              {/if}
            {:else}
              <button
                class="autres"
                data-testid="topics-map-others"
                data-family={tile.family}
                title={t('donnees.map.othersTip', { name: tile.family })}
                style:left={`${(tile.x / z.inner.w) * 100}%`}
                style:top={`${(tile.y / z.inner.h) * 100}%`}
                style:width={`${(tile.w / z.inner.w) * 100}%`}
                style:height={`${(tile.h / z.inner.h) * 100}%`}
                onclick={() => filterFamily(tile.family)}>
                <b>{tn('donnees.map.others', tile.names.length)}</b>
                {#if tile.content.mini}<span class="mini">{#each tile.names.slice(0, 24) as n (n)}<i></i>{/each}</span>{/if}
                {#if tile.content.totals}<span class="petit">{tn('donnees.tile.partitions', tile.partitions)} · {bytes(tile.bytes)}</span>{/if}
                {#each othersName(tile) as n (n)}<span class="petit nom">{n}</span>{/each}
              </button>
            {/if}
          {/each}
        </div>
      </section>
    {/each}
  </div>
  <p class="legende petit muted" data-testid="topics-map-legend">
    {t('donnees.map.legend.area', { measure: t(`donnees.map.measure.${measure}` as Key) })} · {color === 'state' ? t('donnees.map.legend.state') : t(`donnees.map.legend.${color}` as Key)}
  </p>
{/if}

<style>
  .note {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit;
    font-size: var(--t2);
  }
  .carte {
    position: relative;
    width: 100%;
  }
  .zone {
    position: absolute;
    box-sizing: border-box;
    padding: 0 var(--s1) var(--s1);
    overflow: hidden;
  }
  .entete {
    display: flex;
    gap: var(--s2);
    align-items: baseline;
    height: 22px;
    overflow: hidden;
    white-space: nowrap;
    font-size: var(--t2);
  }
  .entete-lien {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit;
    font-size: inherit;
    text-decoration: underline;
  }
  .petit {
    font-size: var(--t1);
    color: var(--muted);
  }
  .dedans {
    position: relative;
  }
  .autres {
    position: absolute;
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    overflow: hidden;
    text-align: left;
    color: inherit;
    font-family: inherit;
    font-size: var(--t2);
    cursor: pointer;
    border: 1px dashed var(--border);
    border-radius: var(--r1);
    background: var(--surface);
  }
  .mini {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .mini i {
    width: 8px;
    height: 8px;
    background: var(--muted);
    opacity: 0.5;
  }
  .nom {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .legende {
    margin: var(--s1) 0 0;
  }
</style>
