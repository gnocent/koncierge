<script lang="ts">
  // The path of a write through a broker: the six places (producers, network, queue, leader, copies, response), what Kafka times (from the entry
  // in the queue to the answer gone), the rule of the time and a ribbon from each step to its length. The step that costs the time is amber.
  // What is not measured is hatched, never 0. The bands in time and the advice are drawn under it by the page.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import { t, tnk, type Key } from '../../../lib/i18n';
  import type { WriteBroker, Writes } from '../../../lib/api/writes';
  import { duration } from '../../../lib/writes/said';
  import type { Place } from './writeSteps';
  import { BOX, columns, crate, feetOf, grid, pathOf, RULER, rulerOf, type Foot } from './writePath';

  let { broker, writes, mute, now, chosen = null, onpick }: { broker: WriteBroker; writes: Writes; mute: { since: number | null } | null; now: number; chosen?: Place | null; onpick?: (p: Place) => void } = $props();

  let width = $state(0);
  // A card too narrow for the six boxes scrolls; the boxes never overlap.
  const W = $derived(Math.max(width, 940));
  const words = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tnk(k, n, v) };
  const m = $derived(pathOf(broker, writes, mute, now));
  const cols = $derived(columns(W));
  const feet = $derived(feetOf(m, words, cols.tight));
  const ruler = $derived(rulerOf(m, cols, W, words));
  const X = $derived(cols.x);
  const L = $derived(cols.w);
  const dead = $derived(m.mode !== 'full');
  const fault = $derived(m.fault);
  const { y, h } = BOX;
  const bas = y + h;
  const gap = $derived(X[1] - X[0] - L[0]);

  // The bracket of what Kafka times: its figure, then what it is compared with.
  const total = $derived(m.mode === 'full' ? (m.total === null ? null : duration(m.total)) : null);
  const dit = $derived(total ?? t(m.mode === 'empty' ? 'wr.path.noWrite' : 'wr.path.unknown'));
  const sous = $derived(total === null ? '' : m.same ? t('wr.path.asUsual') : m.usual === null ? '' : t('wr.path.usual', { ms: duration(m.usual)! }));
  const a = $derived(X[2]);
  const b = $derived(X[5] + L[5]);
  const wt = $derived(dit.length * 13 + 16);
  const ws = $derived(sous.length * 6.6);
  const mid = $derived((a + b) / 2);
  const g0 = $derived(mid - (wt + ws) / 2 - 10);
  const g1 = $derived(mid + (wt + ws) / 2 + 10);

  const cc = $derived(cols.tight ? 31 : 42);
  const cells = $derived(m.producers.messages === null ? [] : crate(cc, m.producers.messages, m.producers.slots));
  const slots = $derived(cols.tight ? 5 : 7);
  const queued = $derived(m.queue.size === null ? 0 : Math.min(slots, Math.ceil((m.queue.size / m.queue.max) * slots * 1.6)));
  const xa = $derived(15.5 + slots * 15.5);
  const xt = $derived(cols.tight ? 118 : xa + 14);
  const journal = $derived(cols.tight ? 5 : 6);
  const named = $derived(m.copies.followers.length <= 7);
  const side = $derived(cols.tight ? 20 : 22.5);
  const many = $derived(grid(Math.max(0, m.copies.followers.length - (m.copies.waited === null ? 0 : 1)), L[4] - 24 - (m.copies.waited === null ? 0 : 44), 42));
  const lie = $derived(m.copies.acks !== false);
  // The followers one after the other, a gap between two racks.
  const row = $derived.by(() => {
    let x = X[4] + 12;
    let last: string | null = null;
    return m.copies.followers.map((f) => {
      if (last !== null && last !== f.paint) x += 7;
      last = f.paint;
      const at = x;
      x += side + 3;
      return { ...f, x: at };
    });
  });
  const small = $derived(m.copies.followers.filter((f) => !f.waited));
  const waitedId = $derived(m.copies.waited);
  const amber = $derived(m.copies.amber);

  const busyOf = (v: number | null) => (v === null ? null : Math.min(1, v));
  const hot = (v: number | null) => v !== null && v > 0.8;
  const net = $derived(fault === 'response');
  const tone = (on: boolean) => (on ? 'warn' : '');
</script>

