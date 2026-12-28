<script module lang="ts">
  export const GATE_H = 82;
</script>

<script lang="ts">
  // What the cluster is finalised at, at the foot of the drawing, and what waits behind it: the brokers still under the target, then what
  // finalising opens. Once there, the levels of the features read on the cluster; the bubble of the first box says them all.
  import DrawMark from '../../components/group/draw/DrawMark.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import type { ClusterFeature } from '../../lib/api';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { TINTS, tint } from '../../lib/groupDraw';
  import { t, tn, type Key } from '../../lib/i18n';
  import type { Picto } from '../../lib/pictos';
  import { tip } from '../../lib/tip';
  import type { Gate } from './facts';

  let {
    gate,
    features,
    past,
    w,
    y,
    on,
    onlock,
  }: {
    gate: Gate;
    /** The levels of the finalised features: undefined while not answered, null when not read. */
    features: ClusterFeature[] | null | undefined;
    past: boolean;
    w: number;
    y: number;
    /** The levels are open in the column. */
    on: boolean;
    onlock: () => void;
  } = $props();
  const key = (e: KeyboardEvent) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    onlock();
  };

  const BOX = 50;
  const CROWDED = 48;
  const by = $derived(y + 18);
  const aw = $derived(Math.min(280, w * 0.22));
  const gap = $derived(w < 1100 ? 20 : 32);
  const mx = $derived(14 + aw + gap);
  const mw = $derived(Math.min(480, w * (w < 1100 ? 0.31 : 0.36)));
  const zx = $derived(mx + mw + gap);
  const reached = $derived(!gate.below);
  const side = $derived(Math.min(18, (mw - 28 - 3 * gate.total) / Math.max(1, gate.total)));

  const levels = $derived(
    !features
      ? t('versionsScreen.levels.unread')
      : !features.length
        ? t('versionsScreen.levels.none')
        : features.map((f) => `${f.name} ${f.level}${f.level_name ? ` (${f.level_name})` : ''}`).join('\n'),
  );
  const KNOWN: Record<string, { id: string; picto: Picto }> = {
    consumer_protocol: { id: 'consumer_protocol', picto: 'people' },
    transactions_v2: { id: 'transactions_v2', picto: 'certificate' },
    'group.version': { id: 'consumer_protocol', picto: 'people' },
    'transaction.version': { id: 'transactions_v2', picto: 'certificate' },
  };
  const cards = $derived.by(() => {
    const said = (id: string) => ({ id, picto: KNOWN[id]!.picto, title: t(`versionsScreen.gate.${KNOWN[id]!.id}` as Key), sub: t('versionsScreen.gate.protocol') });
    // Nothing to open ahead: the levels read on the cluster.
    if (gate.mode === 'closed' || gate.cards.length) return gate.cards.filter((id) => KNOWN[id]).map(said);
    const read = (features ?? []).filter((f) => f.name !== 'metadata.version');
    if (!read.length) return [{ id: 'none', picto: 'gauge' as Picto, title: levels, sub: '' }];
    // The two protocols of 4.0 first.
    const rank = (f: ClusterFeature) => (KNOWN[f.name] ? 0 : 1);
    return [...read].sort((a, b) => rank(a) - rank(b)).slice(0, 2).map((f) => ({ id: f.name, picto: KNOWN[f.name]?.picto ?? ('gauge' as Picto), title: KNOWN[f.name] ? t(`versionsScreen.gate.${KNOWN[f.name]!.id}` as Key) : f.name, sub: t('versionsScreen.gate.level', { n: f.level }) }));
  });
  const cw = $derived((w - 14 - zx - 10 * Math.max(0, cards.length - 1)) / Math.max(1, cards.length));
  const title = $derived(t(`versionsScreen.gate.title.${gate.mode}`));
  const left = $derived(gate.final ? t('versionsScreen.gate.final', { v: gate.final }) : t(past ? 'versionsScreen.cluster.finalPast' : 'versionsScreen.cluster.finalUnread'));
  const under = $derived(gate.below - gate.down - gate.unread);
  const middle = $derived(
    reached
      ? tn('versionsScreen.gate.all', gate.total, { v: gate.target })
      : [
          under ? tn('versionsScreen.gate.below', under, { v: gate.target }) : '',
          gate.down ? tn('versionsScreen.verdict.down', gate.down) : '',
          gate.unread ? tn('versionsScreen.verdict.noVersion', gate.unread) : '',
        ].filter(Boolean).join(', '),
  );
  // « finalising waits » leaves before the count of the brokers is cut.
  const waits = $derived(gate.mode === 'closed' && textWidth(middle, '600 13px sans-serif') <= mw - 120);
