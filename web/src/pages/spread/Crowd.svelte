<script module lang="ts">
  import Loupe from '../../components/group/draw/Loupe.svelte';
  import { nextSaid, type Next } from '../../lib/again.svelte';
  import { useZoom } from '../../lib/zoomContext';
  import type { CrowdRack } from './facts';

  const TOP = 56;
  const HEAD = 28;
  const GAP = 12;
  const ROW = 24;
  // The line of the dots is as high as a row and a half.
  const linesOf = (r: CrowdRack) => r.rows.length + (r.rest.length ? 1.5 : 0);
  export const crowdHeight = (racks: CrowdRack[]) => TOP + racks.reduce((n, r) => n + HEAD + 6 + GAP + linesOf(r) * ROW, 0);
</script>

<script lang="ts">
  // A crowd: in each rack a line for who stands out, the brokers of a machine alike on one, and all the others on one line, a dot each.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../components/group/draw/Zone.svelte';
  import { fitMiddle } from '../../lib/fitText';
  import { rackTint } from '../../lib/groupDraw';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import Cells, { geometry } from './Cells.svelte';
  import type { Column, Line, Row, SpreadFacts } from './facts';

  interface Props {
    facts: SpreadFacts;
    racks: CrowdRack[];
    w: number;
    h: number;
    openId: number | null;
    say: (m: Column, v: number | undefined) => string;
    /** `machine`: the line is that of a whole machine. */
    onpick: (id: number, machine?: string) => void;
    onmeasure: (m: Column) => void;
  }

  let { facts, racks, w, h, openId, say, onpick, onmeasure }: Props = $props();
  const zoom = useZoom();

  const x0 = 168;
  const settingsW = 100;
  const g = $derived(geometry(x0, w - 20 - settingsW, facts.cols.length, settingsW));
  const names = $derived(racks.map((r) => r.name));
  const rh = $derived(Math.max(ROW, (h - TOP - racks.length * (HEAD + 6 + GAP)) / Math.max(1, racks.reduce((n, r) => n + linesOf(r), 0))));
  const blocks = $derived.by(() => {
    let y = TOP;
    return racks.map((r) => {
      const at = { ...r, y, h: HEAD + 6 + linesOf(r) * rh };
      y += at.h + GAP;
      return at;
    });
  });
  const name = (m: Column) => t(`spreadScreen.col.${m}`).toLowerCase();
  const nameOf = (r: Row) => r.machine || t('spreadScreen.fig.broker', { id: r.lines[0]!.id });
  // A row of a machine opens the broker the verdict names when it is one of its own.
  const pickOf = (r: Row) => r.lines.find((l) => l.id === facts.worst?.id)?.id ?? r.lines[0]!.id;
  /** A line of a machine stands for one of its brokers: its second click opens the machine it names. */
  const nextOf = (r: Row, id: number): Next | undefined => {
    const next = zoom(id);
    return next && r.machine ? { name: r.machine, open: true } : next;
  };
  const copiedOf = (r: Row) => {
    const l = r.lines.find((x) => x.copied);
    return l ? `${t('spreadScreen.fig.broker', { id: l.id })}. ${t('spreadScreen.copied', { v: say('bytes_in', l.copied!.value), median: say('bytes_in', l.copied!.times ? l.copied!.value / l.copied!.times : 0) })}` : '';
  };
  const dot = (l: Line, m: Column) => {
    const words = t('spreadScreen.valueOf', { id: l.id, v: `${name(m)} ${say(m, l.cells[m]?.value)}` });
    return l.copied ? `${words}. ${t('spreadScreen.copied', { v: say('bytes_in', l.copied.value), median: say('bytes_in', l.copied.times ? l.copied.value / l.copied.times : 0) })}` : words;
  };
  const key = (e: KeyboardEvent, act: () => void) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    act();
  };
</script>

<defs>
  <linearGradient id="spread-crowd-band" x1="0" x2="1"><stop offset="0" class="s" stop-opacity="0.04" /><stop offset="0.5" class="s" stop-opacity="0.11" /><stop offset="1" class="s" stop-opacity="0.04" /></linearGradient>
</defs>

