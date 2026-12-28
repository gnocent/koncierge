<script lang="ts">
  import { room as measured } from '../../../lib/room';
  // No channel: what rings stops at three empty places, each with what opens it and what would be received.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import type { Snippet } from 'svelte';
  import { fitLines } from '../../../lib/fitText';
  import { ribbon } from '../../../lib/groupDraw';
  import { objectOf } from '../../../lib/alerts';
  import { t, tk, tn, type Key } from '../../../lib/i18n';
  import { href } from '../../../lib/router.svelte';
  import { nothing } from './frame';
  import { GRAVITIES, type Screen } from './read';

  let { screen, canWrite, children }: { screen: Screen; canWrite: boolean; children: Snippet } = $props();

  let width = $state(0);
  let room = $state(0);
  const rang = $derived(GRAVITIES.map((g) => screen.open[g].length));
  const least = $derived(nothing(rang, width).height);
  const f = $derived(nothing(rang, width, room));
  const LOOK = { group: 'members', topic: 'production', broker: 'activity' } as const;
  const OPACITY = [0.95, 0.75, 0.5];

  const font = (weight = 400) => `${weight} 13px ${getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif'}`;
  const cut = (text: string, avail: number, weight = 400) => (width ? fitLines(text, Math.max(0, avail), font(weight), 1) : text);
  const gravity = (g: (typeof GRAVITIES)[number]) => t(`events.severity.${g}` as Key).replace(/^./, (x) => x.toUpperCase());

  // What would be received is made of the alerts going on, the worst first, one per place in turn.
  const open = $derived(GRAVITIES.flatMap((g) => screen.open[g]));
  const places = $derived(
    (
      [
        { id: 'mail', icon: 'mail', section: 'alerts', now: false, fields: [['chan.empty.relay', 'smtp.example.org:25'], ['chan.empty.recipients', 'exploitation@example.org']], to: 'exploitation@example.org' },
        { id: 'webhook', icon: 'plug', section: 'alerts', now: false, fields: [['chan.empty.address', 'https://chat.example.org/hook'], ['chan.empty.shape', t('chan.empty.shapes')]], to: 'Koncierge' },
        { id: 'team', icon: 'team', section: 'teams', now: true, fields: [['chan.empty.field.team', screen.bare?.[0]?.name ?? t('chan.empty.teamName')], ['chan.empty.teamAddress', 'equipe@example.org']], to: screen.bare?.[0]?.name ?? t('chan.empty.teamName') },
      ] as const
    ).map((p, i) => ({ ...p, sample: open.length ? open[i % open.length] : undefined })),
  );
</script>

<DrawDefs />
<svg width="0" height="0" aria-hidden="true" style="position:absolute">
  <linearGradient id="chan-flow" x1="0" x2="1"><stop offset="0" stop-color="var(--accent)" stop-opacity="0.3" /><stop offset="1" stop-color="var(--accent)" stop-opacity="0.65" /></linearGradient>
