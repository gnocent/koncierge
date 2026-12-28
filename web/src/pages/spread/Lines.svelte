<script module lang="ts">
  import Loupe from '../../components/group/draw/Loupe.svelte';
  import { useZoom, zoomWords } from '../../lib/zoomContext';
  import type { SpreadFacts } from './facts';

  const TOP = 54;
  const HEAD = 26;
  const GAP = 8;
  const ROW = 30;
  // The lines of a low window: every broker stays in view.
  const LOW = { head: 22, gap: 4, row: 22 };
  const full = (f: SpreadFacts) => TOP + f.racks.length * (HEAD + 6 + GAP) + f.brokers * ROW;
  /** The least height that holds a line for each broker. */
  export const heightOf = (f: SpreadFacts) => TOP + f.racks.length * (LOW.head + 2 + LOW.gap) + f.brokers * LOW.row;
</script>

<script lang="ts">
  // One line a broker, by rack: a pale stripe down each column is where the neighbours stand; who is in it is a grey dot, who is out of it
  // carries a bar from it and by how much.
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../components/group/draw/Zone.svelte';
  import { endedAt } from '../../lib/groupSay';
  import { rackTint } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import Cells, { geometry } from './Cells.svelte';
  import type { Col, Column } from './facts';

  interface Props {
    facts: SpreadFacts;
    w: number;
    h: number;
    openId: number | null;
    say: (m: Column, v: number | undefined) => string;
    onpick: (id: number) => void;
    onmeasure: (m: Column) => void;
  }

  let { facts, w, h, openId, say, onpick, onmeasure }: Props = $props();
  const zoom = useZoom();

  const x0 = 128;
  const settingsW = 100;
  const x1 = $derived(w - 20 - settingsW);
  const cw = $derived((x1 - x0) / facts.cols.length);
  const low = $derived(h < full(facts));
  const head = $derived(low ? LOW.head : HEAD);
  const foot = $derived(low ? 2 : 6);
  const gap = $derived(low ? LOW.gap : GAP);
  const rh = $derived(Math.max(low ? LOW.row : ROW, (h - TOP - facts.racks.length * (head + foot + gap)) / Math.max(1, facts.brokers)));
  const blocks = $derived(
    facts.racks.map((r, i) => {
      const before = facts.racks.slice(0, i).reduce((n, x) => n + x.lines.length, 0);
      const y = TOP + i * (head + foot + gap) + before * rh;
      return { ...r, y, h: head + foot + r.lines.length * rh };
    }),
  );
  const names = $derived(facts.racks.map((r) => r.name));

  const g = $derived(geometry(x0, x1, facts.cols.length, settingsW));
  const left = (k: number) => g.left(k);
  const X = (c: Col, k: number, v: number) => g.X(c, k, v);
  const name = (m: Column) => t(`spreadScreen.col.${m}`).toLowerCase();

  const key = (e: KeyboardEvent, act: () => void) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    act();
  };
</script>

<defs>
  <linearGradient id="spread-stripe" x1="0" x2="1"><stop offset="0" class="s" stop-opacity="0.02" /><stop offset="0.5" class="s" stop-opacity="0.06" /><stop offset="1" class="s" stop-opacity="0.02" /></linearGradient>
</defs>

{#each facts.cols as c, k (c.id)}
  <g class="pick" data-anchor="tetes" font-size="13" role="button" tabindex="0" aria-label={t('spreadScreen.measure', { what: name(c.id) })} data-testid="spread-head-{c.id}" onclick={() => onmeasure(c.id)} onkeydown={(e) => key(e, () => onmeasure(c.id))}>
    <rect x={left(k)} y="4" width={cw - 6} height="44" class="hit" />
    <text class="b" x={left(k) + 4} y="17">{t(`spreadScreen.col.${c.id}`)}</text>
    <text class="m" x={left(k) + 4} y="32">{say(c.id, c.measure?.median)}</text>
    {#if c.mean !== undefined}<text class="m" x={left(k) + 4} y="48" font-size="12" data-testid="spread-mean-{c.id}">{t('spreadScreen.meanOf', { v: say(c.id, c.mean) })}</text>{/if}
  </g>
{/each}
<g font-size="13">
<text class="b" x={x1 + 10} y="17">{t('spreadScreen.col.settings')}</text>
<text class="m" x={x1 + 10} y="32">{facts.settings ? t('spreadScreen.alike', { n: facts.settings.tracked - facts.settings.differ }) : '—'}</text>
<text class="m" x="14" y="32">{t('spreadScreen.usual')}</text>
</g>

{#each blocks as b (b.name)}
  <Zone x={4} y={b.y} w={w - 8} h={b.h} tint={rackTint(b.name, names)} icon="rack" title={b.name} />
  {#each b.lines as l, i (l.id)}
    {#if l.odd}<rect class="odd" x="10" y={b.y + head + i * rh + 1} width={w - 20} height={rh - 2} rx="8" />{/if}
  {/each}
  {#each facts.cols as c, k (c.id)}
    {#if c.mean !== undefined}<path class="mean" d="M{X(c, k, c.mean)} {b.y + head}v{b.h - head - (low ? 2 : 4)}" />{/if}
    {#if c.measure?.lo !== undefined && c.measure.hi !== undefined}
      <rect class="stripe" x={X(c, k, c.measure.lo) - 3} y={b.y + head} width={Math.max(8, X(c, k, c.measure.hi) - X(c, k, c.measure.lo) + 6)} height={b.h - head - (low ? 2 : 4)} />
    {/if}
  {/each}
  {#each b.lines as l, i (l.id)}
    {@const y = b.y + head + i * rh + rh / 2}
    {@const lost = l.state === 'lost' || l.state === 'fenced'}
    <g data-anchor="broker" data-objet={String(l.id)} class="pick" font-size="13" role="button" tabindex="0" aria-label={t('spreadScreen.open', { id: l.id })} aria-pressed={openId === l.id} use:tip={zoomWords(zoom, l.id)} data-testid="spread-broker-{l.id}" data-state={l.state} onclick={() => onpick(l.id)} onkeydown={(e) => key(e, () => onpick(l.id))}>
      <rect x="10" y={y - rh / 2 + 1} width={w - 20} height={rh - 2} rx="8" class="hit" class:on={openId === l.id} />
      {#if zoom(l.id)}<Loupe x={w - 30} y={y - rh / 2 + 14} />{/if}
      <DrawPicto name="broker" x={18} y={y - 8} />
      <g use:tip={l.state === 'stale' && l.values_at ? t('spreadScreen.advice.stale', { id: l.id, when: endedAt(l.values_at / 1000, Date.now() / 1000) }) : l.copied ? t('spreadScreen.copied', { v: say('bytes_in', l.copied.value), median: say('bytes_in', l.copied.times ? l.copied.value / l.copied.times : 0) }) : ''}>
        <text class={lost ? 'b bad' : l.odd ? 'b' : 'm'} x="40" y={y + 4.5}>{t('spreadScreen.fig.broker', { id: l.id })}</text>
      </g>
      <Cells {facts} row={{ ids: [l.id], name: t('spreadScreen.fig.broker', { id: l.id }), cells: l.cells, settings: l.settings, state: l.state, lostSince: l.lost_since, drainedAt: l.drained_at }} {g} {y} {rh} {say} />
    </g>
  {/each}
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
    opacity: 0.72;
  }
  .stripe {
    fill: url(#spread-stripe);
  }
  .mean {
    stroke: var(--muted);
    stroke-width: 1;
    pointer-events: none;
  }
  .s {
    stop-color: var(--muted);
  }
</style>
