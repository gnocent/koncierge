<script lang="ts">
  // The quotas of a cluster: what they come to in a line, then the rules in the order Kafka reads them, each limit on a scale of its
  // own. What masks a limit and what applies instead are the server's words; the table takes the place of the drawing.
  import type { Snippet } from 'svelte';
  import Card from '../../../components/frame/Card.svelte';
  import ChoiceLine from '../../../components/frame/ChoiceLine.svelte';
  import Empty from '../../../components/frame/Empty.svelte';
  import Indicators, { type Indicateur, type Verdict as Said } from '../../../components/frame/Indicators.svelte';
  import DrawBox from '../../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Sign from '../../../components/group/draw/Sign.svelte';
  import type { QuotaPage } from '../../../lib/api/security';
  import { fitMiddle } from '../../../lib/fitText';
  import { byteUnit, num } from '../../../lib/format';
  import { TINTS, tint, type Tint } from '../../../lib/groupDraw';
  import { t, tn, type Key, type PluralKey } from '../../../lib/i18n';
  import { limitFit, limitText } from '../../../lib/security';
  import { tip } from '../../../lib/tip';
  import { columnsOf, foldRungs, keyOf, quotaFigures, quotaRows, quotaRungs, quotaScale, quotaVerdict, type Cell, type Figure, type QuotaRow } from './model';
  import { quotasSentence, ruleSaid, whoSaid, whySaid } from './say';

  let {
    page,
    mute = false,
    narrowed = false,
    chosen,
    onchoose,
    filters,
    table,
    onview,
    onpose,
  }: {
    /** The quotas the filters keep; the summary counts them all. */
    page: QuotaPage;
    mute?: boolean;
    /** The rows are those of the object of the title: the figures, still of the cluster, say so. */
    narrowed?: boolean;
    chosen: string;
    onchoose: (key: string) => void;
    filters: Snippet;
    /** The table, in place of the drawing. */
    table?: Snippet;
    onview: (id: string) => void;
    /** Absent for who may not write. */
    onpose?: () => void;
  } = $props();

  // More rows than this are not all named.
  const MOST = 24;
  const rows = $derived(quotaRows(page.items));
  const columns = $derived(columnsOf(rows));
  const rungs = $derived(foldRungs(quotaRungs(rows), MOST, chosen));
  const verdict = $derived(quotaVerdict(page, mute));
  const why = $derived(verdict.code === 'masked' ? t('securityQuotas.verdict.maskedSub') : '');
  const said = $derived<Said>({ niveau: verdict.level, nom: quotasSentence(verdict), ...(narrowed ? { texte: t('again.cluster'), bulle: why || undefined } : { texte: why }) });
  const atDefault = $derived(page.summary?.at_default);

  function figure(f: Figure): Indicateur {
    const testid = `security-quota-fig-${f.id}`;
    if (f.id === 'quotas') return { id: f.id, valeur: tn('securityQuotas.fig.quotas' as PluralKey, f.n, { n: num(f.n) }), libelle: tn('securityQuotas.fig.limits' as PluralKey, f.limits, { n: num(f.limits) }), bulle: t('securityQuotas.fig.usage'), testid: 'security-ind-quotas' };
    if (f.id === 'own') return { id: f.id, valeur: tn('securityQuotas.fig.accounts' as PluralKey, f.n, { n: num(f.n) }), libelle: t('securityQuotas.fig.own'), testid };
    if (f.id === 'at_default') {
      if (f.n === undefined) return { id: f.id, valeur: t('securityQuotas.fig.unread'), libelle: t('securityQuotas.fig.atDefault'), niveau: 'mute', testid };
      if (!f.limited) return { id: f.id, valeur: t('securityQuotas.fig.noLimited'), libelle: t('securityQuotas.fig.noDefault'), testid };
      return { id: f.id, valeur: tn('securityQuotas.fig.accounts' as PluralKey, f.n, { n: num(f.n) }), libelle: t('securityQuotas.fig.atDefault'), bulle: f.names?.join(', '), testid };
    }
    return { id: f.id, valeur: limitText(f.key, f.value), libelle: t('securityQuotas.fig.lowest'), bulle: whoSaid(f.entity), testid };
  }

  const scales = $derived(Object.fromEntries(columns.map((k) => [k, quotaScale(k, rows)])));
  const fits = $derived(Object.fromEntries(columns.map((k) => [k, limitFit(k, rows.flatMap((r) => { const c = r.cells[k]; return c && c.state !== 'by_account' ? [c.value] : []; }))])));
  const TINT: Record<string, Tint> = { producer_byte_rate: 'produced', consumer_byte_rate: 'read' };
  const BYTES = ['producer_byte_rate', 'consumer_byte_rate'];
  const PITCH = 30;
  const HEAD = 26;
  const lines = (r: (typeof rungs)[number]) => r.rows.length + (r.more ? 1 : 0) + (r.level === 'user_default' && atDefault?.count ? 0.5 : 0);
  const height = $derived(52 + rungs.reduce((s, r) => s + HEAD + lines(r) * PITCH, 0));
  const top = (i: number) => 44 + rungs.slice(0, i).reduce((s, r) => s + HEAD + lines(r) * PITCH, 0);

  // The head of the column says the unit: it is left out where the words would reach the next column.
  function written(key: string, c: { state: string; value: number }, col: number) {
    const full = fits[key](c.value);
    const short = full.replace(` ${byteUnit(2)}/s`, '');
    if (col < 130) return short;
    return c.state === 'masked' ? t('securityQuotas.masked', { value: short }) : full;
  }
  function tipOf(row: QuotaRow, key: string, c: Cell): string {
    if (c.state === 'by_account') return t('securityQuotas.byAccount');
    return `${whoSaid(row.entity)}\n${limitText(key, c.value)}\n${whySaid(c)}`;
  }
  const pick = (e: KeyboardEvent, k: string) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    onchoose(k);
  };
  const legend = [
    { signe: own, texte: t('securityQuotas.sign.own') },
    { signe: fallback, texte: t('securityQuotas.sign.fallback') },
    { signe: masked, texte: t('securityQuotas.sign.masked') },
  ];
