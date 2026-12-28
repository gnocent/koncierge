<script lang="ts">
  // « Now » of a share group: a reservoir a partition, as high as what waits and coloured by the age of its oldest message, and under
  // them the members, with a mark on each partition they may read. A line goes down from a partition to its last reader.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { fitEnd, textWidth } from '../../../lib/fitText';
  import { num } from '../../../lib/format';
  import { partitionKey, type Chosen } from '../../../lib/groupChoice';
  import { agePaint } from '../../../lib/groupDraw';
  import { count, span, when } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { reading, span as covered } from '../../../lib/readout';
  import type { Tank, MemberLine, ShareFrame } from './frame';

  let { f, w, labels, opens, host, gone, now, onpick }: {
    f: ShareFrame;
    w: number;
    /** The short name of each member, by its id. */
    labels: Map<string, string>;
    /** The partitions whose age is « at least ». */
    opens: Set<string>;
    /** The machine chosen. */
    host: string | null;
    /** The last members that left, when the events say so. */
    gone: { at: number; n: number } | null;
    now: number;
    onpick: (c: Chosen) => void;
  } = $props();

  const n = $derived(f.now!);
  const d = $derived(f.day);
  const several = $derived(new Set(n.tanks.map((k) => k.topic)).size > 1);
  const value = $derived(d.x1 + 14);
  /** « reads n partitions »: what precedes the count, the count, what follows. */
  const readsSaid = (reads: number) => {
    const said = tn('gshare.tanks.reads', reads, { total: count(f.partitions) });
    const n = num(reads);
    const cut = said.indexOf(n);
    return [said.slice(0, cut), n, said.slice(cut + n.length)];
  };
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const font = (size: number) => `${size}px ${family}`;
  const nameOf = (m: MemberLine) => labels.get(m.id) ?? m.client;
  const colour = (k: Tank) => (k.lag === 0 ? agePaint(0) : k.age === null ? 'var(--muted)' : agePaint(k.age));
  const title = (k: Tank) => (k.partition === null ? k.topic : `p${k.partition}`);
  const pick = (k: Tank) => onpick(k.partition === null ? { kind: 'topic', key: k.topic } : { kind: 'partition', key: partitionKey(k.topic, k.partition) });
  /** The age beside a reservoir, the shorter form where the column is narrow. */
  const age = (k: Tank, room: number) => {
    if (k.age === null) return '';
    const said = t(opens.has(k.key) ? 'gshare.top.over' : 'gshare.top.age', { d: span(k.age) });
    return textWidth(said, font(12)) <= room || !opens.has(k.key) ? said : `> ${span(k.age)}`;
  };
  const said = (k: Tank) => [title(k), k.lag === null ? t('gshare.tanks.unknown') : tn('gshare.tanks.waits', k.lag, { count: count(k.lag) }), k.lag ? age(k, 999) : ''].filter(Boolean).join(', ');
  // What a reservoir holds now, under the pointer.
  const read = (k: Tank) => () => ({
    when: covered(now * 1000, 0),
    lines: [
      { colour: colour(k), name: t('gshare.day.waits'), value: k.lag === null ? null : count(k.lag) },
      { colour: colour(k), name: t('gshare.table.oldest'), value: k.lag === 0 ? t('gshare.top.upToDate') : k.age === null ? null : `${opens.has(k.key) ? '≥ ' : ''}${span(k.age)}` },
    ],
    more: title(k),
  });
  const level = (k: Tank, x: number) => {
    const y = n.base - k.level, q = n.tw / 2 - 1;
    return `M${x + 1} ${y}q${n.tw / 4} -4 ${q} 0t${q} 0V${n.base - 9}a8 8 0 0 1 -8 8H${x + 9}a8 8 0 0 1 -8 -8Z`;
  };
  const height = $derived(n.members.length ? n.rows + n.members.length * n.line : n.base + 12);
  const middle = $derived(n.empty ? (n.empty.y0 + n.empty.y1) / 2 : 0);
  const radius = $derived(Math.min(10, n.line / 2 - 1));
</script>