{#snippet box(i: number, name: string, picto: 'net-in' | 'plug' | 'queue' | 'disk' | 'copies' | 'reply', on: boolean, id: Place)}
  <!-- A place is chosen by a click or from the keyboard: the column on the right then says its detail. -->
  <g data-testid="write-place-{id}" data-warn={on} data-chosen={chosen === id} class="place" role="button" tabindex="0" aria-pressed={chosen === id} aria-label={t('wr.path.pick', { place: name })} onclick={() => onpick?.(id)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onpick?.(id))}>
    <rect x={X[i]} {y} width={L[i]} height={h} rx="10" class="box" class:warn={on} stroke-width={on ? 2 : 1} />
    {#if chosen === id}<rect x={X[i] - 3} y={y - 3} width={L[i] + 6} height={h + 6} rx="12" class="pick" />{/if}
    {#if on}<rect x={X[i] + 1} y={y + 1} width={L[i] - 2} height={h - 2} rx="9" class="wash" />{/if}
    <DrawPicto name={picto} x={X[i] + 11} y={y + 9} size={17} />
    <text x={X[i] + 34} y={y + 22} class="b" font-size="13">{name}</text>
  </g>
{/snippet}
{#snippet foot(i: number, f: Foot, dx = 0)}
  <text x={X[i] + 12 + dx} y={y + h - 24} class="b" class:warnInk={f.warn} font-size="13">{f.value}</text>
  <text x={X[i] + 12 + dx} y={y + h - 9} class="m" font-size="12">{f.detail}</text>
{/snippet}
{#snippet hatch(x: number, yy: number, w: number, hh: number, r: number)}
  <rect {x} y={yy} width={w} height={hh} rx={r} fill="url(#wp-hach)" class="hatched" />
{/snippet}
{#snippet gauge(x: number, yy: number, w: number, hh: number, busy: number | null)}
  {#if busy === null}{@render hatch(x, yy, w, hh, 4)}{:else}
    <rect {x} y={yy} width={w} height={hh} rx={hh / 2.6} class="track" />
    {#if busy > 0}<rect {x} y={yy} width={Math.max(2.5, w * busy)} height={hh} rx={Math.min(hh / 2.6, Math.max(2.5, w * busy) / 2)} fill={hot(busy) ? 'url(#wp-warn)' : 'url(#wp-gris)'} stroke={hot(busy) ? 'var(--warn)' : 'var(--rack-n)'} stroke-width=".8" />{/if}
  {/if}
{/snippet}

<div class="path" bind:clientWidth={width} data-testid="broker-write-path" data-mode={m.mode}>
  {#if width}
    <svg {width} height={RULER.y + RULER.h + 26} viewBox="0 0 {W} {RULER.y + RULER.h + 26}" role="group" aria-label={t('wr.path.label')}>
      <defs>
        <linearGradient id="wp-bleu" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity=".12" /><stop offset="1" stop-color="var(--series-1)" stop-opacity=".46" /></linearGradient>
        <linearGradient id="wp-queue" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity=".1" /><stop offset="1" stop-color="var(--series-1)" stop-opacity=".24" /></linearGradient>
        <linearGradient id="wp-leader" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity=".24" /><stop offset="1" stop-color="var(--series-1)" stop-opacity=".46" /></linearGradient>
        <linearGradient id="wp-copies" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity=".44" /><stop offset="1" stop-color="var(--series-1)" stop-opacity=".72" /></linearGradient>
        <linearGradient id="wp-response" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--series-1)" stop-opacity=".7" /><stop offset="1" stop-color="var(--series-1)" stop-opacity=".95" /></linearGradient>
        <linearGradient id="wp-warn" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--warn)" stop-opacity=".34" /><stop offset="1" stop-color="var(--warn)" stop-opacity=".72" /></linearGradient>
        <linearGradient id="wp-gris" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--disk)" stop-opacity=".18" /><stop offset="1" stop-color="var(--disk)" stop-opacity=".46" /></linearGradient>
        <linearGradient id="wp-papier" x1="0" x2="1"><stop offset="0" stop-color="var(--surface)" /><stop offset="1" stop-color="var(--surface-2)" /></linearGradient>
        <pattern id="wp-hach" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="6" height="6" fill="var(--surface)" /><rect width="2" height="6" fill="color-mix(in srgb, var(--muted) 45%, var(--surface))" /></pattern>
        <pattern id="wp-raye" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="6" height="6" fill="color-mix(in srgb, var(--warn) 9%, var(--surface))" /><rect width="1.6" height="6" fill="color-mix(in srgb, var(--warn) 58%, var(--surface))" /></pattern>
      </defs>

      <g data-anchor="trajet">
      <!-- The pipe, and the batches that go through it. -->
      <rect x={X[0] + 20} y={y + 51} width={X[5] + L[5] - X[0] - 40} height="14" fill="url(#wp-bleu)" opacity=".75" />
      {#each [0, 1, 2, 3, 4] as i (i)}<path d="M{X[i] + L[i] + gap / 2 - 3} {y + 54}l5 4.5l-5 4.5" class="chevron" />{/each}

      <!-- What Kafka times: from the entry in the queue to the answer gone. -->
      <text x={X[0]} y="31" class="m" font-size="12">{t('wr.path.outside')}</text>
      <path d="M{a} 19v14M{b} 19v14M{a} 26H{g0}M{g1} 26H{b}" class="bracket" />
      <text x={mid - ws / 2 - 4} y="34" text-anchor="middle" class="b" class:muted={dead} class:warnInk={!!fault} font-size={dead ? 18 : 24} data-testid="write-total">{dit}</text>
      <text x={mid + wt / 2 - 4} y="32" text-anchor="middle" class="m" font-size="13" data-testid="write-usual">{sous}</text>

      <!-- 1. Producers. -->
      {@render box(0, t('wr.path.place.producers'), 'net-in', m.producers.quota, 'producers')}
      {#if dead || m.producers.messages === null}
        {@render hatch(X[0] + 12, y + 33, cc - 2, cc - 2, 5)}
      {:else}
        <g transform="translate({X[0] + 12} {y + 32})">
          <rect width={cc} height={cc} rx={cc * 0.12} fill="url(#wp-papier)" class="crate" />
          {#each cells as c, i (i)}
            {#if c.full}<rect x={c.x + c.s * 0.09} y={c.y + c.s * 0.09} width={c.s * 0.82} height={c.s * 0.82} rx={c.s * 0.18} fill="url(#wp-copies)" stroke="var(--series-1)" stroke-width=".7" />{:else}<circle cx={c.x + c.s / 2} cy={c.y + c.s / 2} r={Math.max(0.6, c.s * 0.08)} class="slot" />{/if}
          {/each}
        </g>
        {#if feet.batch}
          <text x={X[0] + (cols.tight ? 18 : 20) + cc} y={y + 50} class="b" font-size="13">{feet.batch.messages}</text>
          <text x={X[0] + (cols.tight ? 18 : 20) + cc} y={y + 66} class="m" font-size="12">{feet.batch.size}</text>
        {/if}
      {/if}
      {#if m.producers.quota}<rect x={X[0] + 6} y={y + h - 20} width={L[0] - 12} height="15" rx="4" class="back" opacity=".18" />{/if}
      {@render foot(0, feet.producers)}

      <!-- 2. Network threads. -->
      {@render box(1, t('wr.path.place.network'), 'plug', net, 'network')}
      {#each [0, 1, 2] as i (i)}{@render gauge(X[1] + 12, y + 35 + i * 13, L[1] - 24, 9, dead ? null : busyOf(m.network.busy))}{/each}
      {@render foot(1, feet.network)}

      <!-- 3. The queue, then the threads that serve it. -->
      {@render box(2, t('wr.step.queue'), 'queue', fault === 'queue', 'queue')}
      {#each Array.from({ length: slots }, (_, i) => i) as i (i)}
        {@const on = !dead && slots - 1 - i < queued}
        <rect x={X[2] + 12 + i * 15.5} y={y + 39} width="12.5" height="24" rx="3" fill={dead ? 'url(#wp-hach)' : on ? 'url(#wp-warn)' : 'var(--surface)'} stroke={on ? 'var(--warn)' : 'var(--border-strong)'} stroke-width={on ? 1 : 0.9} stroke-dasharray={on || dead ? undefined : '2.5 2'} />
      {/each}
      <path d="M{X[2] + xa} {y + 46.5}l5 4.5l-5 4.5" class="chevron muted" />
      {#each Array.from({ length: 8 }, (_, i) => i) as i (i)}
        {@const xx = X[2] + xt + (i % 4) * 21}
        {@const yy = y + 33 + Math.floor(i / 4) * 20}
        {@const busy = dead ? null : busyOf(m.queue.busy)}
        {#if busy === null}{@render hatch(xx, yy, 17, 17, 4)}{:else}
          <rect x={xx} y={yy} width="17" height="17" rx="4" class="track" />
          <rect x={xx} y={yy + 17 * (1 - busy)} width="17" height={Math.max(1.2, 17 * busy)} rx={busy > 0.4 ? 4 : 0.8} fill={hot(busy) ? 'url(#wp-warn)' : 'url(#wp-gris)'} stroke={hot(busy) ? 'var(--warn)' : 'var(--rack-n)'} stroke-width=".8" />
        {/if}
      {/each}
      {@render foot(2, feet.queue)}
      {@render foot(2, feet.handlers, xt - 12)}

      <!-- 4. The leader: its log, where the batch is added at the end. -->
      {@render box(3, t('wr.step.leader'), 'disk', fault === 'leader', 'leader')}
      {#each Array.from({ length: journal }, (_, i) => i) as i (i)}
        {#if dead}{@render hatch(X[3] + 12 + i * 18.6, y + 39, 16, 24, 3)}{:else}
          <rect x={X[3] + 12 + i * 18.6} y={y + 39} width="16" height="24" rx="3" fill={i === journal - 1 ? (fault === 'leader' ? 'url(#wp-warn)' : 'url(#wp-copies)') : 'url(#wp-queue)'} stroke={i === journal - 1 && fault === 'leader' ? 'var(--warn)' : 'var(--series-1)'} stroke-width={i === journal - 1 ? 1.2 : 0.6} />
        {/if}
      {/each}
      {#if feet.leader.warn}<rect x={X[3] + 6} y={y + h - 20} width={L[3] - 12} height="15" rx="4" class="back" opacity=".2" />{/if}
      {@render foot(3, feet.leader)}

      <!-- 5. The copies: the follower brokers, each in the colour of its rack; the one that is waited for in amber. -->
      {@render box(4, t('wr.step.copies'), 'copies', fault === 'copies', 'copies')}
      {#if dead}
        {@render hatch(X[4] + 12, y + 39, L[4] - 24, 24, 5)}
      {:else if named}
        {#each row as f (f.id)}
          <rect x={f.x} y={y + 39} width={side} height="24" rx="5" fill={f.waited && amber ? 'url(#wp-warn)' : `color-mix(in srgb, ${f.paint} ${lie ? 14 : 0}%, var(--surface))`} stroke={f.waited && amber ? 'var(--warn)' : f.paint} stroke-width={f.waited ? 2 : 1} stroke-dasharray={lie ? undefined : '3 2.4'} data-testid="write-follower-{f.id}" />
          <text x={f.x + side / 2} y={y + 55.5} text-anchor="middle" class:m={!lie} font-size="12" font-weight={f.waited ? 700 : 600}>{f.id}</text>
        {/each}
      {:else}
        {#if waitedId !== null}
          <rect x={X[4] + 12} y={y + 36} width="34" height="30" rx="6" fill={amber ? 'url(#wp-warn)' : 'var(--surface)'} stroke={amber ? 'var(--warn)' : 'var(--border-strong)'} stroke-width="2" data-testid="write-follower-{waitedId}" />
          <text x={X[4] + 29} y={y + 56} text-anchor="middle" font-size="13" font-weight="700">{waitedId}</text>
        {/if}
        {#each small as f, i (f.id)}
          <rect x={X[4] + 12 + (waitedId === null ? 0 : 44) + (i % many.cols) * (many.s + 2.5)} y={y + 36 + Math.floor(i / many.cols) * (many.s + 2.5)} width={many.s} height={many.s} rx={many.s * 0.28} fill="color-mix(in srgb, {f.paint} {lie ? 22 : 0}%, var(--surface))" stroke={f.paint} stroke-width=".9" stroke-dasharray={lie ? undefined : '2 1.6'} data-testid="write-follower-{f.id}" />
        {/each}
      {/if}
      {@render foot(4, feet.copies)}

      <!-- 6. The response. -->
      {@render box(5, t('wr.step.response'), 'reply', net, 'response')}
      <path d="M{X[5] + L[5] - 16} {y + 51}H{X[5] + 18}m6 -6l-6 6l6 6" class="reply" class:warnLine={net} class:dashed={dead} />
      {@render foot(5, feet.response)}
      </g>

      <!-- The rule of the time. -->
      {#each ruler.segs as s (s.step)}
        {@const c1 = bas + (RULER.y - bas) * 0.55}
        {@const c2 = bas + (RULER.y - bas) * 0.45}
        {@const top = bas + (s.fault ? 1 : 0.5)}
        <path d="M{s.from} {top}C{s.from} {c1} {s.p} {c2} {s.p} {RULER.y}H{s.q}C{s.q} {c2} {s.from + s.wide} {c1} {s.from + s.wide} {top}Z" fill={s.fault ? 'var(--warn)' : 'var(--series-1)'} opacity={s.fault ? 0.24 : 0.12} />
      {/each}
      <g data-anchor="regle">
      <rect x={ruler.r0} y={RULER.y} width={ruler.r1 - ruler.r0} height={RULER.h} rx="6" class={ruler.silence ? 'hatched' : 'rail'} fill={ruler.silence ? 'url(#wp-hach)' : undefined} data-testid="write-ruler" />
      {#each ruler.segs as s (s.step)}
        <rect x={s.p} y={RULER.y} width={Math.max(1.4, s.q - s.p)} height={RULER.h} rx={Math.min(5, (s.q - s.p) / 2)} fill={s.fault ? 'url(#wp-warn)' : `url(#wp-${s.step})`} stroke={s.fault ? 'var(--warn)' : 'var(--series-1)'} stroke-width="1" data-testid="write-seg-{s.step}" data-warn={s.fault} />
        {#if s.label}<text x={s.labelX} y={RULER.y + 17.5} text-anchor="middle" class="b" class:warnInk={s.fault} font-size="13">{s.label}</text>{/if}
      {/each}
      {#if ruler.small}<text x={ruler.small.x} y={RULER.y + 17.5} class="m" font-size="12" data-testid="write-small">{ruler.small.text}</text>{/if}
      {#if ruler.throttle}
        <rect x={ruler.throttle.x} y={RULER.y} width={ruler.throttle.w} height={RULER.h} rx="6" fill="url(#wp-raye)" stroke="var(--warn)" stroke-width="1" />
        <text x={ruler.throttle.x + ruler.throttle.w / 2} y={RULER.y + 17.5} text-anchor="middle" class="b warnInk halo" font-size="13" data-testid="write-throttle">{ruler.throttle.text}</text>
      {/if}
      {#if ruler.limit}<path d="M{ruler.limit.x} {RULER.y - 6}V{RULER.y + RULER.h + 5}" class="limit" />{/if}
      {#if ruler.usual}<path d="M{ruler.usual.x} {RULER.y - 6}V{RULER.y + RULER.h + 5}" class="usualLine" />{/if}
      {#each ruler.ticks as k (k.x)}
        <text x={k.x} y={RULER.y + RULER.h + 17} text-anchor={k.start ? 'start' : k.end ? 'end' : 'middle'} class="m" font-size="12">{k.text}</text>
      {/each}
      {#if ruler.limit}<text x={ruler.limit.textX} y={RULER.y + RULER.h + 17} text-anchor={ruler.limit.end ? 'end' : 'middle'} class="b warnInk" font-size="12" data-testid="write-limit">{ruler.limit.text}</text>{/if}
      {#if ruler.usual}<text x={ruler.usual.x + 14} y={RULER.y + RULER.h + 17} font-size="12" data-testid="write-usual-mark">{ruler.usual.text}</text>{/if}
      {#if ruler.silence}<text x={(ruler.r0 + ruler.r1) / 2} y={RULER.y + 17.5} text-anchor="middle" class="b halo" font-size="13" data-testid="write-silence">{ruler.silence}</text>{/if}
      </g>
    </svg>
  {/if}
</div>

<style>
  .path {
    flex: none;
    min-width: 0;
    overflow-x: auto;
  }
  svg {
    display: block;
    font-family: inherit;
    fill: var(--text);
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.warn {
    stroke: var(--warn);
  }
  /* The words lie over the boxes: the click goes to the box. */
  svg text {
    pointer-events: none;
  }
  .place {
    cursor: pointer;
  }
  .place:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .pick {
    fill: none;
    stroke: var(--accent);
    stroke-width: 2px;
  }
  .wash {
    fill: var(--warn);
    opacity: 0.08;
  }
  .b {
    font-weight: 600;
  }
  .m,
  .muted {
    fill: var(--muted);
  }
  .warnInk {
    fill: var(--warn-ink);
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 5px;
    stroke-linejoin: round;
  }
  .track {
    fill: var(--border);
    opacity: 0.5;
  }
  .rail {
    fill: color-mix(in srgb, var(--border) 45%, var(--surface));
  }
  .hatched {
    stroke: var(--border-strong);
    stroke-width: 0.8px;
  }
  .crate {
    stroke: var(--pic-line);
  }
  .slot {
    fill: var(--border-strong);
  }
  .back {
    fill: var(--warn);
  }
  .chevron,
  .reply,
  .bracket,
  .limit,
  .usualLine {
    fill: none;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
  .chevron {
    stroke: var(--series-1);
    stroke-width: 1.8px;
  }
  .chevron.muted {
    stroke: var(--muted);
    stroke-width: 1.5px;
  }
  .reply {
    stroke: var(--series-1);
    stroke-width: 2.4px;
  }
  .reply.warnLine {
    stroke: var(--warn);
  }
  .reply.dashed {
    stroke: var(--muted);
    stroke-dasharray: 4 4;
  }
  .bracket {
    stroke: var(--text);
    stroke-width: 1.6px;
  }
  .limit {
    stroke: var(--warn);
    stroke-width: 1.8px;
  }
  .usualLine {
    stroke: var(--text);
    stroke-width: 1.8px;
  }
</style>