</script>

<g data-testid="versions-gate" data-mode={gate.mode}>
  <text class="m" x="14" y={y + 12}>{title}</text>
  <path class="wire" class:open={reached} d={`M${14 + aw} ${by + BOX / 2}H${mx}${cards.length ? `M${mx + mw} ${by + BOX / 2}H${zx}` : ''}`} />
  <g class="lock" use:tip={levels} data-testid="versions-features" role="button" tabindex="0" aria-pressed={on} onclick={onlock} onkeydown={key}>
    <rect class="box" class:on x="14" y={by} width={aw} height={BOX} rx="9" />
    <DrawPicto name="lock" x={24} y={by + 13} size={24} />
    <text class="b" x="56" y={by + 21}>{fitMiddle(left, aw - 48, '600 13px sans-serif')}</text>
    <text class="m" x="56" y={by + 39}>metadata.version</text>
  </g>
  <rect class="box" class:reached={reached && gate.mode !== 'done'} x={mx} y={by} width={mw} height={BOX} rx="9" />
  {#if reached}<DrawMark x={mx + 19} y={by + 15.5} r={6} state="ok" label={t('versionsScreen.mark.yes')} />{/if}
  <text class="b" x={mx + (reached ? 30 : 14)} y={by + 20}>{fitMiddle(middle, mw - (waits ? 120 : reached ? 50 : 34), '600 13px sans-serif')}<title>{middle}</title></text>
  {#if waits}<text class="m" x={mx + mw - 12} y={by + 20} text-anchor="end">{t('versionsScreen.gate.waits')}</text>{/if}
  {#if gate.total > CROWDED}
      <!-- Too many for a square each: one bar, the share that is there. -->
      <rect x={mx + 14} y={by + 29} width={mw - 28} height="13" rx="3" fill={tint('rackn', 'chip')} stroke={TINTS.rackn} />
      <rect x={mx + 14} y={by + 29} width={((mw - 28) * (gate.total - gate.below)) / gate.total} height="13" rx="3" fill={tint('ok', 'chip')} stroke={TINTS.ok} />
    {:else}
      {#each gate.marks as there, i (i)}
    <rect x={mx + 14 + i * (side + 3)} y={by + 29} width={Math.max(2, side)} height="13" rx="3" fill={tint(there ? 'ok' : 'rackn', 'chip')} stroke={TINTS[there ? 'ok' : 'rackn']} />
  {/each}
    {/if}
  {#each cards as c, i (c.id)}
    {@const x = zx + i * (cw + 10)}
    <rect class="card" class:open={reached} x={x} y={by} width={cw} height={BOX} rx="9" />
    <DrawPicto name={c.picto} x={x + 10} y={by + 13} size={24} />
    <text class="b" x={x + 43} y={by + (c.sub ? 21 : 30)}>{fitMiddle(c.title, cw - 50, '600 13px sans-serif')}</text>
    {#if c.sub}<text class="m" x={x + 43} y={by + 39}>{fitMiddle(c.sub, cw - 50, '13px sans-serif')}</text>{/if}
  {/each}
</g>

<style>
  .lock {
    cursor: pointer;
  }
  .box.on,
  .lock:focus-visible .box {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .box,
  .card {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.reached {
    stroke: var(--ok);
    stroke-width: 2;
  }
  .card {
    stroke-dasharray: 4 3;
  }
  .card.open {
    stroke: var(--ok);
  }
  .wire {
    fill: none;
    stroke: var(--rack-n);
    stroke-width: 2;
    stroke-dasharray: 4 4;
  }
  .wire.open {
    stroke: var(--ok);
    stroke-dasharray: none;
  }
</style>
