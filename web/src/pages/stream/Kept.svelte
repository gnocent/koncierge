<script lang="ts">
  // The state an application keeps, and what an instance would read again. The geometry is `kept.ts`.
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import Barrel from '../../components/streams/Barrel.svelte';
  import Seat from '../../components/streams/Seat.svelte';
  import StreamDefs from '../../components/streams/StreamDefs.svelte';
  import type { StreamApp } from '../../lib/api/ecosystem';
  import { fitMiddle } from '../../lib/fitText';
  import { bytes, duration } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { router } from '../../lib/router.svelte';
  import { backRange } from '../../lib/streamsBack';
  import { whyText } from '../../lib/streamsWhy';
  import Legend from './Legend.svelte';
  import { kept, seenRestores, type Store } from './kept';

  let { app }: { app: StreamApp } = $props();

  let width = $state(0);
  let innerHeight = $state(900);
  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const fit = (text: string, w: number) => fitMiddle(text, w, `400 13px ${family}`);
  const atLeast = (v: number, partial: boolean) => (partial ? t('slist.atLeast', { n: bytes(v) }) : bytes(v));
  const draw = (w: number) => kept({ app, width: w, height: Math.max(420, innerHeight - 400) });
  const f0 = $derived(draw(width));
  const lu = $derived(router.query.get('lu'));
  const pick = (name: string) => router.set({ lu: `store:${name}` });

  /** Why the state is not drawn at all. */
  const none = $derived(
    app.computing ? t('sapp.top.computing')
      : !app.stores.length ? t('sapp.kept.stateless')
        : !app.kept_state ? (app.live ? t('sapp.top.unmeasured') : t('sapp.top.past'))
          : null,
  );
  const size = (v: number | null) => (v === null ? t('sapp.kept.unsized') : bytes(v));
  const copies = (s: Store) => (s.copies === null ? t('sapp.kept.uncopied') : s.copies === 1 ? t('sapp.kept.one') : tn('sapp.topo.copies', s.copies));
  const title = (s: Store) => `${s.name} : ${size(s.bytes)}, ${copies(s)}`;
  const head = $derived.by(() => {
    const total = f0.total === null ? t('sapp.kept.totalUnknown', { why: app.kept_state?.why ? whyText(app.kept_state.why) : t('sapp.top.unmeasured') }) : t('sapp.kept.total', { size: atLeast(f0.total, f0.partial) });
    return [total, tn('sapp.kept.stores', f0.stores), f0.disks === null ? '' : t('sapp.kept.disks', { size: bytes(f0.disks) })].filter(Boolean).join(', ');
  });
  const whole = $derived(f0.total === null ? t('sapp.kept.unsized') : atLeast(f0.total, f0.partial));
  const running = $derived(app.live ? app.restores?.find((r) => r.verdict === 'open') : undefined);
  const unseen = $derived.by(() => {
    const n = seenRestores(app);
    if (n === 'past') return t('sapp.top.past');
    if (n === 'part') return t('sapp.kept.partMissing');
    return n === 'unread' ? t('sapp.top.unmeasured') : n ? tn('sapp.kept.seen', n) : t('sapp.top.noRestore');
  });
  const legend = $derived(
    none ? [] : [
      f0.big ? ('copy' as const) : ('area' as const),
      ...(f0.stacks.some((s) => s.copiesAt.some((c) => c.missing)) ? ['missing' as const] : []),
      ...(f0.tiles.some((s) => s.copies === 1) ? ['singleArea' as const] : []),
      ...(f0.stacks.some((s) => s.approx) ? ['approx' as const] : []),
      ...(f0.seats.some((s) => !f0.blind && s.bytes === null) ? ['unknownPart' as const] : []),
    ],
  );
</script>

<svelte:window bind:innerHeight />

