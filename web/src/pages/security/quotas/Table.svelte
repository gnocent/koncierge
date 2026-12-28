<script lang="ts">
  // The quotas as rows: the rule, the five limits of Kafka and whom each applies to.
  import Broken from '../../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import type { Quota } from '../../../lib/api/security';
  import { t, type Key } from '../../../lib/i18n';
  import { limitFit } from '../../../lib/security';
  import { keyOf, quotaRows, type QuotaRow } from './model';
  import { ruleSaid, whoSaid } from './say';

  let { quotas, chosen, onchoose }: { quotas: Quota[]; chosen: string; onchoose: (key: string) => void } = $props();

  const rows = $derived(quotaRows(quotas));
  const KEYS = ['producer_byte_rate', 'consumer_byte_rate', 'request_percentage', 'connection_creation_rate', 'controller_mutation_rate'];
  const fits = $derived(Object.fromEntries(KEYS.map((k) => [k, limitFit(k, quotas.flatMap((q) => (q.values[k] === undefined ? [] : [q.values[k]])))])));
  function said(r: QuotaRow, k: string) {
    const c = r.cells[k];
    if (!c) return '';
    if (c.state === 'by_account') return t('securityQuotas.byAccount');
    if (c.state === 'masked') return t('securityQuotas.masked', { value: fits[k](c.value) });
    return c.state === 'fallback' ? `(${fits[k](c.value)})` : fits[k](c.value);
  }
  function scope(r: QuotaRow) {
    const a = r.quota.applies;
    if (!a) return '';
    if (a.nobody) return t('securityQuotas.scope.nobody');
    if (!a.except.length) return t('securityQuotas.scope.all');
    // One name, the others counted: the bubble names them.
    const name = whoSaid(a.except[0]);
    const more = a.except.length - 1 + a.except_more;
    return t('securityQuotas.scope.except', { names: more > 0 ? `${name} +${more}` : name });
  }
  function all(r: QuotaRow) {
    const a = r.quota.applies;
    if (!a || a.nobody || a.except.length + a.except_more < 2) return undefined;
    const names = a.except.map(whoSaid).join(', ');
    return t('securityQuotas.scope.except', { names: a.except_more > 0 ? `${names} +${a.except_more}` : names });
  }
  const columns = $derived<Column<QuotaRow>[]>([
    { id: 'who', label: t('securityQuotas.head.who'), text: (r) => whoSaid(r.entity) },
    { id: 'rule', label: t('securityQuotas.col.rule'), text: (r) => ruleSaid(r.level) },
    ...KEYS.filter((k) => rows.some((r) => k in r.cells)).map((k): Column<QuotaRow> => ({ id: k, label: t(`securityQuotas.head.${k}` as Key), text: (r) => said(r, k), num: true, tone: (r) => (r.cells[k]?.state === 'masked' ? 'warn' : undefined) })),
    { id: 'scope', label: t('securityQuotas.col.scope'), text: scope, cell: scopeCell, hint: all },
  ]);
</script>

{#snippet scopeCell(r: QuotaRow)}<span class="scope"><Broken text={scope(r)} /></span>{/snippet}
{#snippet name(r: QuotaRow)}<span><Broken text={whoSaid(r.entity)} /></span>{/snippet}

<DataTable
  {columns}
  {rows}
  cle={(r: QuotaRow) => keyOf(r.entity)}
  {name}
  sort=""
  down={false}
  onsort={() => {}}
  testid="security-quota-table"
  rowAttrs={(r: QuotaRow) => ({ 'data-testid': 'quota-row', 'data-entity': r.entity.map((e) => `${e.type}=${e.name}`).join('+') })}
  choisi={chosen}
  onchoisi={onchoose}
/>

<style>
  /* A narrow screen folds whom a rule applies to on two lines rather than cut it at the edge of the table. */
  @media (max-width: 1366px) {
    .scope {
      display: inline-block;
      width: 23ch;
      white-space: normal;
    }
  }
</style>
