<script lang="ts">
  import { atLeast, unsent } from './read.ts';
  // The lines of the drawing as a table: one per recipient or genre; a row opens it at the right, as a click on its name in the drawing.
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import type { Line } from './read.ts';
  import { timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { pictos } from '../../lib/pictos';

  interface Props {
    lines: Line[];
    by: 'to' | 'genre';
    name: (line: Line) => string;
    /** The counts are those of a list cut short: they are at least that. */
    short: (col: 'sent' | 'waiting' | 'refused' | 'unsure' | 'held' | 'lost') => boolean;
    channel?: string;
    online: (line: Line) => void;
  }
  let { lines, by, name, short, channel, online }: Props = $props();

  const icon = (l: Line) => (l.genre ? (l.genre === 'alert' ? pictos.bell : pictos.mail) : l.channel?.kind === 'webhook' ? pictos.plug : pictos.mail);
  const n = (l: Line, col: Parameters<Props['short']>[0], v: number) => atLeast(v, short(col) || !!l.floor);
  // The last one that left; a channel says it itself.
  const last = (l: Line) => l.channel?.last || Math.max(0, ...l.items.filter((i) => i.sent > 0).map((i) => i.last));
  const count = (id: 'waiting' | 'refused' | 'unsure' | 'held' | 'lost', label: string, tone?: 'bad' | 'warn'): Column<Line> => ({ id, label, num: true, text: (l) => n(l, id, l[id]), tone: (l) => (l[id] > 0 ? tone : undefined) });
  const columns = $derived<Column<Line>[]>([
    { id: 'name', label: t(by === 'genre' ? 'mlb.col.genre' : 'mlb.col.to'), text: name },
    // Approvals and events: the server only knows those given up, so nothing is said of what left.
    { id: 'sent', label: t('mlb.col.sent'), num: true, text: (l) => (unsent(l) ? '–' : n(l, 'sent', l.sent)) },
    count('waiting', t('mlb.detail.waiting'), 'bad'),
    count('refused', t('mlb.col.refused'), 'bad'),
    count('lost', t('mlb.col.lost'), 'bad'),
    { ...count('unsure', t('mlb.col.unsure'), 'warn'), fold: 'panel' },
    { ...count('held', t('mlb.col.held')), fold: true },
    { id: 'last', label: t('mlb.col.last'), num: true, fold: 'wide', text: (l) => (last(l) ? timeOfDay(last(l)) : '–') },
  ]);
</script>

{#snippet first(l: Line)}
  <span class="who">
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.25" aria-hidden="true">{@html icon(l)}</svg>
    <b>{name(l)}</b>
  </span>
{/snippet}

<DataTable {columns} rows={lines} cle={(l) => l.key} name={first} sort="" down onsort={() => {}} testid="mails-table" choisi={channel} onchoisi={(k) => { const l = lines.find((x) => x.key === k); if (l) online(l); }} rowAttrs={(l) => ({ 'data-testid': 'sent-row', 'data-channel': l.key })} />

<style>
  .who { display: inline-flex; align-items: center; gap: var(--s2); overflow-wrap: anywhere; }
</style>
