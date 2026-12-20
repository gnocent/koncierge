<script lang="ts">
  // The convergence of a group of the consumer protocol (Kafka 4.x) as a rail of epochs: each member is a numbered token set on the epoch it
  // has reached, the ones behind to the left of the epoch of the group. The same token numbers its card below. A stable group is one line.
  // « Started at » is the first reading that saw a member behind (the state of the group): the cause is not said, the server does not know it.
  // Presentation only: `groupTarget` gives the figures.
  import type { GroupTargetModel } from '../../lib/groupTarget';
  import { timeOfDay } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let { model, nameOf, since }: {
    model: GroupTargetModel;
    /** The name of a member, by its id. */
    nameOf: (id: string) => string;
    /** When the first member was seen behind, ms; absent when the group does not say. */
    since?: number;
  } = $props();

  const uid = $props.id();
  const R = 11.5;
  const PER_ROW = 6;
  const XMIN = 66;
  const XMAX = 240;
  const first = $derived(Math.min(model.epoch, ...model.members.map((m) => m.railEpoch)));
  const xOf = (epoch: number) => (first === model.epoch ? XMAX : XMIN + ((epoch - first) / (model.epoch - first)) * (XMAX - XMIN));
  // The tokens of one epoch sit side by side around its x, the next row above when there are more than PER_ROW.
  const placed = $derived.by(() => {
    const by = new Map<number, typeof model.members>();
    for (const m of model.members) by.set(m.railEpoch, [...(by.get(m.railEpoch) ?? []), m]);
    const out: { m: (typeof model.members)[number]; x: number; row: number }[] = [];
    for (const [e, ms] of by) {
      const x = xOf(e);
      ms.forEach((m, i) => {
        const row = Math.floor(i / PER_ROW);
        const inRow = Math.min(PER_ROW, ms.length - row * PER_ROW);
        out.push({ m, x: x + ((i % PER_ROW) - (inRow - 1) / 2) * 25, row });
      });
    }
    return out;
  });
  const rows = $derived(Math.max(1, ...placed.map((p) => p.row + 1)));
  const height = $derived(112 + (rows - 1) * 26);
  const railY = $derived(80 + (rows - 1) * 26);
  const late = $derived(model.behind.filter((m) => m.epochBehind > 0));
  const lateEpochs = $derived([...new Set(late.map((m) => m.railEpoch))].sort((a, b) => a - b));
  const gives = (m: (typeof model.members)[number]) => m.give;
  const sentence = $derived(
    model.stable
      ? t('group.target.stable', { epoch: model.epoch })
      : t('group.target.progress', { done: model.converged, total: model.members.length, epoch: model.epoch }) +
          model.behind
            .filter((m) => m.give > 0)
            .map((m) => ` ${tn('group.target.mustGive', m.give, { who: nameOf(m.id) })}`)
            .join(''),
  );
  const aria = $derived(model.stable ? t('group.target.stable', { epoch: model.epoch }) : t('group.target.rail.aria', { epoch: model.epoch, behind: model.behind.length, total: model.members.length }));
</script>

