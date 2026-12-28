<script lang="ts">
  // The drawing by worker: who holds which tasks, against the equal share. A block opens nothing: it chooses its connector.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Task from '../../components/connect/draw/Task.svelte';
  import type { ConnectHealthCluster, ConnectorItem } from '../../lib/api/ecosystem';
  import { fitMiddle } from '../../lib/fitText';
  import { tint } from '../../lib/groupDraw';
  import { count, DASH } from '../../lib/groupSay';
  import { t, tk, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { rowKey } from './say';
  import { workersFrame, workersHeight, type WorkerRow } from './workers';

  let {
    health,
    items,
    picked,
    again,
    onpick,
  }: {
    health: ConnectHealthCluster[];
    items: ConnectorItem[];
    /** `rowKey` of the chosen connector. */
    picked: string | null;
    /** The one chosen by a click: the next one opens its page. */
    again: string | null;
    onpick: (c: ConnectorItem) => void;
  } = $props();

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const cut = (text: string, width: number, weight = 400) => fitMiddle(text, width, `${weight} 13px ${family}`);
  const several = $derived(health.length > 1);
  const name = (row: WorkerRow) => (row.id === null ? t('clist.workers.none') : row.id.replace(/:8083$/, ''));
  /** Its port and what its address said; nothing when nothing did. */
  function says(row: WorkerRow): string {
    const port = row.id?.split(':')[1];
    if (!row.health || !port) return '';
    return t('clist.workers.port', { port, state: row.health === 'healthy' ? t('clist.workers.answers') : tk(`connect.health.state.${row.health}`, {}, row.health) });
  }
  const under = (row: WorkerRow) => [says(row), several ? row.connect : '', row.suspect ? t('clist.workers.suspect') : '', row.reachable ? '' : t('clist.workers.silent')].filter(Boolean).join(' · ');
  /** Its part of the tasks of its Connect cluster; nothing when it has none. */
  function share(row: WorkerRow): string {
    const all = health.find((c) => c.name === row.connect);
    const total = (all?.workers.reduce((s, k) => s + Object.values(k.tasks).reduce((a, b) => a + b, 0), 0) ?? 0) + (all?.unassigned_tasks ?? 0);
    return total ? t('clist.workers.share', { p: Math.round((row.total / total) * 100), name: row.connect }) : '';
  }
  const load = (row: WorkerRow) => (row.failed ? tn('clist.workers.failed', row.failed) : row.id === null ? DASH : row.less > 0 ? t('clist.workers.less', { n: count(row.less) }) : t('clist.workers.busiest'));
</script>

<DrawDefs />
<DrawBox label={t('clist.title')} minW={900} minH={Math.max(420, workersHeight(health))}>
  {#snippet children(w, h)}
    {@const f = workersFrame({ health, items, w, h, narrow: w < 1050 })}
    <text class="m" x={f.x.n0} y="24">{t('clist.head.worker')}</text>
    <text class="m" x={f.x.b0} y="24">{t('clist.head.tasks')}</text>
    {#each f.rows as row (`${row.connect} ${row.id}`)}
      {@const c = row.y + row.h / 2}
      {@const bh = Math.min(66, row.h - 18)}
      <g class:mute={!row.reachable} data-testid="connect-worker" data-worker={row.id ?? ''} data-connect={row.connect}>
        <rect class="line" class:bad={row.failed > 0} x={f.x.n0} y={row.y + 4} width={f.x.e - f.x.n0} height={row.h - 8} rx="10" />
        <DrawPicto name="host" x={f.x.n0 + 14} y={c - 13} size={26} />
        <g use:tip={row.id ?? ''}><text class="b" x={f.x.n0 + 52} y={under(row) ? c - 3 : c + 5} font-size="15">{cut(name(row), f.x.b0 - f.x.n0 - 62, 600)}</text></g>
        {#if under(row)}<g use:tip={under(row)}><text class={row.suspect ? 'warn' : 'm'} x={f.x.n0 + 52} y={c + 15}>{cut(under(row), f.x.b0 - f.x.n0 - 62)}</text></g>{/if}
        {#each row.blocks as b (`${rowKey(b.item)} ${b.task.id}`)}
          <DrawPick label={`${b.item.name} ${t('csay.task.name', { id: b.task.id })}`} pressed={picked === rowKey(b.item)} zoom={again === rowKey(b.item) ? { x: b.x + b.w - 5, y: c - bh / 2 + 5, name: b.item.name, open: true } : undefined} onpick={() => onpick(b.item)} data-testid="connect-worker-held" data-connector={b.item.name}>
            <Task task={b.task} x={b.x} y={c - bh / 2} w={b.w} h={bh} named={false} />
            {#if picked === rowKey(b.item)}<rect class="chosen" x={b.x} y={c - bh / 2} width={b.w} height={bh} rx="6" />{/if}
            {#if b.w > 90}
              {@const broken = b.task.state === 'FAILED'}
              {#if broken}<rect class="plate" x={b.x + 7} y={c - 20} width={Math.min(b.w - 14, 180)} height="40" rx="6" />{/if}
              <g use:tip={b.item.name}><text class="b" x={b.x + 13} y={c - 4}>{cut(b.item.name, Math.min(b.w - 24, 168), 600)}</text></g>
              <text class={broken ? 'b bad' : 'm'} x={b.x + 13} y={c + 13}>{t('csay.task.name', { id: b.task.id })}{broken ? `, ${t('csay.task.failed')}` : ''}</text>
            {/if}
          </DrawPick>
        {/each}
        {#if row.other}
          <g use:tip={tn('clist.workers.other', row.other.n)}>
            <rect class="other" x={row.other.x} y={c - bh / 2} width={row.other.w} height={bh} rx="6" />
            {#if row.other.w > 110}<text class="m" x={row.other.x + 10} y={c + 4.5}>{tn('clist.workers.other', row.other.n)}</text>{/if}
          </g>
        {/if}
        <g use:tip={share(row)}>
          <text class="b" x={f.x.e - 14} y={c - 3} font-size="15" text-anchor="end">{tn('clist.workers.tasks', row.total)}</text>
          <text class={row.failed ? 'b bad' : 'm'} x={f.x.e - 14} y={c + 15} text-anchor="end">{load(row)}</text>
        </g>
      </g>
    {/each}
    {#each f.fair as l (l.connect)}
      <line class="fair" x1={l.x} x2={l.x} y1={l.y0} y2={l.y1} />
      <text class="b" x={l.x} y={l.y0 - 6} text-anchor="middle">{t('clist.sign.fair')}</text>
    {/each}
    {@const signs = [
      { id: 'run', fill: tint('ok', 'chip'), text: t('clist.sign.task') },
      { id: 'bad', fill: 'url(#gd-stuck)', text: t('clist.state.failed') },
      ...(items.some((i) => i.tasks.some((k) => k.state === 'PAUSED')) ? [{ id: 'off', fill: 'url(#gd-off)', text: t('clist.state.paused') }] : []),
    ]}
    {#each signs as s, i (s.id)}
      {@const sx = signs.slice(0, i).reduce((a, p) => a + p.text.length * 7 + 56, 14)}
      <rect x={sx} y={f.h - 24} width="24" height="11" rx="3" fill={s.fill} />
      <text class="m" x={sx + 32} y={f.h - 14}>{s.text}</text>
    {/each}
    {@const last = signs.reduce((a, p) => a + p.text.length * 7 + 56, 14)}
    <line class="fair" x1={last + 2} x2={last + 2} y1={f.h - 25} y2={f.h - 12} />
    <text class="m" x={last + 12} y={f.h - 14}>{t('clist.sign.fair')}</text>
  {/snippet}
</DrawBox>

<style>
  .line {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .line.bad {
    fill: color-mix(in srgb, var(--bad) 4%, var(--surface));
    stroke: var(--bad);
    stroke-width: 1.6;
  }
  .plate {
    fill: var(--surface);
    opacity: 0.94;
  }
  .other {
    fill: color-mix(in srgb, var(--muted) 14%, var(--surface));
    stroke: var(--border-strong);
    stroke-dasharray: 3 2.5;
  }
  .chosen {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2;
  }
  .fair {
    stroke: var(--text);
    stroke-width: 1.6;
    pointer-events: none;
  }
  .mute {
    opacity: 0.55;
  }
</style>
