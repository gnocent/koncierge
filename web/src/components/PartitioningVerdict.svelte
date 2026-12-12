<script lang="ts">
  // The verdict on the number of partitions of a topic: under partitioned, over partitioned, adapted or not judged, with the reasons and the
  // thresholds in force, and the proposal that Koncierge prepares (it prepares, the person previews and approves). Correlation, never a cause.
  import type { Splitting } from '../lib/api';
  import { bytes, num } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import Info from './Info.svelte';

  let {
    verdict,
    operator,
    onprepare,
    rate,
    lag,
  }: {
    verdict: Splitting | undefined;
    operator: boolean;
    onprepare: (kind: 'partitions' | 'copy' | 'delete', partitions: number) => void;
    /** What this topic receives now, and what its groups have yet to read (the follow-up of a switch to a copy). */
    rate?: number;
    lag?: number;
  } = $props();

  const th = $derived(verdict?.thresholds);
  const speed = (v: number) => `${bytes(v)}/s`;
  const share = (x: number) => (x < 0.001 ? t('split.shareLess') : (x * 100).toLocaleString(undefined, { maximumFractionDigits: 1 }));
  const p = $derived(verdict?.proposal);
  const needs = $derived(verdict?.verdict === 'under' || verdict?.verdict === 'over');
  const words = (k: string) => (k === 'rate' || k === 'size' || k === 'group' || k === 'members' ? (`split.term.${k}` as Key) : (`split.term.rate` as Key));
</script>

