<script lang="ts">
  // One connector: where its data come from, the connector and its tasks, where they go, then its seven days and what is not read. A failed
  // row says the words of its cause; a calm one is low, then a thin line.
  import DrawObject from '../../components/group/draw/DrawObject.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Task from '../../components/connect/draw/Task.svelte';
  import type { ConnectorItem } from '../../lib/api/ecosystem';
  import { ageTone, outsideOf } from '../../lib/connectSay';
  import { fitMiddle } from '../../lib/fitText';
  import { quoted } from '../../lib/format';
  import { count, DASH, kilo, when } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { tip } from '../../lib/tip';
  import { BIG, stateWord } from './say';
  import { waits, type ConnectFrame, type Row } from './frame';
  import Week from './Week.svelte';

  let {
    row,
    x,
    now,
    narrow,
    picked,
    again,
    several,
    mute,
    onpick,
  }: {
    row: Row;
    x: ConnectFrame['x'];
    /** ms. */
    now: number;
    narrow: boolean;
    picked: boolean;
    /** Chosen by a click: the next one opens its page. */
    again: boolean;
    /** Several Connect clusters: the name of its own is under that of the connector. */
    several: boolean;
    /** Its Connect cluster does not answer: the row is that of its last reading. */
    mute: boolean;
    onpick: () => void;
  } = $props();

  const c = $derived(row.item);
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const cut = (text: string, width: number, size = 13, weight = 400) => fitMiddle(text, width, `${weight} ${size}px ${family}`);

  const down = $derived(c.tasks.filter((k) => k.state !== 'RUNNING').length);
  const stopped = $derived(down ? tn('clist.row.stopped', down, { total: count(c.tasks.length) }) : t('clist.row.connectorFailed'));
  const cause = $derived(c.cause_text ?? t('clist.row.unknownCause'));
  const since = $derived(
    c.failed_since === undefined ? t('clist.row.failed') : t(c.failed_since_at_least ? 'clist.row.sinceAtLeast' : 'clist.row.since', { time: when(c.failed_since / 1000, now / 1000) }),
  );
  const tone = $derived(ageTone(c.behind_ms));

  /** What stands at one end: Kafka on one side, the outside system on the other (a sink reads Kafka, a source writes to it). */
  function end(left: boolean): { icon: Picto; title: string; sub?: string } {
    const kafka = left === (c.type === 'sink');
    if (kafka) {
      const more = c.topics_total - 1;
      return { icon: 'messages', title: c.topics[0] ?? DASH, sub: more > 0 ? tn('clist.row.moreTopics', more) : t('clist.row.topic') };
    }
    return { icon: 'disk', title: outsideOf(c.outside, { t }) ?? DASH, sub: c.outside?.place };
  }
  const ends = $derived([
    { side: 'from', x0: x.a0, x1: x.a1, v: end(true) },
    { side: 'to', x0: x.z0, x1: x.z1, v: end(false) },
  ]);

  const lagWords = $derived.by(() => {
    if (row.kind === 'off') return t('clist.row.nothing');
    const calm = c.failures_7d ? tn('clist.row.failures', c.failures_7d) : t('clist.row.noFailure');
    if (c.lag === undefined) return calm;
    if (c.lag >= BIG) return t('clist.row.unread', { v: kilo(c.lag) });
    const unread = t('clist.row.unread', { v: count(c.lag) });
    return narrow ? unread : `${unread}, ${calm}`;
  });
  const nameRoom = $derived(narrow ? 196 : 238);
  const lineRoom = $derived(narrow ? 176 : 210);
</script>

