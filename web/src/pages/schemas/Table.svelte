<script lang="ts">
  // The subjects as a table, a page of the server: sorted by the heads that the server sorts on.
  import Broken from '../../components/frame/Broken.svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import type { SchemaItem } from '../../lib/api/ecosystem';
  import { dateTime, timeOfDay } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import type { Axis } from './board';

  let { items, partial, axis, onaxis, chosen, onpick, empty, filtered }: {
    items: SchemaItem[];
    /** The detail of some subjects is not read yet: a column says when each was. */
    partial: boolean;
    axis: Axis;
    onaxis: (axis: Axis) => void;
    chosen: string;
    onpick: (subject: string) => void;
    empty: string;
    filtered: boolean;
  } = $props();

  const word = (type?: string) => (type ? t(`schemas.type.${type}` as Key) : '');
  /** A subject cut after each - and each ., where it may wrap. */
  const gone = (it: SchemaItem) => !!it.err || !!it.unread;

  const columns = $derived<Column<SchemaItem>[]>([
    { id: 'name', label: t('schemas.col.subject'), sort: 'name', text: (r) => r.subject },
    { id: 'type', label: t('schemas.col.type'), text: (r) => word(r.type), cell: typeCell, fold: 'panel' },
    { id: 'versions', label: t('schemas.col.version'), sort: 'versions', num: true, text: (r) => r.version ?? '', cell: versionsCell },
    { id: 'level', label: t('schemas.col.level'), text: (r) => r.level ?? '', cell: levelCell },
    { id: 'changed', label: t('sujets.col.changedHead'), sort: 'changed', text: (r) => r.changed_at ?? '', cell: changedCell },
    { id: 'topics', label: t('sreg.col.topics'), help: t('sreg.col.topics.help'), text: (r) => r.topics ?? '', cell: topicsCell, fold: true },
    ...(partial ? [{ id: 'read', label: t('sreg.col.read'), text: (r: SchemaItem) => (r.read_at ? timeOfDay(r.read_at) : ''), cell: readCell, fold: 'wide' as const }] : []),
  ]);
</script>

{#snippet name(it: SchemaItem)}
  <span class="subject" class:deleted={it.deleted} data-testid="schema-open"><CurveIcon name="schema" size={16} /><b><Broken text={it.subject} /></b></span>
{/snippet}

{#snippet typeCell(it: SchemaItem)}
  {#if it.err}<span class="muted">{t('schemas.gone')}</span>
  {:else if it.unread}<span class="muted">—</span>
  {:else}
    <span data-testid="schema-row-type" data-type={it.type}>{word(it.type)}</span>
    {#if it.deleted}<span class="muted" data-testid="schema-row-deleted">· {t('schemas.deleted')}</span>{/if}
  {/if}
{/snippet}

{#snippet versionsCell(it: SchemaItem)}
  {#if gone(it)}<span class="muted">—</span>
  {:else}<span class="tb" data-testid="schema-row-versions" data-n={it.versions ?? 0} use:tip={tn('sujets.col.versions', it.versions ?? 0)}><i style:width={`${Math.min(it.versions ?? 0, 12) * 6}px`}></i>v{it.version}</span>{/if}
{/snippet}

{#snippet levelCell(it: SchemaItem)}
  {#if gone(it)}<span class="muted">—</span>
  {:else}<span class:muted={!it.own} class:warn={it.level === 'NONE'} data-testid="schema-row-level-pill" data-own={it.own ? 'true' : 'false'} use:tip={`${it.level} (${t(it.own ? 'sujets.col.own' : 'sujets.col.inherited')})`}><span data-testid="schema-row-level">{it.level}</span></span>{/if}
{/snippet}

{#snippet changedCell(it: SchemaItem)}
  {#if gone(it)}<span class="muted">—</span>
  {:else}<span data-testid="schema-row-changed" data-known={it.changed_at ? 'true' : 'false'}>{it.changed_at ? dateTime(it.changed_at) : t('sujets.col.beforeTracking')}{#if it.unsigned}<span class="muted">{' · '}{t('sujets.col.unsigned')}</span>{/if}</span>{/if}
{/snippet}

{#snippet topicsCell(it: SchemaItem)}
  {#if it.topics !== undefined}<span class="tb" data-testid="schema-row-topics" data-n={it.topics}><i style:width={`${Math.min(it.topics, 6) * 14}px`} class:zero={it.topics === 0}></i>{it.topics}</span>{/if}
{/snippet}

{#snippet readCell(it: SchemaItem)}
  {#if it.unread}<span class="muted" data-testid="schema-row-unread">{t('sreg.unread')}</span>
  {:else}<span class="muted" data-testid="schema-row-read">{it.read_at ? timeOfDay(it.read_at) : ''}</span>{/if}
{/snippet}

{#if items.length}
  <DataTable
    testid="schemas-table"
    {columns}
    rows={items}
    cle={(r) => r.subject}
    {name}
    sort={axis}
    down={axis !== 'name'}
    onsort={(k) => onaxis(k as Axis)}
    rowClass={(r) => (r.deleted ? 'deleted' : undefined)}
    rowAttrs={(r) => ({ 'data-testid': 'schema-row', 'data-subject': r.subject, ...(r.deleted ? { 'data-deleted': 'true' } : {}) })}
    choisi={chosen}
    onchoisi={onpick}
    colonnes="schemas"
  />
{:else}
  <p class="muted none" data-testid="schemas-empty" data-state={filtered ? 'filtered' : 'registry'}>{empty}</p>
{/if}

<style>
  @media (max-width: 700px) {
    :global(td[data-col='changed']) [data-testid='schema-row-changed'] {
      display: inline-block;
      white-space: normal;
    }
  }
  .subject {
    min-width: 22ch;
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .deleted {
    text-decoration: line-through;
  }
  .none {
    padding: var(--s3);
  }
  .tb {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-variant-numeric: tabular-nums;
  }
  .tb i {
    display: inline-block;
    height: 8px;
    border-radius: 999px;
    background: var(--series-1);
    opacity: 0.75;
  }
  .tb i.zero {
    width: 2px !important;
    background: var(--muted);
  }
</style>
