<script lang="ts">
  // The gestures of the panel "Outside Koncierge": the button, the form it opens, and what the gesture gave back, in words.
  // The partitions of the topics shown are read in full at the click (the panel lists the first 20 topics): only what the panel
  // shows and ticks is written, never a topic hidden by the limit or that appeared since.
  import Icon from '../Icon.svelte';
  import { api, type ActionBody, type CancelOutcome, type UnthrottleOutcome } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tk, tn } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import { groupPhrase, originalTitle } from '../../lib/refusals';
  import CancelPlan from './CancelPlan.svelte';
  import UnthrottlePlan from './UnthrottlePlan.svelte';

  // `which` is the gesture of this button: cancel the reassignments ticked, or remove the throttles ticked (`chosen` counts what is ticked).
  let { cluster, off, shown, chosen, waits, which, onkeep, seed }: { cluster: string; off: Set<string>; shown: Set<string>; chosen: number; waits: boolean; which: 'cancel' | 'unthrottle'; onkeep: (held: boolean) => void; seed?: ActionBody } = $props();

  let reassigned = $state.raw<NonNullable<ActionBody['reassigned']> | null>(null);
  let removal = $state.raw<{ topics: string[]; brokers: number[] } | null>(null);
  let result = $state.raw<CancelOutcome | UnthrottleOutcome | null>(null);
  let busy = $state(false);
  let failure = $state('');
  // What the gesture leaves out when the list is cut (by the server, or to stay under the 900 KiB of a body): "n sur N".
  let cut = $state('');
  const BYTES = 900 << 10;

  // A plan that the assistant prepared (?plan=): the form opens filled with it, the person checks and confirms.
  $effect(() => {
    if (!seed) return;
    if (which === 'cancel' && seed.reassigned?.length) reassigned = seed.reassigned;
    if (which === 'unthrottle' && (seed.topics?.length || seed.brokers?.length)) removal = { topics: seed.topics ?? [], brokers: seed.brokers ?? [] };
  });

  async function open() {
    busy = true;
    failure = '';
    cut = '';
    result = null;
    try {
      const all = await api.outside(cluster, true);
      if (which === 'unthrottle') {
        const topics = all.topics.filter((x) => shown.has(`t:${x.topic}`) && !off.has(`t:${x.topic}`)).map((x) => x.topic);
        const brokers = all.brokers.filter((b) => shown.has(`b:${b.id}`) && !off.has(`b:${b.id}`)).map((b) => b.id);
        // What the form and the body carry; the totals are the real ones when the server cut its list.
        const cutTopics = all.topics_truncated ? all.throttle_topics : topics.length;
        const cutBrokers = all.brokers_truncated ? (all.brokers_total ?? brokers.length) : brokers.length;
        if (cutTopics > topics.length || cutBrokers > brokers.length) cut = t('outside.cut', { shown: `${tn('outside.topics', topics.length)} · ${tn('outside.brokers', brokers.length)}`, total: `${tn('outside.topics', cutTopics)} · ${tn('outside.brokers', cutBrokers)}` });
        removal = { topics, brokers };
        return;
      }
      const list = all.moves
        .filter((m) => shown.has(`m:${m.topic}`) && !off.has(`m:${m.topic}`))
        .map((m) => ({ topic: m.topic, parts: m.parts.map((p) => ({ partition: p.partition, to: p.to })) }))
        .filter((m) => m.parts.length);
      // A body weighs 900 KiB at most: the last partitions wait for the next gesture.
      const total = all.moves_truncated ? all.move_partitions : list.reduce((n, m) => n + m.parts.length, 0);
      let size = 0;
      const kept: typeof list = [];
      for (const m of list) {
        const w = JSON.stringify(m).length + 1;
        if (size + w <= BYTES) {
          kept.push(m);
          size += w;
          continue;
        }
        const room = m.parts.length ? Math.floor(((BYTES - size) / w) * m.parts.length) : 0;
        if (room > 0) kept.push({ ...m, parts: m.parts.slice(0, room) });
        break;
      }
      const sent = kept.reduce((n, m) => n + m.parts.length, 0);
      if (sent < total) cut = t('outside.cut', { shown: tn('outside.partitions', sent), total: tn('outside.partitions', total) });
      reassigned = kept;
    } catch (e) {
      failure = e instanceof Error ? e.message : String(e);
    } finally {
      busy = false;
    }
  }

  // The panel empties when the gesture succeeds (nothing outside any more): while a form or a result is shown, it stays.
  $effect(() => onkeep(!!(reassigned || removal || result)));
  const names = (o: CancelOutcome['refused'][number]) => o.objects.join(', ');
  // The two outcomes read alike: what was done (cancelled or removed), what was left, refused, unanswered, not sent.
  const doneN = (o: CancelOutcome | UnthrottleOutcome) => ('removed' in o ? o.removed : o.cancelled);
  const refusedN = (o: CancelOutcome | UnthrottleOutcome) => o.refused.reduce((n, r) => n + r.n, 0);
  const asked = (o: CancelOutcome | UnthrottleOutcome) => doneN(o) + o.skipped + o.unknown + o.not_sent + refusedN(o);