{#if verdict}
  <section class="panel verdict {verdict.verdict}" data-testid="topic-split" data-verdict={verdict.verdict} aria-label={t('split.aria')}>
    <div class="hd">
      <b data-testid="split-title">{t(`split.title.${verdict.verdict}` as Key)}{#if needs && !p}{t('split.title.noProposal')}{/if}</b>
      {#if needs}<Info text={t(`split.def.${verdict.verdict as 'under' | 'over'}` as Key)} />{/if}
    </div>

    {#if verdict.verdict === 'fine' && th}
      <p class="small" data-testid="split-fine">{t('split.fine', { partitions: tn('unit.partitions', verdict.partitions), brokers: num(verdict.brokers), rate: speed(th.under_rate), share: num(th.under_disk_share) })}</p>
    {:else if verdict.verdict === 'unknown'}
      <p class="small" data-testid="split-unknown">{t(`split.unknown.${verdict.reason ?? 'no_rate'}` as Key)}</p>
    {:else if th}
      <ul class="reasons" data-testid="split-reasons">
        {#each verdict.reasons ?? [] as r, i (i)}
          <li data-kind={r.kind}>
            {#if r.kind === 'rate'}
              {t('split.reason.rate', { p: r.partition ?? 0, value: speed(r.value), thr: speed(r.threshold) })}
            {:else if r.kind === 'size'}
              {t('split.reason.size', { p: r.partition ?? 0, value: num(Math.round(r.value * 10) / 10), thr: num(r.threshold) })}
            {:else if r.kind === 'consumers'}
              {t('split.reason.consumers', { group: r.group ?? '', members: num(r.value), partitions: num(r.threshold) })}
            {:else}
              {t('split.reason.over', { value: num(r.value), thr: num(r.threshold), rate: speed(th.over_rate) })}
            {/if}
          </li>
        {/each}
        {#if verdict.shares}
          <li data-testid="split-shares">{t('split.shares', { partitions: tn('unit.partitions', verdict.partitions), replicas: share(verdict.shares.replicas), writes: share(verdict.shares.writes) })}</li>
        {/if}
      </ul>

      {#if p}
        <p class="prop" data-testid="split-proposal" data-kind={p.kind}><b>{t(`split.proposal.${p.kind}` as Key, { from: verdict.partitions, to: p.partitions })}</b></p>
        <p class="calc muted small" data-testid="split-calc">
          {t('split.calc', { terms: p.terms.map((x) => t(words(x.kind), { n: num(x.value) })).join(' ; '), brokers: num(verdict.brokers), to: num(p.partitions) })}
        </p>
        {#each p.warnings ?? [] as w (w)}
          <p class="warn small" data-testid={`split-warn-${w}`}>
            <b>{t(`split.warn.${w}.title` as Key)}</b> : {t(`split.warn.${w}` as Key, { topics: (p.copartitioned ?? []).join(', '), to: num(p.partitions) })}
          </p>
        {/each}
        {#if p.kind === 'add'}<p class="warn small" data-testid="split-warn-keys">{t('split.warn.keys', { to: num(p.partitions) })}</p>{/if}
        {#if operator}
          {#if verdict.verdict === 'over'}
            <ol class="steps" data-testid="split-steps">
              <li>
                <b>{t('split.step1')}</b> {t('split.step1.text', { to: num(p.partitions) })}
                <button class="go" type="button" onclick={() => onprepare('copy', p.partitions)} data-testid="split-go-copy">{t('split.go.copy', { to: num(p.partitions) })}</button>
              </li>
              <li>
                <b>{t('split.step2')}</b> {t('split.step2.text')}
                {#if rate !== undefined}<span data-testid="split-follow-rate">{rate > 0 ? t('split.step2.rate', { n: num(Math.round(rate * 10) / 10) }) : t('split.step2.silent')}</span>{/if}
              </li>
              <li>
                <b>{t('split.step3')}</b>
                {#if lag !== undefined}<span data-testid="split-follow-lag">{lag > 0 ? t('split.step3.lag', { n: num(lag) }) : t('split.step3.done')}</span>{/if}
              </li>
              <li>
                <b>{t('split.step4')}</b> {t('split.step4.text')}
                <button class="sec-b" type="button" onclick={() => onprepare('delete', 0)} data-testid="split-go-delete">{t('split.go.delete')}</button>
              </li>
            </ol>
          {:else if p.kind === 'add' && p.warnings?.includes('copartitioned')}
            <!-- Co-partitioned: more partitions would break the join of its readers, so the new topic comes first. -->
            <p class="goes">
              <button class="go" type="button" onclick={() => onprepare('copy', p.partitions)} data-testid="split-go-copy">{t('split.go.new', { to: p.partitions })}</button>
              <button class="sec-b" type="button" onclick={() => onprepare('partitions', p.partitions)} data-testid="split-go-add">{t('split.go.add', { from: verdict.partitions, to: p.partitions })}</button>
            </p>
          {:else if p.kind === 'add'}
            <p class="goes">
              <button class="go" type="button" onclick={() => onprepare('partitions', p.partitions)} data-testid="split-go-add">{t('split.go.add', { from: verdict.partitions, to: p.partitions })}</button>
              <button class="sec-b" type="button" onclick={() => onprepare('copy', p.partitions)} data-testid="split-go-copy">{t('split.go.newAlt', { to: p.partitions })}</button>
            </p>
          {:else}
            <p class="goes"><button class="go" type="button" onclick={() => onprepare('copy', p.partitions)} data-testid="split-go-copy">{t('split.go.new', { to: p.partitions })}</button></p>
          {/if}
        {:else}
          <p class="muted small" data-testid="split-readonly">{t('split.readonly')}</p>
        {/if}
      {:else if verdict.no_proposal}
        <p class="small" data-testid="split-no-proposal">{t(`split.noProposal.${verdict.no_proposal}` as Key)}</p>
      {/if}
    {/if}
  </section>
{/if}

<style>
  .verdict {
    margin-bottom: var(--s3);
  }
  .verdict.under {
    border-left: 3px solid var(--warn);
  }
  .verdict.over {
    border-left: 3px solid var(--warn);
  }
  .hd {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .reasons {
    margin: var(--s1) 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  .prop {
    margin: var(--s2) 0 var(--s1);
  }
  .calc {
    margin: 0 0 var(--s1);
  }
  .warn {
    margin: var(--s1) 0;
    color: var(--warn-ink);
  }
  .steps {
    margin: var(--s2) 0 0;
    padding-left: var(--s4);
    font-size: var(--t1);
    display: grid;
    gap: var(--s1);
  }
  .goes {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: var(--s2) 0 0;
  }
  .small {
    font-size: var(--t1);
  }
</style>