{#each facts.cols as c, k (c.id)}
  <g class="pick" data-anchor="tetes" font-size="13" role="button" tabindex="0" aria-label={t('spreadScreen.measure', { what: name(c.id) })} data-testid="spread-head-{c.id}" onclick={() => onmeasure(c.id)} onkeydown={(e) => key(e, () => onmeasure(c.id))}>
    <rect x={g.left(k)} y="4" width={g.cw - 6} height="44" class="hit" />
    <text class="b" x={g.left(k) + 4} y="17">{t(`spreadScreen.col.${c.id}`)}</text>
    <text class="m" x={g.left(k) + 4} y="32">{say(c.id, c.measure?.median)}</text>
    {#if c.mean !== undefined}<text class="m" x={g.left(k) + 4} y="48" font-size="12" data-testid="spread-mean-{c.id}">{t('spreadScreen.meanOf', { v: say(c.id, c.mean) })}</text>{/if}
  </g>
{/each}
<text class="b" x={g.x1 + 10} y="17" font-size="13">{t('spreadScreen.col.settings')}</text>
<text class="m" x={g.x1 + 10} y="32" font-size="13">{facts.settings ? t('spreadScreen.alike', { n: facts.settings.tracked - facts.settings.differ }) : '—'}</text>
<text class="m" x="14" y="32" font-size="13">{t('spreadScreen.usual')}</text>

{#each blocks as b (b.name)}
  <Zone x={4} y={b.y} w={w - 8} h={b.h} tint={rackTint(b.name, names)} icon="rack" title={b.name} />
  {#each b.rows as r, i (r.lines[0]!.id)}
    <rect class="odd" x="10" y={b.y + HEAD + i * rh + 1} width={w - 20} height={rh - 2} rx="8" />
  {/each}
  {#each facts.cols as c, k (c.id)}
    {#if c.mean !== undefined}<path class="mean" d="M{g.X(c, k, c.mean)} {b.y + HEAD}v{b.h - HEAD - 4}" />{/if}
    {#if c.measure?.lo !== undefined && c.measure.hi !== undefined}
      <rect class="stripe" x={g.X(c, k, c.measure.lo) - 3} y={b.y + HEAD} width={Math.max(8, g.X(c, k, c.measure.hi) - g.X(c, k, c.measure.lo) + 6)} height={b.h - HEAD - 4} />
    {/if}
  {/each}
  {#each b.rows as r, i (r.lines[0]!.id)}
    {@const y = b.y + HEAD + i * rh + rh / 2}
    {@const id = pickOf(r)}
    {@const next = nextOf(r, id)}
    {@const lost = r.state === 'lost' || r.state === 'fenced'}
    <g data-anchor="broker" data-objet={r.lines.map((l) => l.id).join('|')} class="pick" font-size="13" role="button" tabindex="0" aria-label={r.machine ? t('spreadScreen.openMachine', { name: r.machine }) : t('spreadScreen.open', { id })} aria-pressed={openId === id} use:tip={next ? nextSaid(next) : ''} data-testid={r.machine ? `spread-machine-${r.machine}` : `spread-broker-${id}`} data-state={r.state} onclick={() => onpick(id, r.machine)} onkeydown={(e) => key(e, () => onpick(id, r.machine))}>
      <rect x="10" y={y - rh / 2 + 1} width={w - 20} height={rh - 2} rx="8" class="hit" class:on={openId === id} />
      {#if next}<Loupe x={w - 30} y={y - rh / 2 + 14} />{/if}
      <DrawPicto name={r.machine ? 'machine' : 'broker'} x={18} y={y - 8} />
      <g use:tip={copiedOf(r) || nameOf(r)}>
        <text class={lost ? 'b bad' : 'b'} x="40" y={y + 4.5}>{fitMiddle(nameOf(r), 80, '600 13px sans-serif')}</text>
      </g>
      <text class="m" x={x0 - 2} y={y + 4.5} text-anchor="end">{r.machine ? tn('spreadScreen.all', r.lines.length) : fitMiddle(r.lines[0]!.machine.replace(/^kafka-/, ''), 62, '13px sans-serif')}</text>
      <Cells {facts} row={{ ids: r.lines.map((l) => l.id), name: nameOf(r), cells: r.cells, settings: r.settings, state: r.state, lostSince: r.lines[0]!.lost_since, drainedAt: r.lines[0]!.drained_at }} {g} {y} {rh} {say} />
    </g>
  {/each}
  {#if b.rest.length}
    {@const tall = rh * 1.5}
    {@const y = b.y + HEAD + b.rows.length * rh + tall / 2}
    {#if !b.rows.length}<rect x="10" y={y - tall / 2} width={w - 20} height={tall} fill="none" pointer-events="none" data-anchor="broker" />{/if}
    <text class="m" x="18" y={y + 4.5} font-size="13">{tn('spreadScreen.rest', b.rest.length)}</text>
    {#each facts.cols as c, k (c.id)}
      {@const none = b.rest.filter((l) => !l.cells[c.id]).length}
      {#if none}<text class="m" x={g.left(k) + 4} y={y + tall / 2 - 3} font-size="12" data-testid="spread-unread-{c.id}">{tn('spreadScreen.noValue', none)}</text>{/if}
      {#each b.rest as l, i (l.id)}
        {@const cell = l.cells[c.id]}
        {#if cell}
          <g class="pick" role="button" tabindex="-1" data-objet={String(l.id)} aria-label={t('spreadScreen.open', { id: l.id })} data-testid="spread-dot-{l.id}-{c.id}" use:tip={dot(l, c.id)} onclick={() => onpick(l.id)} onkeydown={(e) => key(e, () => onpick(l.id))}>
            <circle class="dot" class:estimated={cell.estimated} class:on={openId === l.id} cx={g.X(c, k, cell.value)} cy={y - (none ? 7 : 0) + ((((i * 7) % 11) / 10 - 0.5) * (tall - (none ? 26 : 14)))} r="3" />
          </g>
        {/if}
      {/each}
    {/each}
  {/if}
{/each}

<style>
  .pick {
    cursor: pointer;
  }
  .pick:focus-visible > .hit {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .hit {
    fill: transparent;
  }
  .hit.on {
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .odd {
    fill: var(--panel);
    opacity: 0.78;
  }
  .stripe {
    fill: url(#spread-crowd-band);
  }
  .mean {
    stroke: var(--muted);
    stroke-width: 1;
    pointer-events: none;
  }
  .s {
    stop-color: var(--muted);
  }
  .dot {
    fill: var(--muted);
    fill-opacity: 0.6;
  }
  .dot.estimated {
    fill: var(--panel);
    stroke: var(--muted);
  }
  .dot.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
</style>
