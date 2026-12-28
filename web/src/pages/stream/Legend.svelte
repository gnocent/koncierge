<script lang="ts">
  // The card of a drawing of one application, with the signs of its legend.
  import type { Snippet } from 'svelte';
  import Barrel from '../../components/streams/Barrel.svelte';
  import Card from '../../components/frame/Card.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import { t } from '../../lib/i18n';

  type Item = 'certain' | 'supposed' | 'approx' | 'stuck' | 'scale' | 'store' | 'rep' | 'idle' | 'kept' | 'single' | 'between' | 'read' | 'repPart' | 'got' | 'present' | 'gone' | 'copy' | 'area' | 'missing' | 'singleArea' | 'unknownPart';
  let { testid, items, filtre, children }: { testid: string; items: Item[]; filtre?: Snippet; children: Snippet } = $props();

  const legende = $derived(items.map((i) => ({ signe: signs[i], texte: t(TEXT[i]) })));
  const TEXT = {
    certain: 'sapp.topo.certain', supposed: 'sapp.topo.supposed', approx: 'sapp.topo.approx', stuck: 'sapp.topo.stuck', scale: 'slist.legend.scale',
    store: 'sapp.life.legend.store', rep: 'sapp.life.legend.rep', idle: 'sapp.life.legend.idle', kept: 'sapp.steps.legend.kept', single: 'sapp.steps.legend.single', between: 'sapp.steps.legend.between',
    read: 'sapp.presence.legend.read', repPart: 'sapp.presence.legend.rep', got: 'sapp.presence.legend.got', present: 'sapp.presence.legend.present', gone: 'sapp.presence.legend.gone',
    copy: 'sapp.kept.legend.copy', area: 'sapp.kept.legend.area', missing: 'sapp.kept.legend.missing', singleArea: 'sapp.steps.legend.single', unknownPart: 'sapp.kept.legend.unknownPart',
  } as const;
  const signs: Record<Item, Snippet> = { certain, supposed, approx, stuck, scale, store, rep, idle, kept, single, between, read, repPart, got, present, gone, copy, area, missing, singleArea, unknownPart };
</script>

{#snippet certain()}<svg width="26" height="12" aria-hidden="true"><path class="line" d="M0 6h26" /></svg>{/snippet}
{#snippet supposed()}<svg width="26" height="12" aria-hidden="true"><path class="line sup" d="M0 6h26" /></svg>{/snippet}
{#snippet approx()}<b aria-hidden="true">≈</b>{/snippet}
{#snippet stuck()}<svg width="25" height="15" aria-hidden="true"><rect class="tube" x="4" y="2" width="20" height="11" rx="4" /><rect class="bar" x="0" y="0" width="3.5" height="15" rx="1.5" /></svg>{/snippet}
{#snippet scale()}<Sign kind="scale" />{/snippet}
{#snippet store()}<svg width="24" height="12" aria-hidden="true"><rect class="st" x="0.5" y="1" width="23" height="10" rx="4" /></svg>{/snippet}
{#snippet rep()}<svg width="24" height="12" aria-hidden="true"><rect class="rp" x="0.5" y="1" width="23" height="10" rx="4" /></svg>{/snippet}
{#snippet idle()}<svg width="24" height="12" aria-hidden="true"><rect class="id" x="0" y="2.5" width="24" height="7" rx="3" /></svg>{/snippet}
{#snippet kept()}<svg width="12" height="15" aria-hidden="true"><Barrel x={0} base={15} w={12} h={15} part={0.6} /></svg>{/snippet}
{#snippet single()}<svg width="12" height="15" aria-hidden="true"><Barrel x={0} base={15} w={12} h={15} part={0.6} red /></svg>{/snippet}
{#snippet between()}<b aria-hidden="true">480</b>{/snippet}
{#snippet read()}<svg width="11" height="11" aria-hidden="true"><rect class="rd" x="0.5" y="0.5" width="10" height="10" rx="3" /></svg>{/snippet}
{#snippet repPart()}<svg width="11" height="11" aria-hidden="true"><rect class="rp" x="0.5" y="0.5" width="10" height="10" rx="3" /></svg>{/snippet}
{#snippet got()}<svg width="11" height="11" aria-hidden="true"><rect class="rd" x="0.5" y="0.5" width="10" height="10" rx="3" /><path class="slash" d="M2 9l7 -7" /></svg>{/snippet}
{#snippet present()}<svg width="24" height="11" aria-hidden="true"><rect class="ok" x="0.5" y="0.5" width="23" height="10" rx="4" /></svg>{/snippet}
{#snippet gone()}<svg width="24" height="11" aria-hidden="true"><rect class="off" x="0.5" y="0.5" width="23" height="10" rx="4" /></svg>{/snippet}
{#snippet copy()}<svg width="12" height="15" aria-hidden="true"><Barrel x={0} base={15} w={12} h={15} part={0.6} /></svg>{/snippet}
{#snippet area()}<svg width="18" height="13" aria-hidden="true"><rect class="st" x="0.5" y="0.5" width="17" height="12" rx="3" /></svg>{/snippet}
{#snippet missing()}<svg width="14" height="13" aria-hidden="true"><rect class="off" x="0.5" y="0.5" width="13" height="12" rx="3" /></svg>{/snippet}
{#snippet singleArea()}<svg width="18" height="13" aria-hidden="true"><rect class="lone" x="1" y="1" width="16" height="11" rx="3" /></svg>{/snippet}
{#snippet unknownPart()}<svg width="25" height="11" aria-hidden="true"><rect x="0.5" y="0.5" width="24" height="10" rx="3" fill="url(#gd-missing)" /></svg>{/snippet}

<Card {testid} plein {legende} {filtre}>{@render children()}</Card>

<style>
  .line {
    stroke: var(--muted);
    stroke-width: 1.8;
  }
  .sup {
    stroke-dasharray: 4 3;
  }
  .tube {
    fill: color-mix(in srgb, var(--accent-2) 20%, var(--surface));
    stroke: var(--warn);
    stroke-width: 1.6;
  }
  .bar {
    fill: var(--bad);
  }
  .st {
    fill: color-mix(in srgb, var(--accent) 24%, var(--surface));
    stroke: color-mix(in srgb, var(--accent) 65%, var(--surface));
    stroke-width: 1.2;
  }
  .rp {
    fill: color-mix(in srgb, var(--accent-2) 27%, var(--surface));
    stroke: color-mix(in srgb, var(--accent-2) 75%, var(--surface));
    stroke-width: 1.2;
  }
  .id {
    fill: color-mix(in srgb, var(--warn) 25%, var(--surface));
  }
  .rd {
    fill: color-mix(in srgb, var(--series-2) 30%, var(--surface));
    stroke: var(--series-2);
  }
  .slash {
    stroke: var(--surface);
    stroke-width: 2;
  }
  .ok {
    fill: color-mix(in srgb, var(--ok) 25%, var(--surface));
    stroke: color-mix(in srgb, var(--ok) 60%, var(--surface));
  }
  .off {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-dasharray: 3 2.5;
  }
  .lone {
    fill: color-mix(in srgb, var(--bad) 7%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
</style>