<Legend testid="stream-kept-card" items={legend}>
  <div class="kept" data-testid="stream-kept" bind:clientWidth={width}>
    <DrawDefs />
    <StreamDefs />
    {#if width}
      <DrawBox label={t('sapp.kept.draw')} h={none ? 96 : f0.height} minW={900}>
        {#snippet children(w)}
          {@const f = draw(w)}
          {#if none}
            <text class="m" x="14" y="40" font-size="15">{none}</text>
          {:else}
            <text class="m" x="14" y="24">{head}</text>
            {#each f.stacks as s (s.changelog)}
              <DrawPick label={s.name} pressed={lu === `store:${s.name}`} onpick={() => pick(s.name)} data-testid="stream-kept-store" data-store={s.name}>
                <g>
                  <rect class="hit" class:chosen={lu === `store:${s.name}`} x={s.x - 6} y="34" width={s.w + 12} height={s.base + 30} rx="8" />
                  {#each s.copiesAt as c, k (k)}
                    {#if c.missing}
                      <path class="missing" d={`M${c.x} ${c.base - c.h + 9}V${c.base - 9}A${s.bw / 2} ${s.bw / 7} 0 0 0 ${c.x + s.bw} ${c.base - 9}V${c.base - c.h + 9}A${s.bw / 2} ${s.bw / 7} 0 0 0 ${c.x} ${c.base - c.h + 9}Z`} />
                    {:else}
                      <Barrel x={c.x} base={c.base} w={s.bw} h={c.h} part={s.part} red={s.copies === 1} title={title(s)} />
                    {/if}
                  {/each}
                  <text class="b" x={s.x} y={s.base + 24} font-size="15">{size(s.bytes)}</text>
                  <text x={s.x} y={s.base + 43}><title>{s.name}</title>{fit(s.name, s.w)}</text>
                  <text class={s.copies === 1 ? 'b bad' : 'm'} x={s.x} y={s.base + 61}>{fit(`${copies(s)}, ${t('sapp.life.step', { n: s.step })}${s.approx ? ' ≈' : ''}`, s.w)}</text>
                </g>
              </DrawPick>
            {/each}
            {#each f.groups as g (g.step)}
              <text class="b" x={g.x + 3} y="59">{g.w > 58 ? t('sapp.life.step', { n: g.step }) : g.step}</text>
              {#if g.single.length && g.w > 58}
                <path class="tick" d={`M${g.x + 12} ${g.foot + 1}v7`} />
                <text class="b bad" x={g.x + 3} y={g.foot + 21}>{fit(t('sapp.kept.single', { what: g.single.length > 1 ? tn('sapp.kept.states', g.single.length) : g.single[0] }), Math.max(g.w, 200))}</text>
              {/if}
            {/each}
            {#each f.tiles as s (s.changelog)}
              <DrawPick label={s.name} pressed={lu === `store:${s.name}`} onpick={() => pick(s.name)} data-testid="stream-kept-store" data-store={s.name}>
                <g>
                  <title>{title(s)}</title>
                  <rect class="tile" class:one={s.copies === 1} class:chosen={lu === `store:${s.name}`} x={s.x} y={s.y} width={s.w} height={s.h} rx="5" fill={s.bytes === null ? 'url(#gd-missing)' : undefined} />
                  {#if s.h > 16 && s.w > 61}<text class={s.copies === 1 ? 'b bad' : ''} x={s.x + 7.5} y={s.y + Math.min(s.h / 2 + 4.5, 18)}>{fit(s.name, s.w - 13)}</text>{/if}
                  {#if s.h > 37 && s.w > 61}<text class="m" x={s.x + 7.5} y={s.y + 34}>{size(s.bytes)}</text>{/if}
                </g>
              </DrawPick>
            {/each}

            <line class="rule" x1="14" x2={f.width - 14} y1={f.split - 4} y2={f.split - 4} />
            <text class="b" x="14" y={f.split + 20} font-size="15">{t('sapp.kept.back')}</text>
            {#if running}<text class="b warn" x={f.width - 14} y={f.split + 20} text-anchor="end">{t('sapp.kept.running', { host: running.receiver.split('@').at(-1) ?? running.receiver })}{app.now_ms && app.now_ms > running.from ? t('sapp.kept.running.for', { d: duration(app.now_ms - running.from) }) : ''}</text>{/if}
            {#if !f.seats.length}
              <text class="m" x="14" y={f.split + 52}>{app.instances?.known === false ? t('sapp.presence.unread', { why: whyText(app.instances.why) }) : t('sapp.kept.nobody', { size: whole })}</text>
            {:else if f.blind}
              {#each f.seats as s, i (s.id)}<Seat x={14 + i * 26} y={f.split + 40} size={20} />{/each}
              <text x={14 + f.seats.length * 26 + 10} y={f.split + 55}>{t('sapp.kept.blind', { size: whole })}<tspan class="soft">{` : ${unseen}`}</tspan></text>
            {:else}
              {#each f.seats as s (s.id)}
                <Seat x={14} y={s.y - 10} size={20} />
                <text x="44" y={s.y + 4.5}>{fit(`${s.host || t('sapp.presence.noHost')}, …${s.id.slice(-7)}`, f.bar.a - 54)}</text>
                {#if s.w !== null}<rect class="share" x={f.bar.a} y={s.y - 9} width={s.w} height="18" rx="5" fill={s.bytes === null ? 'url(#gd-missing)' : undefined} />{/if}
                <text x={f.bar.b + 14} y={s.y + 4.5}>
                  <tspan class:strong={s.bytes !== null}>{s.bytes === null ? t('sapp.kept.partUnknown') : bytes(s.bytes)}</tspan><tspan class="soft">{`, ${s.time ? backRange(s.time, t('sapp.top.backTo')) : app.live ? t('sapp.top.backUnknown') : t('sapp.top.past')}`}</tspan>
                </text>
              {/each}
              {#if f.others > 0}<text class="m" x={f.width - 14} y={f.height - 8} text-anchor="end">{tn('sapp.kept.others', f.others)}{f.othersMost !== null ? t('sapp.kept.others.most', { max: bytes(f.othersMost) }) : f.othersUnread ? tn('sapp.kept.others.unread', f.othersUnread) : ''}</text>{/if}
            {/if}
          {/if}
        {/snippet}
      </DrawBox>
    {/if}
  </div>
</Legend>

<style>
  .kept {
    min-width: 0;
    overflow-x: auto;
  }
  .hit {
    fill: transparent;
  }
  .chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .missing {
    fill: var(--surface);
    stroke: var(--bad);
    stroke-dasharray: 5 4;
  }
  .tile {
    stroke: color-mix(in srgb, var(--accent) 55%, var(--surface));
  }
  .tile:not([fill]) {
    fill: color-mix(in srgb, var(--accent) 16%, var(--surface));
  }
  .tile.one {
    fill: color-mix(in srgb, var(--bad) 7%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
  .tick {
    stroke: var(--bad);
    stroke-width: 1.6;
  }
  .rule {
    stroke: var(--border);
  }
  .share {
    stroke: color-mix(in srgb, var(--accent) 55%, var(--surface));
  }
  .share:not([fill]) {
    fill: color-mix(in srgb, var(--accent) 24%, var(--surface));
  }
  .soft {
    fill: var(--muted);
  }
  .strong {
    font-weight: 600;
  }
</style>