</svg>
<div class="scroll" style:min-height="{least}px" {@attach measured((w, h) => { width = w; room = h; })}>
  {#if width}
    <svg viewBox={`0 0 ${f.width} ${f.height}`} width={f.width} height={f.height} role="group" aria-label={t('chan.question')} data-testid="alert-channels-none">
      <text class="m" x={f.rings[0].x} y="22">{t(f.narrow ? 'chan.empty.openShort' : 'chan.empty.open')}</text>
      <text class="m" x={f.places[0].x} y="22">{t(f.narrow ? 'chan.empty.waysShort' : 'chan.empty.ways')}</text>
      <text class="m" x={f.fields} y="22">{t('chan.empty.needs')}</text>
      <text class="m" x={f.seen.x} y="22">{t('chan.empty.seen')}</text>

      {#each f.ribbons as r, i (i)}
        <path d={ribbon([{ x: r.from[0], y: r.from[1], w: r.w }, { x: r.to[0], y: r.to[1], w: r.w }]).body} fill="url(#chan-flow)" opacity={OPACITY[r.gravity]} />
      {/each}
      <path class="stop" d={`M${f.stop.x} ${f.stop.y1}V${f.stop.y2}`} />

      {#each GRAVITIES as g, j (g)}
        {@const box = f.rings[j]}
        {@const c = box.y + box.h / 2}
        {@const n = screen.open[g].length}
        <rect class="paper" x={box.x} y={box.y} width={box.w} height={box.h} rx="11" />
        {#if g === 'severe'}<rect class="sign" x={box.x + 14} y={c - 39} width="12" height="12" rx="1" />
        {:else if g === 'warn'}<path class="sign" d={`M${box.x + 20} ${c - 40}l7.5 13.5h-15Z`} />
        {:else}<circle class="ring" cx={box.x + 20} cy={c - 33} r="5.4" />{/if}
        <text class="b big" x={box.x + 36} y={c - 28}>{gravity(g)}</text>
        <text class="b fig" x={box.x + 12} y={c + 3}>{n}</text>
        <text class="m" x={box.x + 12} y={c + 22}>{tn('chan.draw.alerts', n)}</text>
        <text class="m" x={box.x + 12} y={c + 41}>{t('chan.empty.going')}</text>
      {/each}

      {#each places as p, i (p.id)}
        {@const box = f.places[i]}
        {@const y0 = box.y + box.h / 2 - 52}
        <rect class="free" x={box.x} y={box.y} width={box.w} height={box.h} rx="11" />
        <DrawPicto name={p.icon} x={box.x + 14} y={y0 + 4} size={28} />
        <text class="b big" x={box.x + 54} y={y0 + 18}>{t(`chan.empty.${p.id}` as Key)}</text>
        <text class="m" x={box.x + 54} y={y0 + 37}>{cut(t(`chan.empty.${p.id}.of` as Key), f.fields - box.x - 62)}</text>
        <path class="when" d={p.now ? `M${box.x + 61} ${y0 + 50}l-6 8h4l-2 7l7-9h-4z` : `M${box.x + 65} ${y0 + 54}a5.5 5.5 0 1 0 0.5 5M${box.x + 66} ${y0 + 50}v5h-5`} />
        <text class="t" x={box.x + 72} y={y0 + 62}>{t(p.now ? 'chan.empty.now' : 'chan.empty.restart')}</text>
        {#if canWrite}
          <a href={href('/settings', { section: p.section })} data-testid={`channels-open-${p.id}`}>
            <rect class="open" x={box.x + 54} y={y0 + 76} width="190" height="28" rx="7" />
            <text class="go" x={box.x + 149} y={y0 + 94.5} text-anchor="middle">{t('chan.empty.settings')}</text>
          </a>
        {:else}
          <text class="m" x={box.x + 54} y={y0 + 94.5}>{cut(t('chan.empty.ask'), f.fields - box.x - 62)}</text>
        {/if}
        {#each p.fields as [name, like], q (name)}
          <text class="m" x={f.fields} y={y0 + 19 + q * 51}>{t(name)}</text>
          <rect class="free" x={f.fields} y={y0 + 25 + q * 51} width={f.fieldWidth} height="24" rx="6" />
          <text class="m" x={f.fields + 9} y={y0 + 41.5 + q * 51}>{cut(like, f.fieldWidth - 16)}<title>{like}</title></text>
        {/each}
        {@const s = f.seen}
        {@const top = box.y + box.h / 2 - 49}
        {#if p.id === 'webhook'}
          <rect class="paper" x={s.x} y={top} width={s.w} height="98" rx="9" />
          <path class="bar" d={`M${s.x + 2.5} ${top + 8}v82`} />
        {:else}
          <path class="paper" d={`M${s.x} ${top}h${s.w - 16}l16 16v82h${-s.w}z`} />
          <path class="paper" d={`M${s.x + s.w - 16} ${top}v16h16`} />
        {/if}
        {#if p.sample}
          {@const a = p.sample}
          {@const what = tk(`alerts.kind.${a.kind}`, {}, a.kind)}
          {@const object = objectOf(a.kind)}
          {@const title = t('chan.empty.title', { gravity: gravity(a.severity), name: a.items?.[0] ?? a.subject ?? what })}
          {@const happens = a.kind === 'rule_crossed' && a.subject ? t('chan.empty.rule', { name: a.subject }) : `${what}.`}
          {@const look = t(`chan.empty.look.${object ? LOOK[object] : 'alert'}`)}
          <text class="m" x={s.x + 15} y={top + 21}>{cut(t('chan.empty.to', { to: p.to }), s.w - 36)}</text>
          <text class="b" x={s.x + 15} y={top + 43}>{cut(title, s.w - 26, 600)}<title>{title}</title></text>
          <text class="t" x={s.x + 15} y={top + 64}>{cut(happens, s.w - 26)}<title>{happens}</title></text>
          <text class="t" x={s.x + 15} y={top + 82}>{cut(look, s.w - 26)}<title>{look}</title></text>
        {:else}
          <text class="m" x={s.x + 15} y={top + 53}>{cut(t('chan.empty.quiet'), s.w - 26)}</text>
        {/if}
      {/each}
    </svg>
  {/if}
</div>
{@render children()}
<p class="key">
  <span><i class="k-flow"></i>{t('chan.draw.key.alerts')}</span>
  <span><i class="k-stop"></i>{t('chan.empty.key.stop')}</span>
  <span><i class="k-free"></i>{t('chan.empty.key.free')}</span>
</p>

<style>
  .scroll {
    position: relative;
    flex: 1 0 auto;
    overflow-y: hidden;
    overflow-x: auto;
    min-width: 0;
  }
  svg {
    position: absolute;
    display: block;
    font-size: var(--t2);
  }
  text {
    fill: var(--text);
  }
  .m {
    fill: var(--muted);
  }
  .b,
  .go {
    font-weight: 600;
  }
  .big {
    font-size: var(--t3);
  }
  .fig {
    font-size: var(--t4);
  }
  .go {
    fill: var(--accent);
  }
  .paper,
  .free {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .free {
    stroke-dasharray: 5 4;
  }
  .open {
    fill: var(--accent-soft);
    stroke: var(--accent);
  }
  .sign {
    fill: var(--rack-n);
  }
  .ring {
    fill: none;
    stroke: var(--rack-n);
    stroke-width: 2;
  }
  .when {
    fill: none;
    stroke: var(--text);
    stroke-width: 1.3;
    stroke-linejoin: round;
  }
  .bar {
    stroke: var(--accent);
    stroke-width: 5;
    stroke-linecap: round;
  }
  .stop {
    stroke: var(--warn);
    stroke-width: 3;
    stroke-linecap: round;
  }
  .key {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    margin: 0;
    padding: var(--s2) var(--s3);
    border-top: 1px solid var(--border);
    color: var(--muted);
    font-size: var(--t2);
  }
  .key span {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .key i {
    width: 24px;
    height: 11px;
    border-radius: var(--r1);
  }
  .k-flow {
    background: linear-gradient(90deg, color-mix(in srgb, var(--accent) 20%, transparent), color-mix(in srgb, var(--accent) 65%, transparent));
  }
  .key .k-stop {
    width: 3px;
    height: 14px;
    background: var(--warn);
  }
  .k-free {
    border: 1px dashed var(--border-strong);
  }
</style>