{#snippet defs()}
  <defs>
    <radialGradient id="{uid}-ok" cx=".35" cy=".3" r=".8"><stop offset="0" stop-color="var(--ok)" stop-opacity=".7" /><stop offset="1" stop-color="var(--ok-ink)" /></radialGradient>
    <radialGradient id="{uid}-warn" cx=".35" cy=".3" r=".8"><stop offset="0" stop-color="var(--warn)" stop-opacity=".75" /><stop offset="1" stop-color="var(--warn-ink)" /></radialGradient>
    <linearGradient id="{uid}-rail" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="var(--mute)" stop-opacity=".15" /><stop offset=".3" stop-color="var(--mute)" stop-opacity=".7" /><stop offset="1" stop-color="var(--accent)" /></linearGradient>
  </defs>
{/snippet}

{#if model.stable}
  <div class="rail line" data-testid="group-epoch-rail" data-stable="yes">
    <svg viewBox="0 0 {12 + model.members.length * 22} 24" height="18" aria-hidden="true">
      {@render defs()}
      {#each model.members as m, i (m.id)}
        <circle cx={12 + i * 22} cy="12" r="9.5" fill="url(#{uid}-ok)" stroke="var(--ok-ink)" stroke-width="1.2" />
        <text x={12 + i * 22} y="15.6" class="j">{m.token}</text>
      {/each}
    </svg>
    <span data-testid="group-epoch-rail-text">{sentence}</span>
  </div>
{:else}
  <div class="rail" data-testid="group-epoch-rail" data-stable="no">
    <svg viewBox="0 0 320 {height}" role="img" aria-label={aria}>
      {@render defs()}
      <path d="M8 {railY}H38" stroke="var(--mute)" stroke-width="3" stroke-linecap="round" stroke-dasharray="1 7" opacity=".7" />
      <path d="M40 {railY}H308" stroke="url(#{uid}-rail)" stroke-width="4" stroke-linecap="round" />
      {#each lateEpochs as e (e)}
        <circle cx={xOf(e)} cy={railY} r="5" fill="var(--surface)" stroke="var(--mute)" stroke-width="2" />
        <text class="ax" x={xOf(e)} y={railY + 18}>{t('group.target.epoch', { epoch: e })}</text>
      {/each}
      <circle cx={XMAX} cy={railY} r="6" fill="var(--surface)" stroke="var(--accent)" stroke-width="2.4" />
      <text class="axf" x={XMAX} y={railY + 18}>{t('group.target.epoch', { epoch: model.epoch })}</text>
      <text class="ax" x={XMAX} y={railY + 30}>{t('group.target.rail.group')}</text>
      {#each placed as p (p.m.id)}
        {@const cy = railY - 24 - p.row * 26}
        <g data-testid="group-epoch-token" data-member={p.m.id} data-behind={p.m.epochBehind > 0 ? 'yes' : 'no'}>
          <title>{nameOf(p.m.id)}</title>
          {#if p.m.epochBehind > 0}
            <circle cx={p.x} {cy} r={R} fill="url(#{uid}-warn)" stroke="var(--warn-ink)" stroke-width="1.4" stroke-dasharray="3 2" />
          {:else}
            <circle cx={p.x} {cy} r={R} fill="url(#{uid}-ok)" stroke="var(--ok-ink)" stroke-width="1.2" />
          {/if}
          <text x={p.x} y={cy + 4} class="j">{p.m.token}</text>
          {#if p.m.epochBehind > 0 && gives(p.m) > 0 && p.row === 0}<text x={p.x} y={cy - R - 4} class="fl">{tn('group.target.rail.gives', gives(p.m))}</text>{/if}
        </g>
      {/each}
    </svg>
    <div class="said">
      <div class="ct" data-testid="group-epoch-rail-title">{t('group.target.title', { epoch: model.epoch })}</div>
      <div data-testid="group-epoch-rail-text">{sentence}</div>
      {#if since}<div class="cs muted" data-testid="group-epoch-rail-since">{t('group.target.since', { time: timeOfDay(since) })}</div>{/if}
      <div class="cs muted" data-testid="group-epoch-rail-legend">{tn('group.target.rail.upToDate', model.converged)} · {t('group.target.rail.behind', { n: model.behind.length })}</div>
    </div>
  </div>
{/if}

<style>
  .rail {
    display: flex;
    gap: var(--s3);
    align-items: center;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: linear-gradient(180deg, var(--surface), color-mix(in srgb, var(--surface) 93%, var(--accent)));
    min-width: 0;
  }
  .rail.line {
    gap: var(--s2);
    padding: var(--s1) var(--s3);
    font-size: var(--t2);
  }
  .rail > svg {
    flex: none;
    width: 320px;
    max-width: 45%;
    height: auto;
    display: block;
  }
  .rail.line > svg {
    width: auto;
    max-width: none;
  }
  .said {
    flex: 1;
    min-width: 0;
    font-size: var(--t2);
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  .ct {
    font-weight: 600;
  }
  .cs {
    font-size: var(--t1);
    margin-top: var(--s1);
  }
  .muted {
    color: var(--muted);
  }
  .j {
    font-size: var(--t1);
    font-weight: 600;
    fill: var(--surface);
    text-anchor: middle;
  }
  .ax,
  .axf {
    font-size: var(--t1);
    fill: var(--muted);
    text-anchor: middle;
  }
  .axf {
    font-weight: 600;
    fill: var(--text);
  }
  .fl {
    font-size: var(--t1);
    font-weight: 600;
    fill: var(--warn-ink);
    text-anchor: middle;
  }
  @media (max-width: 800px) {
    .rail:not(.line) {
      flex-direction: column;
      align-items: stretch;
    }
    .rail > svg {
      max-width: 100%;
    }
  }
</style>
