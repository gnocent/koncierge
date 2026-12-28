<script lang="ts">
  // The registry does not answer: Koncierge, the registry cut off from it, and what still works without it.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawMark from '../../components/group/draw/DrawMark.svelte';
  import type { SchemaPage } from '../../lib/api/ecosystem';
  import { fitEnd } from '../../lib/fitText';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { pictos, type Picto } from '../../lib/pictos';

  let { page, cluster }: { page: SchemaPage; cluster: string } = $props();

  const BOX = 72, MID = 68;
  // On a narrow screen the registry stands under Koncierge, and what still works under both.
  let room = $state(0);
  const stacked = $derived(room > 0 && room < 600);
  const H = $derived(stacked ? 310 : 160);
  const why = $derived(page.stale_reason ?? 'error');
  const address = $derived(page.addresses?.[0]);
  const listed = $derived(page.listed ?? page.total);
</script>

{#snippet box(x: number, w: number, icon: Picto, name: string, said: string, bad: boolean, MID: number)}
  <rect class="box" class:bad x={x} y={MID - BOX / 2} width={w} height={BOX} rx="10" />
  <svg class="picto" x={x + 13} y={MID - 13} width="26" height="26" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos[icon]}</svg>
  <text class="name" x={x + 51} y={MID - 3}>{name}</text>
  <text class={bad ? 'lost' : 'm'} x={x + 51} y={MID + 16}>{fitEnd(said, w - 58, '13px sans-serif')}</text>
{/snippet}

<div class="cut" role="status" data-testid="schemas-down" style="height: {H}px" bind:clientWidth={room}>
  <DrawBox label={t('sch.cut.draw')} h={H} minH={H} minW={stacked ? 300 : 900}>
    {#snippet children(width)}
      {@const narrow = width < 1000}
      {@const bw = stacked ? width - 30 : narrow ? 200 : 230}
      {@const gap = narrow ? 90 : 120}
      {@const x1 = stacked ? 15 : 15 + bw + gap}
      {@const y1 = stacked ? 154 : MID}
      {@const r = stacked ? 24 : x1 + bw + 40}
      {@const lines = stacked ? [236, 264, 292] : [MID - 32, MID, MID + 32]}
      {@render box(15, bw, 'crown', 'Koncierge', narrow ? cluster : t('sch.cut.asks'), false, stacked ? 44 : MID)}
      <path class="link" d={stacked ? `M${width / 2} 80V118` : `M${15 + bw} ${MID}H${x1}`} />
      <DrawMark x={stacked ? width / 2 : 15 + bw + gap / 2} y={stacked ? 99 : MID} state="bad" label={t(`sch.cut.why.${why}`)} />
      {@render box(x1, bw, 'schema', t('sch.cut.registry'), t(`sch.cut.why.${why}`), true, y1)}
      {#if address}<text class="m" x={x1} y={y1 + BOX / 2 + 20}>{fitEnd(address, stacked ? bw : bw + 40, '13px sans-serif')}</text>{/if}
      {#each [{ ok: true, text: tn('sch.cut.read', listed, { n: num(listed) }) }, { ok: false, text: t('sch.cut.register') }, { ok: false, text: t('sch.cut.produce') }] as does, i (i)}
        <DrawMark x={r} y={lines[i]} state={does.ok ? 'ok' : 'bad'} label={t(does.ok ? 'sch.cut.works' : 'sch.cut.shut')} />
        <text class:name={!does.ok} x={r + 18} y={lines[i] + 4.5}>{does.text}</text>
      {/each}
    {/snippet}
  </DrawBox>
</div>

<style>
  .cut {
    flex: none;
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.bad {
    fill: color-mix(in srgb, var(--bad) 8%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .picto {
    stroke: var(--text);
  }
  .name {
    font-weight: 600;
  }
  .lost {
    fill: var(--bad-ink);
  }
  .link {
    fill: none;
    stroke: var(--bad);
    stroke-width: 2.4;
    stroke-dasharray: 5 5;
  }
</style>