</script>

<div class="gline" data-testid={which === 'cancel' ? 'outside-actions' : 'outside-actions-unthrottle'}>
  <button class="act" class:danger={which === 'cancel'} data-testid={which === 'cancel' ? 'outside-cancel' : 'outside-unthrottle'} disabled={busy || waits || chosen === 0} title={waits ? t('outside.cancel.waits') : chosen === 0 ? t(`outside.${which}.none`) : ''} onclick={open}>
    {t(`outside.${which}`)}
  </button>
  {#if failure}<span class="muted small" role="alert">{failure}</span>{/if}
</div>
{#if cut && (reassigned || removal)}<p class="muted small" data-testid="outside-cut">{cut}</p>{/if}

{#if reassigned}
  <section class="panel zone" data-testid="outside-cancel-form">
    <CancelPlan {cluster} {reassigned} onclose={() => (reassigned = null)} ondone={(r) => (result = r)} />
  </section>
{/if}
{#if removal}
  <section class="panel zone" data-testid="outside-unthrottle-form">
    <UnthrottlePlan {cluster} {...removal} onclose={() => (removal = null)} ondone={(r) => (result = r)} />
  </section>
{/if}

{#if result}
  {@const o = result}
  {@const k = which === 'cancel' ? 'cancel' : 'unthrottle'}
  <div class="co {o.status === 'done' ? 'info' : 'warn'}" role="status" data-testid={`outside-${k}-result`} data-status={o.status}>
    <Icon name={o.status === 'done' ? 'info' : 'losses'} size={16} />
    <div>
      <b>
        {#if o.status === 'done'}{t(`${k}.done.done`, { n: num(doneN(o)) })}{#if o.skipped}{t(`${k}.done.skipped`, { n: num(o.skipped) })}{/if}
        {:else if o.status === 'partial'}{t(`${k}.done.partial`, { n: num(doneN(o)), total: num(asked(o)), refused: num(refusedN(o)) })}
        {:else}{t(`${k}.done.unknown`, { n: num(doneN(o)), total: num(asked(o)), unknown: num(o.unknown), notSent: num(o.not_sent) })}{/if}
      </b>
      {#if o.status === 'unknown'}<p>{t(`${k}.done.unknownWhy`)}</p>{/if}
      {#each o.refused as r (`${r.code}${r.text}`)}
        <p data-testid={`outside-${k}-refused`} data-code={r.code}>{groupPhrase(k, r.code)} {t('cancel.done.names', { names: names(r) })}</p>
        {#if r.text}<details class="orig"><summary>{originalTitle(r.code)}</summary><pre>{`${r.code}: ${r.text}`}</pre></details>{/if}
      {/each}
      {#if o.error && o.status === 'unknown'}<details class="orig"><summary>{t('refusal.original')}</summary><pre>{o.error}</pre></details>{/if}
      {#if k === 'cancel' && doneN(o) > 0}<p class="muted small">{t('cancel.done.throttles')}</p>{/if}
      <a data-go class="act sm" href={href(`/c/${cluster}/journal`)}>{t('cancel.done.journal')} ↗</a>
    </div>
  </div>
{/if}

<style>
  .orig {
    margin-top: var(--s1);
    font-size: var(--t1);
  }
  .orig pre {
    margin: var(--s1) 0 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .gline {
    margin-top: var(--s2);
    display: flex;
    gap: var(--s2);
    align-items: center;
  }
  .co {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    margin: var(--s2) 0;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--tile-border);
    font-size: var(--t1);
  }
  .co p {
    margin: var(--s1) 0;
  }
  .small {
    font-size: var(--t1);
  }
</style>
