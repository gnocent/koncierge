<script lang="ts">
  // The box at the left of the top row: what rings, two at most, each with the measure that explains it; else the rule past its threshold; else
  // « Rien ne sonne » with the measure of the lag. The silences under it.
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, hour, part, per, span, when } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import Mini from './Mini.svelte';
  import { condition, longName, measureSay, ruleName, sinceDay } from './say';
  import Sign from './Sign.svelte';
  import type { Over, Rule, Silence, WatchFacts } from './watch';

  let { model, facts, picked, onpick }: { model: GroupModel; facts: WatchFacts; picked: string | null; onpick: (kind: string) => void } = $props();

  const shown = $derived(facts.ringing.slice(0, 2));
  const over = $derived<Over | null>(facts.ringing.length ? null : (facts.over[0] ?? null));
  const growing = $derived(!facts.ringing.length && !over ? facts.watching.find((r) => r.kind === 'growing_lag') : undefined);
  const silenceSay = (s: Silence) => t(`gsettings.silence.${s.scope}`, { time: when(s.until / 1000, model.now), rule: s.object ? s.object.replace(/^rule:/, '') : '' });
  const rate = (r: Rule) => (r.measure?.type === 'lag' && r.measure.produced !== null && r.measure.read !== null ? { produced: r.measure.produced, read: r.measure.read, max: Math.max(1, r.measure.produced, r.measure.read) } : null);
</script>

