<script lang="ts">
  // The drawing of the list of the connectors: the heads of its columns, the ribbons, one row a connector (the failed ones first and tall),
  // what has no line, and the legend. The page puts the field « name, topic » beside it.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import ConnectDefs from '../../components/connect/draw/ConnectDefs.svelte';
  import type { ConnectCluster, ConnectorItem } from '../../lib/api/ecosystem';
  import { ribbon, tint } from '../../lib/groupDraw';
  import { t, tn } from '../../lib/i18n';
  import { EASE, frame, rowsHeight, shortHeight, waits, weekLook } from './frame';
  import Row from './Row.svelte';
  import { rowKey } from './say';

  let {
    items,
    clusters,
    now,
    picked,
    again,
    onpick,
  }: {
    items: ConnectorItem[];
    clusters: ConnectCluster[];
    /** ms. */
    now: number;
    /** `rowKey` of the chosen one. */
    picked: string | null;
    /** The one chosen by a click: the next one opens its page. */
    again: string | null;
    onpick: (c: ConnectorItem) => void;
  } = $props();

  const mute = $derived(new Set(clusters.filter((c) => !c.reachable).map((c) => c.name)));
  const short = $derived(shortHeight(items));
  const several = $derived(clusters.length > 1);
  const some = (kind: string) => items.some((c) => c.health === kind || (kind === 'PAUSED' && c.state === 'STOPPED'));
  const signs = $derived([
    { id: 'run', fill: tint('ok', 'chip'), text: t('clist.state.running') },
    { id: 'bad', fill: 'url(#gd-stuck)', text: t('clist.state.failed') },
    ...(items.some((c) => waits(c) || c.week?.some((s) => weekLook(s.kind, s.state) === 'warn')) ? [{ id: 'wait', fill: tint('warn', 'chip'), text: t('clist.sign.waiting') }] : []),
    ...(some('PAUSED') ? [{ id: 'off', fill: 'url(#gd-off)', text: t('clist.state.paused') }] : []),
    { id: 'in', fill: 'url(#cn-in)', text: t('clist.sign.read') },
    { id: 'out', fill: 'url(#cn-out)', text: t('clist.sign.written') },
  ]);
</script>

<DrawDefs />
<ConnectDefs />
<DrawBox label={t('clist.title')} minW={900} h={short ?? undefined} minH={Math.max(420, rowsHeight(items))}>
  {#snippet children(w, h)}
    {@const narrow = w < 1050}
    {@const f = frame({ items, w, h: short === null ? h : EASE, narrow })}
    <text class="m" data-anchor="source" x={f.x.a0} y="24">{t('clist.head.from')}</text>
    <text class="m" x={f.x.c0} y="24">{t('clist.head.connector')}</text>
    <text class="m" data-anchor="cible" x={f.x.z0} y="24">{t('clist.head.to')}</text>
    <text class="m" data-anchor="semaine" x={f.x.w0} y="24">{t('clist.head.week')}</text>

    {#each f.rows as r (rowKey(r.item))}
      {@const off = r.kind === 'off'}
      {@const sink = r.item.type === 'sink'}
      <g opacity="0.85">
        <path data-anchor="source" d={ribbon([{ x: f.x.a1, y: r.cy, w: r.ribbon.in }, { x: f.x.c0, y: r.cy, w: r.ribbon.in }]).body} fill={off ? 'url(#gd-off)' : sink ? 'url(#cn-in)' : 'url(#cn-far)'} />
        <path data-anchor="cible" d={ribbon([{ x: f.x.c1, y: r.cy, w: r.ribbon.out }, { x: f.x.z0, y: r.cy, w: r.ribbon.out }]).body} fill={off ? 'url(#gd-off)' : sink ? 'url(#cn-far)' : 'url(#cn-out)'} />
      </g>
    {/each}
    {#if f.separator !== null}<line class="split" x1={f.x.a0} x2={f.x.w1} y1={f.separator} y2={f.separator} />{/if}
    {#each f.rows as r (rowKey(r.item))}
      <Row row={r} x={f.x} {now} {narrow} {several} mute={mute.has(r.item.connect)} picked={picked === rowKey(r.item)} again={again === rowKey(r.item)} onpick={() => onpick(r.item)} />
    {/each}
    {#if f.rest}
      <text class="b" x={f.x.c0 + 30} y={f.rest.y} data-testid="connect-rest">{tn(f.rest.running ? 'clist.rest.running' : 'clist.rest', f.rest.n)}</text>
    {/if}

    {#each signs as s, i (s.id)}
      {@const sx = signs.slice(0, i).reduce((a, p) => a + p.text.length * 7 + 56, 14)}
      <rect x={sx} y={f.h - 24} width="24" height="11" rx="3" fill={s.fill} class="sign {s.id}" />
      <text class="m" x={sx + 32} y={f.h - 14}>{s.text}</text>
    {/each}
  {/snippet}
</DrawBox>

<style>
  .split {
    stroke: var(--border-strong);
  }
  .sign.run {
    stroke: color-mix(in srgb, var(--ok) 55%, var(--surface));
  }
</style>
