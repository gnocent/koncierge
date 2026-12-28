<script lang="ts">
  // The summary of an application of many steps: read like lines of text. The geometry is `steps.ts`.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import Pic from '../../components/group/draw/DrawPicto.svelte';
  import Barrel from '../../components/streams/Barrel.svelte';
  import StreamDefs from '../../components/streams/StreamDefs.svelte';
  import type { StreamNodeKind } from './detail';
  import type { StreamApp } from '../../lib/api/ecosystem';
  import { fitMiddle } from '../../lib/fitText';
  import { bytes, num } from '../../lib/format';
  import { link, tint } from '../../lib/groupDraw';
  import { kilo, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import Legend from './Legend.svelte';
  import Pipe from './Pipe.svelte';
  import { steps, type Box } from './steps';

  let { app, selected, onpick }: { app: StreamApp; selected: string | null; onpick: (kind: StreamNodeKind, id: string) => void } = $props();

  let width = $state(0);
  let innerHeight = $state(900);
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const fit = (text: string, w: number) => fitMiddle(text, w, `400 13px ${family}`);
  const q = $derived(router.query.get('q') ?? '');
  const draw = (w: number) => steps(app, { width: w, height: Math.max(360, innerHeight - 400), q, word: t('slist.step', { n: '' }).trim() });
  const f0 = $derived(draw(width));

  /** What the foot of a box says: its lateness, else its copy, else what waits; what is not known is said so. */
  function said(b: Box) {
    if (b.late && b.lag !== null) return { text: `${kilo(b.lag)} · ${span(b.behind_ms! / 1000)}`, tone: 'bad b' };
    if (b.single) return { text: t(b.w > 150 ? 'sapp.steps.single' : 'sapp.steps.single.short'), tone: 'bad b' };
    if (b.lag === null) return { text: t('sapp.life.unmeasured'), tone: 'm' };
    const unread = t(b.lag === 1 ? 'slist.top.unread.one' : 'slist.top.unread.other', { v: num(b.lag) });
    return { text: app.behind_judged === false || (b.lag > 0 && b.behind_ms === null) ? `${unread}, ${t('sapp.life.notJudged')}` : unread, tone: (b.behind_ms ?? 0) >= 60_000 ? 'warn' : 'm' };
  }
</script>

<svelte:window bind:innerHeight />

{#snippet filtre()}
  <input type="search" class="find" data-testid="stream-steps-filter" aria-label={t('sapp.steps.filter')} placeholder={t('sapp.steps.filter')} value={q} oninput={(e) => router.set({ q: e.currentTarget.value || null })} />
{/snippet}

<Legend testid="stream-legend" {filtre} items={['kept', ...(f0.boxes.some((b) => b.single) ? ['single' as const] : []), 'certain', 'supposed', 'between']}>
  <div class="steps" data-testid="stream-drawing" bind:clientWidth={width}>
    <DrawDefs />
    <StreamDefs />
    {#if width}
      <DrawBox label={t('sapp.topo.draw')} h={f0.height} minW={900}>
        {#snippet children(w)}
          {@const f = draw(w)}
          <text class="m" font-size="13" x="14" y="24">{t('sapp.topo.head.read')}</text>
          <text class="m" font-size="13" x={f.x0} y="24">{t('sapp.steps.head', { n: app.subtopologies.length })}</text>
          {#if f.boxes[0]}
            {#each f.sources as s (s.topic)}
              <path d={link(14 + s.w, s.y + 13, f.x0, s.ribbon, 8, 7)} fill={tint('read', 'flow')} />
            {/each}
          {:else}
            <text class="m" font-size="13" x={f.x0} y="70" data-testid="stream-steps-none">{t('sapp.steps.none')}</text>
          {/if}
          {#each f.sources as s (s.topic)}
            <DrawPick label={s.topic} pressed={selected === `src:${s.topic}`} onpick={() => onpick('src', s.topic)} data-testid="stream-source" data-topic={s.topic}>
              <rect class="box" class:chosen={selected === `src:${s.topic}`} x="14" y={s.y} width={s.w} height="34" rx="8" />
              <Pic name="messages" x={22} y={s.y + 9} size={16} />
              <text font-size="13" x="45" y={s.y + 21.5}><title>{s.topic}</title>{fit(s.topic, s.w - 38)}</text>
            </DrawPick>
          {/each}
          {#if f.moreSources}<text class="m" font-size="13" x="45" y={f.sources.at(-1)!.y + 56}>{t('slist.more', { n: f.moreSources })}</text>{/if}

          {#each f.boxes as b (b.index)}
            {@const words = said(b)}
            <g data-testid="stream-subtopology" data-index={b.index}>
              <rect class="step" class:bad={b.bad} class:late={b.late} x={b.x} y={b.y} width={b.w} height={b.h} rx="11" />
              <DrawPick label={t('sapp.topo.step', { n: b.index })} pressed={selected === `step:${b.index}`} onpick={() => onpick('step', String(b.index))} data-testid="stream-step">
                <text class="b" font-size="15" x={b.x + 13} y={b.y + 23}>{t('sapp.topo.step', { n: b.index })}</text>
              </DrawPick>
              {#if b.stores}<text class="m" font-size="13" x={b.x + b.w - 12} y={b.y + 23} text-anchor="end">{b.bytes === null ? '—' : bytes(b.bytes)}</text>
              {:else}<text class="m" font-size="13" x={b.x + b.w / 2} y={b.y + b.h / 2 + 5} text-anchor="middle">{t('slist.stateless')}</text>{/if}
              {#each b.barrels as k (k.changelog)}
                <DrawPick label={k.name} pressed={selected === `store:${k.name}`} onpick={() => onpick('store', k.name)} data-testid="stream-store" data-store={k.name}>
                  <Barrel x={k.x} base={b.y + b.h - 40} w={k.w} h={b.h - 76} part={k.part} red={k.copies === 1} title={`${k.name} : ${k.bytes === null ? t('sdraw.legend.unsized') : bytes(k.bytes)}${k.copies === null ? '' : `, ${tn('sapp.topo.copies', k.copies)}`}`} />
                </DrawPick>
              {/each}
              {#if b.more > 0}<text class="m" font-size="12" x={b.x + b.w - 12} y={b.y + b.h - 26} text-anchor="end">+{b.more}</text>{/if}
              <text class={words.tone} font-size="13" x={b.x + 13} y={b.y + b.h - 14}>{fit(words.text, b.w - 22)}</text>
            </g>
          {/each}
          {#if f.rest}
            {@const r = f.rest}
            <g data-testid="stream-steps-rest">
              <rect class="rest" x={r.x} y={r.y} width={r.w} height={r.h} rx="11" />
              <text class="m" font-size="13" x={r.x + r.w / 2} y={r.y + r.h / 2 + 5} text-anchor="middle">{fit(tn(r.upToDate ? 'sapp.steps.rest.ok' : 'sapp.steps.rest', r.n), r.w - 12)}</text>
            </g>
          {/if}

          {#each f.pipes as p (p.topic)}
            <Pipe pipe={p} app={app.name} small selected={selected === `rep:${p.topic}`} onpick={() => onpick('rep', p.topic)} />
          {/each}
          {#each f.wraps as r (r.pipe.topic)}
            <path class="wrap" class:sup={!r.pipe.certain} d={r.d} />
            <path class="head" d={r.head} />
            <DrawPick label={r.pipe.topic} pressed={selected === `rep:${r.pipe.topic}`} onpick={() => onpick('rep', r.pipe.topic)} data-testid="stream-repartition" data-topic={r.pipe.topic}>
              <g>
                <title>{r.pipe.topic}</title>
                <rect class="plate" x={r.x - 24} y={r.y - 9} width="48" height="18" rx="6" />
                <text class="b" font-size="13" x={r.x} y={r.y + 4.5} text-anchor="middle">{r.pipe.lag === null ? '—' : kilo(r.pipe.lag)}</text>
              </g>
            </DrawPick>
          {/each}
        {/snippet}
      </DrawBox>
    {/if}
  </div>
</Legend>

<style>
  .steps {
    min-width: 0;
    overflow-x: auto;
  }
  .find {
    width: 14rem;
    max-width: 100%;
  }
  .box,
  .plate {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .plate {
    stroke: none;
  }
  .step {
    fill: color-mix(in srgb, var(--accent) 3%, var(--surface));
    stroke: color-mix(in srgb, var(--accent) 45%, var(--surface));
    stroke-width: 1.2;
  }
  .step.late {
    fill: color-mix(in srgb, var(--bad) 7%, var(--surface));
  }
  .step.bad {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .rest {
    fill: none;
    stroke: var(--border-strong);
    stroke-dasharray: 4 3;
  }
  .chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .wrap {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.8;
  }
  .sup {
    stroke-dasharray: 4 3;
  }
  .head {
    fill: var(--muted);
  }
</style>
