<script lang="ts">
  // The alerts going on as a table, one line each, in the order of the drawing until a head is clicked. A click on a line, or on
  // its name, chooses the alert. A problem that has not lasted yet has no episode: a dash with a bubble says it.
  import Broken from '../../../components/frame/Broken.svelte';
  import { measured } from '../../../lib/boldNames';
  import Glyph from '../../../components/lanes/Glyph.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { Picto } from '../../../lib/pictos';
  import { measureSaid } from '../../../lib/alertMeasure';
  import type { ChannelSetting, FollowedAlert } from '../../../lib/api';
  import { t, tn, type Key } from '../../../lib/i18n';
  import { enc, href } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { sentSaid } from '../sent';
  import { order } from './rows';
  import { objectOfAlert } from '../../../lib/alertKinds';
  import { atTime, objectSaid } from './top';

  let { alerts, cluster, now, channels, chosen, onchoose, zoom }: { zoom?: { key: string; name: string }; alerts: FollowedAlert[]; cluster: string; now: number; channels: ChannelSetting[]; chosen?: string; onchoose: (a: FollowedAlert) => void } = $props();

  const words = { t, tn };
  const ICONS: Record<string, Picto> = { topic: 'cylinder', group: 'people', broker: 'broker', connector: 'plug', machine: 'host', rack: 'rack', cluster: 'cluster' };
  type Sort = 'object' | 'measure' | 'severity' | 'count' | 'since' | 'taken' | 'follows' | 'channels';
  interface Line {
    a: FollowedAlert;
    name: string;
    measure: string;
    taken: string;
    follows: string;
    sent: ReturnType<typeof sentSaid>;
  }

  // None chosen: the order of the drawing.
  let sort = $state<Sort | ''>('');
  let down = $state(false);
  const RANK: Record<string, number> = { severe: 2, warn: 1, info: 0 };
  const lines = $derived(
    order(alerts).map((a): Line => {
      const said = measureSaid(a, tn(`anow.objects.${objectOfAlert(a)?.kind ?? 'cluster'}` as Parameters<typeof tn>[0], a.total), now, words);
      return {
        a,
        name: objectSaid(a, words),
        measure: said.measured ? said.text : t('anow.unmeasured'),
        taken: a.silenced ? (a.silence ? `${t('al.card.silenced')}, ${atTime(a.silence.until, now)}` : t('al.card.silenced')) : (a.episode?.taken?.by ?? t('al.tab.never')),
        follows: a.follows ? t(`anow.det.link.${a.follows.how}` as Key) : '–',
        sent: sentSaid(a, channels, now, words),
      };
    }),
  );
  const KEY: Record<Sort, (l: Line) => string | number> = {
    object: (l) => l.name,
    measure: (l) => l.measure,
    severity: (l) => RANK[l.a.severity] ?? 0,
    count: (l) => l.a.total,
    since: (l) => l.a.since,
    taken: (l) => l.a.episode?.taken?.by ?? '',
    follows: (l) => l.follows,
    channels: (l) => l.sent.text,
  };
  const rows = $derived.by(() => {
    if (!sort) return lines;
    const of = KEY[sort];
    return [...lines].sort((x, y) => {
      const [p, q] = [of(x), of(y)];
      const c = typeof p === 'number' && typeof q === 'number' ? p - q : String(p).localeCompare(String(q));
      return down ? -c : c;
    });
  });

  const column = (id: Sort, label: Key, text: (l: Line) => string | number, more: Partial<Column<Line>> = {}): Column<Line> => ({ id, label: t(label), sort: id, sortTestid: `alerts-sort-${id}`, text, ...more });
  const columns = $derived<Column<Line>[]>([
    column('object', 'anow.col.object', (l) => l.name),
    column('measure', 'anow.col.measure', (l) => l.measure, { cell: measureCell }),
    column('severity', 'anow.col.severity', (l) => t(`events.severity.${l.a.severity}` as Key), { cell: severityCell }),
    column('count', 'anow.col.count', (l) => l.a.total, { num: true, fold: 'panel' }),
    column('since', 'anow.col.opened', (l) => atTime(l.a.since, now)),
    column('taken', 'anow.col.taken', (l) => l.taken, { cell: takenCell }),
    column('follows', 'anow.col.follows', (l) => l.follows, { fold: 'wide' }),
    column('channels', 'anow.col.sent', (l) => l.sent.text, { cell: sentCell, fold: true }),
  ]);

  // Written apart: the check of the identifiers reads this form.
  const row = { testid: 'alerts-row' };
  // Ctrl, Meta, Shift and the middle button keep the real link.
  const plain = (ev: MouseEvent) => !(ev.ctrlKey || ev.metaKey || ev.shiftKey || ev.button !== 0);
</script>

{#snippet name(l: Line)}
  <svg width="14" height="14" aria-hidden="true"><DrawPicto name={ICONS[objectOfAlert(l.a)?.kind ?? 'cluster'] ?? 'bell'} x={0} y={0} size={14} /></svg>
  {#if l.a.episode}
    <a class="name" href={href(`/c/${enc(cluster)}/alerts`, { as: 'table', a: l.a.episode.id })} onclick={(ev) => plain(ev) && (ev.preventDefault(), onchoose(l.a))} data-testid="alerts-row-open"><Broken text={l.name} /></a>
  {:else}
    <span class="name"><Broken text={l.name} /></span> <span class="muted" use:tip={t('al.vt.young')} data-testid="alerts-row-young">–</span>
  {/if}
{/snippet}
{#snippet takenCell(l: Line)}
  <span data-testid="alerts-row-taken">{l.taken}</span>
{/snippet}
{#snippet sentCell(l: Line)}
  <span class:fail={l.sent.tone === 'fail'} data-testid="alerts-row-channels">{l.sent.text}</span>
{/snippet}

{#snippet measureCell(l: Line)}
  <span class="measure">{measured(l.measure)}</span>
{/snippet}
{#snippet severityCell(l: Line)}
  <svg width="12" height="12" aria-hidden="true" style="margin-right: var(--s1)"><Glyph tone={l.a.severity === 'severe' ? 'bad' : 'warn'} x={6} y={6} r={4.5} /></svg>
  {t(`events.severity.${l.a.severity}` as Key)}
{/snippet}

<DataTable
  {columns}
  {rows}
  cle={(l) => l.a.id}
  {name}
  {sort}
  {down}
  onsort={(k, d) => ([sort, down] = [k as Sort, d])}
  testid="alerts-table"
  rowAttrs={(l) => ({ 'data-testid': row.testid, 'data-id': l.a.id, 'data-status': l.a.episode?.status ?? 'young' })}
  choisi={chosen}
  {zoom}
  onchoisi={(k) => onchoose(lines.find((l) => l.a.id === k)!.a)}
/>

<style>
  /* On one line where there is room; the name keeps the rest. */
  .measure {
    display: inline-block;
    min-width: 12em;
    max-width: 26em;
    white-space: normal;
  }
  @media (min-width: 1300px) {
    .measure {
      width: max-content;
    }
  }
  .name {
    color: inherit;
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .fail {
    color: var(--bad-ink);
    font-weight: 600;
  }
</style>
