<script lang="ts">
  // The requests as a table. A sort is the page's: here the rows come in order and the heads ask for another.
  import Broken from '../frame/Broken.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import DataTable, { type Column } from '../frame/DataTable.svelte';
  import { kindPicto } from '../../pages/approvals/picto';
  import type { ApprovalRequest } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import { num } from '../../lib/format';
  import { stateCell } from '../../pages/approvals/lanes';
  import { targetOf } from '../../pages/approvals/shape';
  import { tip } from '../../lib/tip';

  let {
    rows,
    sort,
    down,
    onsort,
    href,
    word,
    change,
    held,
    heldTone,
    state,
    since,
    left,
    me,
    stale,
  }: {
    rows: ApprovalRequest[];
    sort: string;
    down: boolean;
    onsort: (cle: string, down: boolean) => void;
    href: (id: number) => string;
    word: (r: ApprovalRequest) => string;
    change: (r: ApprovalRequest) => string;
    /** What holds a request that waits, or the answer it got. */
    held: (r: ApprovalRequest) => string;
    heldTone: (r: ApprovalRequest) => string | undefined;
    state: (r: ApprovalRequest) => string;
    since: (r: ApprovalRequest) => string;
    left: (r: ApprovalRequest) => string;
    me?: string;
    stale: boolean;
  } = $props();

  const stateOf = (r: ApprovalRequest) => stateCell(r, state(r), [t('approval.bulk.done'), t('approval.bulk.refused'), t('approval.bulk.failed')], num);
  const by = (id: string) => ({ sort: id, sortTestid: `approval-sort-${id}` });
  const rowOf = (r: ApprovalRequest) => ({ testid: `approval-row-${r.id}` });
  const columns: Column<ApprovalRequest>[] = $derived([
    { id: 'target', label: t('approval.col.target'), ...by('target'), text: targetOf },
    { id: 'kind', label: t('approval.col.action'), ...by('kind'), text: (r) => word(r), cell: actionCell },
    { id: 'change', label: t('aps.col.change'), text: change, fold: true },
    { id: 'author', label: t('approval.col.author'), ...by('author'), text: (r) => (r.author === me ? `${r.author} (${t('approval.you')})` : r.author) },
    { id: 'created', label: t('approval.col.asked'), ...by('created'), text: since },
    { id: 'expires', label: t('approval.col.expires'), ...by('expires'), text: (r) => (r.state === 'pending' ? left(r) : '—') },
    { id: 'reason', label: t('approval.col.reason'), text: (r) => r.reason ?? '—', hint: (r) => r.reason, fold: 'wide' },
    { id: 'held', label: t('aps.col.held'), text: held, hint: held, tone: heldTone },
    { id: 'state', label: t('approval.col.state'), text: (r) => stateOf(r).text, hint: (r) => stateOf(r).text, tone: (r) => stateOf(r).tone },
  ]);
</script>

{#snippet actionCell(r: ApprovalRequest)}{word(r)}{#if r.destructive}{' · '}<b class="destructive">{t('approval.destructive')}</b>{/if}{/snippet}
{#snippet name(r: ApprovalRequest)}<a class="target" href={href(r.id)} use:tip={targetOf(r)} data-testid="approval-open"><CurveIcon name={kindPicto(r.kind)} size={16} /> <b><Broken text={targetOf(r)} /></b></a>{/snippet}

<DataTable {columns} {rows} cle={(r) => String(r.id)} {name} {sort} {down} {onsort} {stale} testid="approvals-list" rowAttrs={(r) => ({ 'data-testid': rowOf(r).testid, 'data-id': String(r.id), 'data-state': r.state, 'data-target': r.target, 'data-kind': r.kind })} />

<style>
  .target {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    color: inherit;
    text-decoration: none;
  }
  .destructive {
    color: var(--bad-ink);
  }
</style>