<g data-testid="group-share-now">
  <linearGradient id="sh-glass" x1="0" x2="1"><stop offset="0" class="shade" /><stop offset="0.35" class="paper" /><stop offset="1" class="shade" /></linearGradient>
  <radialGradient id="sh-dot"><stop offset="0" class="paper" /><stop offset="1" class="dot" /></radialGradient>

  <line class="sep" x1="14" x2={w - 14} y1={n.top - 6} y2={n.top - 6} />
  <text class="b" x="14" y={n.top + 15}>{t('gshare.tanks.now')}</text>
  <text class="b" x="14" y={n.base - n.th / 2 - 3}>{t(f.byTopic ? 'gshare.tanks.topics' : 'gshare.tanks.partitions')}</text>
  <text class="m" x="14" y={n.base - n.th / 2 + 14}>{t('gshare.tanks.waiting')}</text>

  {#each n.tanks as k, i (k.key)}
    {@const mid = k.x + n.tw / 2}
    {@const tx = k.x + n.tw + (n.tw < 40 ? 5 : 10)}
    {@const room = k.col + n.cw - tx}
    <DrawPick label={said(k)} pressed={k.chosen} onpick={() => pick(k)} data-testid="group-share-tank" data-partition={k.key} data-state={k.state}>
      <rect class={k.chosen ? 'chosen' : 'hit'} x={k.col + 1} y={n.top + 1} width={Math.max(0, n.cw - 4)} height={height - n.top} rx="10" />
      {#if k.drop !== null}<line class="drop" x1={mid} x2={mid} y1={n.base} y2={k.drop} style:stroke={colour(k)} />{/if}
      <linearGradient id="sh-t{i}" x1="0" x2="1">
        <stop offset="0" style:stop-color={colour(k)} stop-opacity="0.7" /><stop offset="0.45" style:stop-color={colour(k)} stop-opacity="0.34" /><stop offset="1" style:stop-color={colour(k)} stop-opacity="0.74" />
      </linearGradient>
      <g use:reading={{ n: 1, x0: k.x, x1: k.x + n.tw, read: read(k) }}>
        <rect class="glass" x={k.x} y={n.base - n.th} width={n.tw} height={n.th} rx="9" fill={k.lag === null ? 'url(#gd-missing)' : 'url(#sh-glass)'} />
        {#if k.level}<path d={level(k, k.x)} fill="url(#sh-t{i})" />{/if}
      </g>
      <text class="b" x={k.x} y={n.top + 18} font-size="15">{f.byTopic ? fitEnd(k.topic, n.cw - 12, `600 ${font(15)}`) : title(k)}{#if several && !f.byTopic}<tspan class="m" dx="6" font-size="12">{fitEnd(k.topic, n.cw - 46, font(12))}</tspan>{/if}</text>
      {#if k.lag === 0}
        <text class="b ok" x={tx} y={n.base - n.th / 2 + 5} font-size="13">{t('gshare.top.upToDate')}</text>
      {:else}
        <text class="b" class:bad={k.state === 'bad'} class:warn={k.state === 'warn'} x={tx} y={n.base - n.th / 2 - 2} font-size="13">{count(k.lag)}</text>
        <text class:bad={k.state === 'bad'} class:warn={k.state === 'warn'} x={tx} y={n.base - n.th / 2 + 15} font-size="12">{age(k, room)}</text>
      {/if}
    </DrawPick>
  {/each}

  {#each n.members as m, j (m.id)}
    <g data-testid="group-share-reader" data-member={m.id}>
      <line class="sep" class:on={host === m.host} x1="14" x2={w - 14} y1={m.y - n.line / 2} y2={m.y - n.line / 2} />
      <DrawPicto name="people" x={14} y={m.y - 11} size={22} />
      {#if n.line >= 32}
        <text class="b" x="46" y={m.y - 2}>{fitEnd(nameOf(m), d.x0 - 52, `600 ${font(13)}`)}</text>
        <text class="m" x="46" y={m.y + 14} font-size="12">{m.host}</text>
      {:else}
        <text class="b" x="46" y={m.y + 4.5}>{fitEnd(nameOf(m), d.x0 - 52, `600 ${font(13)}`)}</text>
      {/if}
      {#each n.tanks as k (k.key)}
        {#if k.readers.includes(j)}
          {@const x = k.x + n.tw / 2}
          <circle class="mark" cx={x} cy={m.y} r={radius} fill="url(#sh-dot)" />
          <path class="tick" d="M{x - 4} {m.y + 0.3}l3 3.4l5.5 -6.6" />
        {/if}
      {/each}
      <text x={value} y={m.y + 4.5}>{#each readsSaid(m.reads) as part, i (i)}<tspan font-weight={i === 1 ? 700 : undefined}>{part}</tspan>{/each}</text>
    </g>
  {/each}

  {#if n.empty}
    {@const cx = (n.empty.x0 + n.empty.x1) / 2}
    <g data-testid="group-share-nobody">
      <rect x={n.empty.x0} y={n.empty.y0} width={n.empty.x1 - n.empty.x0} height={Math.max(0, n.empty.y1 - n.empty.y0)} rx="10" fill="url(#gd-missing)" opacity="0.45" />
      <rect class="box" x={cx - 190} y={middle - 28} width="380" height="56" rx="10" />
      <text class="b bad" x={cx} y={gone ? middle - 5 : middle + 5} font-size="15" text-anchor="middle">{t('gshare.tanks.nobody')}</text>
      {#if gone}<text class="m" x={cx} y={middle + 14} text-anchor="middle">{tn('gshare.tanks.left', gone.n, { time: when(gone.at, now) })}</text>{/if}
      <text class="b" x="14" y={middle + 4}>{t('gshare.tanks.members')}</text>
    </g>
  {/if}
  {#if f.byTopic}
    <text class="m" x={d.x0} y={f.h - 24} data-testid="group-share-by-topic">{t('gshare.tanks.byTopic')}</text>
  {/if}
</g>

<style>
  .shade {
    stop-color: color-mix(in srgb, var(--accent) 12%, var(--surface));
  }
  .paper {
    stop-color: var(--surface);
  }
  .dot {
    stop-color: color-mix(in srgb, var(--series-2) 32%, var(--surface));
  }
  .hit {
    fill: transparent;
  }
  .chosen {
    fill: color-mix(in srgb, var(--accent) 5%, transparent);
    stroke: var(--accent);
    stroke-width: 2;
  }
  .sep {
    stroke: var(--border);
  }
  .sep.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .drop {
    stroke-width: 5;
    stroke-linecap: round;
    opacity: 0.55;
  }
  .glass {
    stroke: var(--border-strong);
  }
  .mark {
    stroke: var(--series-2);
    stroke-width: 1.6;
  }
  .tick {
    fill: none;
    stroke: color-mix(in srgb, var(--series-2) 55%, var(--text));
    stroke-width: 1.8;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  g :global(text.ok) {
    fill: var(--ok-ink);
  }
</style>