</script>

{#snippet own()}<Sign kind="chip" tint="produced" />{/snippet}
{#snippet fallback()}<Sign kind="chip" tint="plain" dashed />{/snippet}
{#snippet masked()}<Sign kind="stripe-warn" />{/snippet}

{#snippet drawing(w: number)}
  {@const who = w < 700 ? Math.max(130, w * 0.34) : Math.min(380, w * 0.25)}
  {@const col = (w - who - 16) / Math.max(1, columns.length)}
  {@const bar = Math.max(20, col - 92)}
  <text class="m" x="14" y="18">{t(who < 260 ? 'securityQuotas.head.whoShort' : 'securityQuotas.head.who')}</text>
  {#each columns as k, j (k)}
    <text class="m" x={who + j * col} y="18">{t(`securityQuotas.head.${k}` as Key)}{BYTES.includes(k) ? `, ${byteUnit(2)}/s` : k === 'request_percentage' ? ', %' : ''}</text>
    {#each scales[k].ticks.filter((v) => scales[k].at(v) <= 1) as v (v)}
      {@const x = who + j * col + scales[k].at(v) * bar}
      <path class="grid" d="M{x} 44V{height}" />
      <text class="m" {x} y="37" text-anchor="middle">{BYTES.includes(k) ? num(v / 1048576) : num(v)}</text>
    {/each}
  {/each}
  {#each rungs as r, i (r.level)}
    {@const y = top(i)}
    <path class="sep" d="M14 {y}H{w - 8}" />
    <text class="b" x="14" y={y + 19}>{r.number ? `${r.number} · ` : ''}{ruleSaid(r.level)}</text>
    {#each r.rows as row, n (keyOf(row.entity))}
      {@const k = keyOf(row.entity)}
      {@const cy = y + HEAD + n * PITCH + PITCH / 2 - 4}
      <g class="pick" role="button" tabindex="0" aria-label={whoSaid(row.entity)} aria-pressed={k === chosen} onclick={() => onchoose(k)} onkeydown={(e) => pick(e, k)} data-testid="quota-row" data-entity={row.entity.map((e) => `${e.type}=${e.name}`).join('+')}>
        <rect class="row" class:on={k === chosen} x="8" y={cy - 15} width={w - 16} height="30" rx="7" />
        <DrawPicto name={row.entity[0].type === 'user' ? 'person' : row.entity[0].type === 'ip' ? 'machine' : 'plug'} x={14} y={cy - 8} size={16} />
        <text class="b" x="36" y={cy + 4.5} use:tip={whoSaid(row.entity)}>{fitMiddle(whoSaid(row.entity), who - 46, '700 13px sans-serif')}</text>
        {#each columns as key, j (key)}
          {@const c = row.cells[key]}
          {@const x = who + j * col}
          {#if c?.state === 'by_account'}
            <text class="m" {x} y={cy + 4.5}>{t('securityQuotas.byAccount')}</text>
          {:else if c}
            {@const len = Math.max(8, scales[key].at(c.value) * bar)}
            {@const hue = c.state === 'masked' ? 'warn' : (TINT[key] ?? 'plain')}
            <g data-testid="quota-limit" data-key={key} data-value={c.value} data-state={c.state} use:tip={tipOf(row, key, c)}>
              <rect {x} y={cy - 8} width={len} height="16" rx="3" class:ghost={c.state === 'fallback'} fill={c.state === 'fallback' ? 'none' : c.state === 'masked' ? 'url(#gd-stripe-warn)' : tint(hue, 'chip')} stroke={c.state === 'fallback' ? undefined : TINTS[hue]} />
              <text class={c.state === 'masked' ? 'b warn' : c.state === 'own' ? 'b' : 'm'} x={x + len + 7} y={cy + 4.5}>{written(key, c, col)}</text>
            </g>
          {/if}
        {/each}
      </g>
    {/each}
    {#if r.more}
      <text class="m" x="36" y={y + HEAD + r.rows.length * PITCH + PITCH / 2}>{tn('securityQuotas.more' as PluralKey, r.more, { n: num(r.more) })}</text>
    {/if}
    {#if r.level === 'user_default' && atDefault?.count}
      {@const yy = y + HEAD + (r.rows.length + (r.more ? 1 : 0)) * PITCH - 4}
      <g use:tip={atDefault.names.join(', ')} data-testid="quota-at-default">
        {#each atDefault.names.slice(0, Math.floor((who - 46) / 13)) as name, n (name)}
          <rect class="square" x={36 + n * 13} y={yy} width="10" height="10" rx="2"><title>{name}</title></rect>
        {/each}
      </g>
    {/if}
  {/each}
{/snippet}

<div class="figures"><Indicators testid="security-settings" verdict={said} items={quotaFigures(page).map(figure)} /></div>
<ChoiceLine
  name="security-quotas"
  question={t('securityQuotas.question')}
  axes={[]}
  axe=""
  onaxe={() => {}}
  vues={[
    { forme: 'drawing', id: 'draw', testid: 'security-view-quotas' },
    { forme: 'table', id: 'table', testid: 'security-view-table' },
  ]}
  vue={table ? 'table' : 'draw'}
  onvue={onview}
/>
<Card testid="security-quotas" plein legende={table || !rows.length ? undefined : legend} filtre={verdict.code === 'none' ? undefined : filters}>
  {#if page.total > page.items.length}<p class="note" data-testid="security-quotas-truncated">{t('securityQuotas.truncated', { shown: num(page.items.length), total: num(page.total) })}</p>{/if}
  <DrawDefs />
  {#if verdict.code === 'none'}
    <Empty testid="security-none" picto="sheet" phrase={t('securityQuotas.verdict.none')} action={onpose ? { texte: t('securityQuotas.pose'), testid: 'quota-pose', onclick: onpose } : undefined} />
  {:else if !rows.length}
    <Empty testid="security-none" picto="sheet" phrase={t('securityQuotas.nothing')} />
  {:else if table}
    {@render table()}
  {:else}
    <DrawBox label={t('securityQuotas.label')} minH={height}>
      {#snippet children(w)}
        {@render drawing(w)}
      {/snippet}
    </DrawBox>
  {/if}
</Card>

<style>
  .pick {
    cursor: pointer;
  }
  .row {
    fill: transparent;
  }
  .row.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .grid,
  .sep {
    fill: none;
    stroke: var(--border);
  }
  .ghost {
    stroke: var(--muted);
    stroke-dasharray: 4 3;
  }
  .square {
    fill: var(--well);
    stroke: var(--border-strong);
  }
  .warn {
    fill: var(--warn-ink);
  }
  .note {
    margin: var(--s2) var(--s3) 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