<DrawPick label={c.name} pressed={picked} zoom={again ? { x: x.w1 - 6, y: row.y + 8, name: c.name, open: true } : undefined} {onpick} data-testid="connect-row" data-connector={c.name} data-connect={c.connect} data-state={c.health}>
  <g class:mute>
    <rect class="hit" x={x.a0 - 7} y={row.y} width={x.w1 - x.a0 + 14} height={row.h} />
    {#if picked && row.kind !== 'bad'}<rect class="chosen" x={x.a0 - 7} y={row.y + 1} width={x.w1 - x.a0 + 14} height={row.h - 2} rx="8" />{/if}

    {#each ends as e (e.side)}
      <g data-anchor={e.side === 'from' ? 'source' : 'cible'}>
      {#if row.endH >= 44}
        <DrawObject x={e.x0} y={row.cy - row.endH / 2} w={e.x1 - e.x0} h={row.endH} icon={e.v.icon} title={e.v.title} sub={e.v.sub} size={13} />
      {:else}
        <g use:tip={[e.v.title, e.v.sub].filter(Boolean).join('\n')}>
          <DrawPicto name={e.v.icon} x={e.x0 + 6} y={row.cy - 7} size={14} />
          <text x={e.x0 + 28} y={row.cy + 4.5}>{cut(e.v.title, e.x1 - e.x0 - 34)}</text>
        </g>
      {/if}
      </g>
    {/each}

    {#if row.kind === 'bad'}
      <rect class="failed" data-anchor="connecteur" class:picked x={x.c0} y={row.y + 5} width={x.c1 - x.c0} height={row.h - 10} rx="10" />
      <DrawPicto name="plug" x={x.c0 + 12} y={row.y + 15} size={row.big ? 24 : 18} />
      <g use:tip={c.name}><text class="b" x={x.c0 + (row.big ? 46 : 38)} y={row.y + 32} font-size="15">{cut(c.name, x.c1 - x.c0 - 60, 15, 600)}</text></g>
      {#if row.big}
        <g use:tip={several ? c.connect : ''}><text class="bad" x={x.c0 + 46} y={row.y + 50}>{cut(several ? `${c.connect} · ${since}` : since, x.c1 - x.c0 - 60)}</text></g>
        {#each row.tasks as b (b.task.id)}<Task task={b.task} x={b.x} y={b.y} w={b.w} h={b.h} cause={b.task.state === 'FAILED' ? c.cause_text : undefined} />{/each}
        {#if row.more}<text class="m" x={x.c1 - 14} y={row.y + 32} text-anchor="end">{tn('clist.row.moreTasks', row.more)}</text>{/if}
        <g use:tip={cause}><text class="b" x={x.c0 + 14} y={row.y + 118}>{quoted(cut(cause, x.c1 - x.c0 - 52, 13, 600))}</text></g>
      {:else}
        <g use:tip={cause}><text class="bad" x={x.c0 + 38} y={row.y + 49}>{cut(cause, x.c1 - x.c0 - 52)}</text></g>
      {/if}
    {:else}
      {#if row.boxed}<rect class="calm" data-anchor="connecteur" class:waiting={waits(c)} x={x.c0} y={row.cy - row.endH / 2} width={x.c1 - x.c0} height={row.endH} rx="9" />{/if}
      <DrawPicto name="plug" x={x.c0 + 10} y={row.cy - (row.boxed ? 10 : 7)} size={row.boxed ? 20 : 14} />
      <g use:tip={several ? `${c.name}\n${c.connect}` : c.name}>
        <text class:b={row.boxed} class:warn={waits(c) && !row.boxed} x={x.c0 + (row.boxed ? 38 : 30)} y={row.cy + (row.boxed ? -2 : 4.5)}>{cut(c.name, (row.boxed ? nameRoom - 46 : lineRoom - 34), 13, row.boxed ? 600 : 400)}</text>
      </g>
      {#if row.boxed}
        <text class={waits(c) ? 'warn' : row.kind === 'off' || c.health !== 'RUNNING' ? 'm' : 'ok'} x={x.c0 + 38} y={row.cy + 15}>{several ? cut(`${stateWord(c)} · ${c.connect}`, nameRoom - 46) : stateWord(c)}</text>
      {/if}
      {#each row.tasks as b (b.task.id)}<Task task={b.task} x={b.x} y={b.y} w={b.w} h={b.h} named={row.boxed} />{/each}
      {#if row.more}<text class="m" x={x.c1 - 6} y={row.cy - row.h / 2 + 10} text-anchor="end" font-size="12">+{row.more}</text>{/if}
    {/if}

    <g data-anchor="semaine">
    {#if row.kind === 'bad'}
      <Week item={c} x0={x.w0} x1={x.w1} y={row.cy - 20} h={18} {now} />
      {#if c.lag !== undefined}
        <text class="b bad" x={x.w0} y={row.cy + 18} font-size="15">{t('clist.row.unread', { v: kilo(c.lag) })}</text>
        <text class="m" x={x.w0} y={row.cy + 35}>{stopped}</text>
      {:else}
        <text class="b bad" x={x.w0} y={row.cy + 18}>{stopped}</text>
      {/if}
    {:else}
      <Week item={c} x0={x.w0} x1={x.w1} y={row.cy - (row.boxed ? 16 : 5)} h={row.boxed ? 14 : 10} {now} />
      {#if row.boxed}<text class="m" class:bad={tone === 'bad'} class:warn={tone === 'warn'} x={x.w0} y={row.cy + 15}>{lagWords}</text>{/if}
    {/if}
    </g>
  </g>
</DrawPick>

<style>
  .hit {
    fill: transparent;
  }
  .chosen {
    fill: color-mix(in srgb, var(--accent) 4%, var(--surface));
    stroke: var(--accent);
    stroke-width: 2;
  }
  .failed {
    fill: color-mix(in srgb, var(--bad) 7%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .failed.picked {
    stroke: var(--accent);
  }
  .calm {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .calm.waiting {
    fill: color-mix(in srgb, var(--warn) 7%, var(--surface));
    stroke: var(--warn);
    stroke-width: 2;
  }
  .mute {
    opacity: 0.55;
  }
  text.ok {
    fill: var(--ok-ink);
  }
</style>
