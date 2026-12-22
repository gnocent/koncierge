<script lang="ts">
  // The radiography of a group (v57): for each axis the partitions can be read by, the load against the lag (or the partitions against the
  // reading) of each value. Nothing is computed here: the server serves the shares, the conclusion and the default axis.
  import type { GroupAxes } from '../../lib/api/groups';
  import { AXES, pickAxis } from '../../lib/groupAxes';
  import { t, type Key } from '../../lib/i18n';
  import { prefs } from '../../lib/prefs.svelte';
  import { num } from '../../lib/format';
  import { router } from '../../lib/router.svelte';
  import Blocks from '../Blocks.svelte';

  let { axes, by }: { axes: GroupAxes; by?: string | null } = $props();

  // A value stands out when it carries this much more of the lag than of the load; same figure as ConcentrationExcess on the server.
  const EXCESS = 0.15;
  const MAX_VALUES = 6;
  const picked = $derived(pickAxis(by, axes));
  const named = (axis: string) => t(`group.axes.${axis}` as Key);
  const lines = $derived(axes.axes.filter((a) => !a.common));
  const common = $derived(axes.axes.filter((a) => a.common));
  const read = $derived(axes.mode === 'read');
  const sentence = $derived(axes.sentence ? axes.sentence[prefs.lang] : '');
  // No member: the client axes have a single, empty value; they say what waits for a reader instead of being listed as common.
  const noMember = $derived(axes.axes.find((a) => a.axis === 'member' && a.common && a.values[0]?.key === ''));
  const waiting = $derived(noMember ? noMember.values.reduce((n, v) => n + v.lag, 0) : 0);
  const CLIENT = ['member', 'host', 'client_rack', 'subnet'];
  const commons = $derived(common.filter((a) => !(noMember && CLIENT.includes(a.axis)) && a.values[0]?.key));
  const shown = (axis: string, key: string) => (key === '' && axis === 'member' ? t('group.axes.noMember') : key === '' || (axis === 'broker' && key === '-1') ? '—' : key);
  const pct = (x: number) => `${Math.round(x * 100)}%`;
  const choose = (v: string) => router.set({ by: v });
  const choices = AXES.map((a) => ({ value: a.axis, text: t(a.key as Key), testid: `group-by-${a.axis}` }));
</script>

<section class="radio" data-testid="group-radiography">
  {#if sentence}
    <p class="sentence" data-testid="group-radiography-sentence">{sentence}</p>
  {/if}
  <Blocks label={t('group.axes.by')} {choices} value={picked} onchange={choose} name="group-by" />
  <div class="legend muted small">
    <span><i class="sw a"></i>{t(read ? 'group.axes.partitions' : 'group.axes.load')}</span>
    <span><i class="sw b"></i>{t(read ? 'group.axes.read' : 'group.axes.lag')}</span>
  </div>
  {#if commons.length || noMember}
    <p class="muted small" data-testid="group-radiography-common">
      {t('group.axes.common')} : {[...(noMember ? [t('group.axes.noMemberLag', { n: num(waiting) })] : []), ...commons.map((a) => `${named(a.axis)} ${shown(a.axis, a.values[0].key)}`)].join(', ')}
    </p>
  {/if}
  {#each lines as ax (ax.axis)}
    <div class="axis" class:on={ax.axis === picked} data-testid="group-radiography-axis" data-axis={ax.axis}>
      <button type="button" class="name" onclick={() => choose(ax.axis)}>{named(ax.axis)}</button>
      <div class="vals">
        {#each ax.values.slice(0, MAX_VALUES) as v (v.key)}
          {@const total = ax.values.reduce((n, x) => n + x.partitions, 0) || 1}
          {@const a = read ? v.partitions / total : v.load}
          {@const b = v.share}
          <div class="val">
            <span class="key" class:excess={b - a >= EXCESS} data-testid={b - a >= EXCESS ? 'group-radiography-excess' : undefined}>{shown(ax.axis, v.key)}</span>
            <span class="pair" title={`${pct(a)} / ${pct(b)}`}>
              <span class="bar a"><i style:width={pct(a)}></i></span>
              <span class="bar b"><i style:width={pct(b)}></i></span>
            </span>
          </div>
        {/each}
        {#if ax.values.length > MAX_VALUES}<span class="muted small">+{num(ax.values.length - MAX_VALUES)}</span>{/if}
      </div>
    </div>
  {/each}
</section>

<style>
  .radio {
    display: grid;
    gap: var(--s2);
    margin-bottom: var(--s3);
  }
  .sentence {
    margin: 0;
    font-weight: 600;
  }
  .legend {
    display: flex;
    gap: var(--s3);
  }
  .sw {
    display: inline-block;
    width: var(--s3);
    height: var(--s2);
    margin-right: var(--s1);
    border-radius: var(--r1);
  }
  .axis {
    display: grid;
    grid-template-columns: 8rem 1fr;
    gap: var(--s2);
    align-items: start;
  }
  .axis.on .name {
    font-weight: 700;
  }
  .name {
    all: unset;
    cursor: pointer;
  }
  .vals {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2) var(--s3);
  }
  .val {
    display: grid;
    gap: var(--s1);
    min-width: 6rem;
  }
  .key.excess {
    text-decoration: underline;
    text-decoration-color: var(--warn);
    text-underline-offset: var(--s1);
  }
  .pair {
    display: grid;
    gap: var(--s1);
  }
  .bar {
    display: block;
    height: var(--s2);
    border-radius: var(--r1);
    background: var(--layer);
    overflow: hidden;
  }
  .bar i,
  .sw.a,
  .sw.b {
    display: block;
    height: 100%;
  }
  .bar.a i,
  .sw.a {
    background: linear-gradient(90deg, color-mix(in srgb, var(--accent) 45%, transparent), var(--accent));
  }
  .bar.b i,
  .sw.b {
    background: linear-gradient(90deg, color-mix(in srgb, var(--warn) 45%, transparent), var(--warn));
  }
</style>
