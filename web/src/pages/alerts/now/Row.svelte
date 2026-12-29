<script lang="ts">
  // One line of the alerts going on: its gravity, what it is about, what is measured, since when on the time of the drawing,
  // and who takes care of it. A packet says how many it holds, the first of them speaking for it.
  import type { ChannelSetting } from '../../../lib/api/alerts';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Bar from '../../../components/lanes/Bar.svelte';
  import Glyph from '../../../components/lanes/Glyph.svelte';
  import Loupe from '../../../components/group/draw/Loupe.svelte';
  import { tip } from '../../../lib/tip';
  import { fitLines, fitMiddle, textWidth } from '../../../lib/fitText';
  import { shortDate, shortTime } from '../../../lib/format';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { measureSaid } from '../../../lib/alertMeasure';
  import type { WriteWords } from '../../../lib/writes/said';
  import { isWriteAlert, writeAlertLine, type WriteFacts } from '../../../lib/writes/alertSaid';
  import { PICTOS } from './pictos';
  import type { Line } from './rows';
  import type { Scale } from './scale';
  import type { Columns } from './Board.svelte';
  import { objectOfAlert } from '../../../lib/alertKinds';
  import { objectSaid } from './top';
  import { whoSaid } from './who';

  let { facts, line, y, h, c, s, now, minDuration, channels, font, chosen, onpick, zoom }: { facts?: WriteFacts; line: Line; y: number; h: number; c: Columns; s: Scale; now: number; minDuration: number; channels?: ChannelSetting[] | null; font: string; chosen: boolean; onpick: (line: Line) => void; /** Chosen, and a second click shows its object alone. */ zoom?: string } = $props();

  const words = { t, tn };
  const a = $derived(line.alerts[0]);
  const about = $derived(objectOfAlert(a));
  const many = $derived(line.alerts.length);
  const severe = $derived(a.severity === 'severe');
  const tone = $derived(severe ? 'bad' : 'warn');
  // A packet is named by what its alerts are about, all together.
  const name = $derived.by(() => {
    if (many === 1) return objectSaid(a, words);
    const kind = about?.kind;
    return kind && kind !== 'cluster' && line.alerts.every((x) => objectOfAlert(x)?.kind === kind) ? tn(`anow.objects.${kind}` as Parameters<typeof tn>[0], line.alerts.reduce((n, x) => n + (objectOfAlert(x)?.n ?? 1), 0)) : tn('anow.pack', many);
  });
  const said = $derived.by(() => {
    const kind = about?.kind ?? 'cluster';
    const m = measureSaid(a, tn(`anow.objects.${kind}` as Parameters<typeof tn>[0], a.total), now, words);
    const write = many === 1 && isWriteAlert(a) ? writeAlertLine(a, facts, words as unknown as WriteWords) : null;
    return { ...m, text: many > 1 ? t(`alerts.kind.${a.kind}` as Key) : (write ?? m.text) };
  });
  const measure = $derived(said.measured ? said.text : `${said.text} · ${t('anow.unmeasured')}`);
  const x = $derived(s.x(a.since));
  const old = $derived(s.split !== undefined && a.since < s.from);
  const since = $derived(old ? shortDate(a.since) : shortTime(a.since));
  // A bar too short for its hour has it at its left.
  const beside = $derived(c.b1 - x < textWidth(since, font) + 12);
  const who = $derived(whoSaid(a, channels, minDuration, now, words));
  const nobody = $derived(!!a.episode && !a.gone && !a.silenced && !a.episode.taken && !a.expected);
  const bh = $derived(Math.min(18, h - 6));
</script>

<g class="row" class:chosen class:zoom={!!zoom} use:tip={zoom ? t('again.again', { name: zoom }) : ''} role="button" tabindex="0" aria-pressed={chosen} data-testid="alert" data-kind={a.kind} data-severity={a.severity} data-count={many} data-ids={line.alerts.map((x) => x.id).join(' ')}
  onclick={() => onpick(line)} onkeydown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), onpick(line))}>
  <rect class="hit" x={c.left - 4} y={y - h / 2 + 1} width={c.end - c.left + 8} height={h - 2} rx="7" />
  <g data-anchor="alerte">
    <Glyph {tone} x={c.left + 8} {y} />
    <DrawPicto name={PICTOS[about?.kind ?? 'cluster']} x={c.left + 18} y={y - 8} />
    <text class="name" x={c.name} y={y + 4.5}><title>{many > 1 ? line.alerts.map((l) => objectSaid(l, words)).join(', ') : name}</title>{fitMiddle(name, c.measure - c.name - 10, font)}</text>
    <text class="measure" class:severe x={c.measure} y={y + 4.5}><title>{measure}</title>{fitLines(measure, c.b0 - c.measure - 10, `600 ${font}`, 1)}</text>
  </g>
  <g data-anchor="depuis">
    <Bar {x} to={c.b1} y={y - bh / 2} h={bh} {tone} open={!a.gone} title={`${name}, ${t('anow.col.opened')} ${since}`} />
    <text class="since" x={beside ? x - 6 : x + 6} y={y + 4} text-anchor={beside ? 'end' : undefined}>{since}</text>
  </g>
  <g data-anchor="qui">
    {#if a.silenced}<DrawPicto name="bell-off" x={c.who} y={y - 8} />{:else if a.episode?.taken}<Glyph tone="person" x={c.who + 7} {y} />{:else if nobody}<Glyph tone="nobody" x={c.who + 7} {y} />{/if}
    <text class:nobody x={c.who + 20} y={y + 4.5}><title>{who}</title>{fitMiddle(who, c.end - c.who - 22, font)}</text>
  </g>
  {#if zoom}<Loupe x={c.b1} y={y - bh / 2} />{/if}
</g>

<style>
  .row {
    cursor: pointer;
    font-size: var(--t1);
  }
  .row.zoom {
    cursor: zoom-in;
  }
  .hit {
    fill: transparent;
  }
  .row:hover .hit {
    fill: color-mix(in srgb, var(--accent) 6%, transparent);
  }
  .chosen .hit,
  .row:focus-visible .hit {
    fill: color-mix(in srgb, var(--accent) 10%, transparent);
    stroke: var(--accent);
    stroke-width: 2;
  }
  text {
    fill: var(--text);
  }
  .chosen .name,
  .measure,
  .nobody {
    font-weight: 600;
  }
  .measure.severe,
  .nobody {
    fill: var(--bad);
  }
  .since {
    font-size: var(--t1);
  }
</style>