{#snippet tags(r: Rule)}
  {#if !r.name}<span hidden data-testid="group-shipped" data-kind={r.kind} data-active="true"></span>{/if}
{/snippet}

<div class="ring">
  {#each shown as r (r.kind)}
    {@const flow = rate(r)}
    <div class="box bad" class:picked={picked === r.kind} class:alone={shown.length === 1} title="{longName(r)}{r.name ? '' : `, ${t('gsettings.state.ringing')}`}">
      {@render tags(r)}
      <div class="head">
        <svg width="28" height="28" aria-hidden="true"><Pic name="bell" x={0} y={0} size={28} /></svg>
        <div><button type="button" class="name" aria-pressed={picked === r.kind} onclick={() => onpick(r.kind)}>{ruleName(r)}</button><b class="says">{r.since === null ? t('gsettings.ringing') : t('gsettings.ringingSince', { time: when(r.since, model.now) })}</b></div>
      </div>
      {#if flow}
        {#if shown.length === 1}<span class="muted">{t('gsettings.why.perSecond')}</span>{/if}
        <div class="flow">
          <span class="track"><i class="produced" style:width="{(100 * flow.produced) / flow.max}%"></i></span><b>{t(shown.length === 1 ? 'gsettings.why.produced' : 'gsettings.why.producedUnit', { v: per(flow.produced) })}</b>
          <span class="track"><i class="read" style:width="{(100 * flow.read) / flow.max}%"></i>{#if flow.produced > flow.read}<i class="unread" style:width="{(100 * (flow.produced - flow.read)) / flow.max}%"></i>{/if}</span><b>{t('gsettings.why.read', { v: per(flow.read) })}</b>
        </div>
        {#if shown.length === 1}<b>{t('gsettings.why.share', { p: part(flow.read, flow.produced) })}</b>{/if}
      {:else if r.kind === 'stopped_with_lag'}
        <span class="empty"></span>
        <b>{facts.lastRead === null ? t('gsettings.why.nobodyNow') : t('gsettings.why.nobody', { time: sinceDay(facts.lastRead, model.now) })}</b>
      {:else if r.measure?.type === 'margin' && r.measure.lost}
        <span class="track erased"><i class="late" style:width="100%"></i><i class="gone" style:width="{Math.min(100, (100 * r.measure.lost) / (r.measure.lag || 1))}%"></i></span>
        <b>{measureSay(r, model)}</b>
      {:else if r.measure?.type === 'threshold' && r.measure.value !== null}
        <span class="track"><i class="late" style:width="100%"></i><i class="mark" style:left="{Math.min(99, (100 * r.measure.threshold) / Math.max(r.measure.value, 1))}%"></i></span>
        <b>{measureSay(r, model)}</b>
      {:else}
        <b>{measureSay(r, model)}</b>
      {/if}
    </div>
  {/each}
  {#if facts.ringing.length > 2}<span class="muted">{tn('gsettings.more', facts.ringing.length - 2, { count: facts.ringing.length - 2 })}</span>{/if}

  {#if over}
    <div class="box warn alone" class:picked={picked === over.rule.kind} title="{longName(over.rule)}, {t('gsettings.state.past')}">
      {@render tags(over.rule)}
      <div class="head"><Sign kind="past" size={36} /><button type="button" class="name big" aria-pressed={picked === over.rule.kind} onclick={() => onpick(over.rule.kind)}>{ruleName(over.rule)}</button></div>
      {#if over.loop}
        <p><b class="figure">{over.loop.often ? count(over.loop.count) : span(over.loop.longest)}</b> <b>{over.loop.often ? t('gsettings.loop.count', { n: over.loop.threshold }) : t('gsettings.loop.longest', { d: span(300) })}</b></p>
      {:else}
        <b>{measureSay(over.rule, model)}</b>
        <span class="muted">{condition(over.rule)}</span>
      {/if}
      <div class="foot">
        {#if over.hold !== null}<b>{t('gsettings.hold', { d: span(over.hold) })}</b>{/if}
        {#if over.started !== null}<span class="muted">{t('gsettings.started', { time: hour(over.started) })}</span>{/if}
      </div>
    </div>
  {:else if !facts.ringing.length}
    <div class="box alone" class:ok={!!growing && !facts.unmeasured.length} class:picked={!!growing && picked === growing.kind}>
      <div class="head">
        <span class="bell"><svg width="40" height="40" aria-hidden="true"><Pic name="bell" x={0} y={0} size={40} /></svg>{#if growing}<span class="on"><Sign kind="tick" /></span>{/if}</span>
        <div>{#if growing}<button type="button" class="name big" aria-pressed={picked === growing.kind} onclick={() => onpick(growing.kind)}>{t('gsettings.quiet')}</button>{:else}<b class="name big">{t('gsettings.quiet')}</b>{/if}<span class="muted">{facts.unmeasured.length ? tn('gsettings.top.unmeasuredSome', facts.unmeasured.length, { count: facts.unmeasured.length }) : t('gsettings.noAlert')}</span></div>
      </div>
      {#if growing}
        <div class="foot" title="{longName(growing)}, {t('gsettings.state.calm')}">
          {@render tags(growing)}
          <span class="line"><Sign kind="tick" /><b>{measureSay(growing, model)}</b></span>
          <Mini rule={growing} {model} />
          <span class="muted">{condition(growing)}</span>
        </div>
      {/if}
    </div>
  {/if}

  {#each facts.silences.slice(0, 2) as s (s.id)}
    <div class="silence" data-testid="group-silence" title="{t('gsettings.silence.why')}{s.reason ? ` ${t('gsettings.silence.reason', { reason: s.reason })}` : ''}">
      <svg width="15" height="15" aria-hidden="true"><Pic name="hourglass" x={0} y={0} size={15} /></svg>
      <b>{silenceSay(s)}</b>
    </div>
  {/each}
</div>

<style>
  .ring {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    height: 100%;
    min-height: 0;
    font-size: var(--t1);
  }
  .box {
    display: flex;
    flex: 1 1 0;
    flex-direction: column;
    justify-content: center;
    gap: var(--s1);
    min-height: min-content;
    padding: var(--s2) var(--s3);
    border: 1.5px solid var(--border-strong);
    border-radius: var(--r2);
  }
  .box {
    position: relative;
  }
  button {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font-family: inherit;
    font-size: inherit;
    font-weight: 600;
    text-align: left;
    cursor: pointer;
  }
  button::after {
    content: '';
    position: absolute;
    inset: 0;
  }
  .box.alone {
    justify-content: space-evenly;
  }
  .box.bad {
    border-color: var(--bad);
    background: color-mix(in srgb, var(--bad) 7%, var(--surface));
    border-width: 2px;
  }
  .box.warn {
    border: 2px solid var(--warn);
    background: color-mix(in srgb, var(--warn) 8%, var(--surface));
  }
  .box.ok {
    border-color: color-mix(in srgb, var(--ok) 60%, var(--surface));
    background: color-mix(in srgb, var(--ok) 6%, var(--surface));
  }
  .box.picked {
    border: 2px solid var(--accent);
  }
  .box.bad.picked,
  .box.warn.picked {
    border-color: var(--accent);
  }
  .head,
  .line {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .head div {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .head svg,
  .bell {
    flex: none;
  }
  .bell {
    position: relative;
  }
  .on {
    position: absolute;
    right: -6px;
    bottom: -2px;
  }
  .name {
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  .name.big,
  .alone .name {
    font-size: var(--t3);
  }
  .says {
    color: var(--bad-ink);
  }
  .muted {
    display: block;
    color: var(--muted);
  }
  p {
    margin: 0;
  }
  .figure {
    font-size: var(--t4);
    color: var(--warn-ink);
  }
  .foot {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
  .flow {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--s1) var(--s2);
  }
  .track {
    position: relative;
    display: flex;
    height: 16px;
    min-width: 0;
  }
  .flow .track {
    height: 14px;
  }
  .track i {
    display: block;
    box-sizing: border-box;
    height: 100%;
    border-radius: var(--r1);
  }
  .produced {
    border: 1px solid var(--series-1);
    background: linear-gradient(color-mix(in srgb, var(--series-1) 12%, var(--surface)), color-mix(in srgb, var(--series-1) 46%, var(--surface)));
  }
  .read {
    border: 1px solid var(--series-2);
    background: linear-gradient(color-mix(in srgb, var(--series-2) 14%, var(--surface)), color-mix(in srgb, var(--series-2) 46%, var(--surface)));
  }
  .unread,
  .late {
    border: 1px solid var(--bad);
    background: linear-gradient(90deg, color-mix(in srgb, var(--bad) 14%, var(--surface)), color-mix(in srgb, var(--bad) 45%, var(--surface)));
  }
  .erased i {
    position: absolute;
  }
  .gone {
    background: repeating-linear-gradient(45deg, var(--bad) 0 3px, var(--surface) 3px 6px);
  }
  .mark {
    position: absolute;
    top: -4px;
    bottom: -4px;
    width: 2px;
    background: var(--text);
  }
  .empty {
    height: 16px;
    border: 1.5px dashed var(--bad);
    border-radius: var(--r1);
  }
  .silence {
    display: flex;
    flex: none;
    align-items: center;
    gap: var(--s2);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--accent-soft);
  }
</style>
