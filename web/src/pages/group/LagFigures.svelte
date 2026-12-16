<script lang="ts">
  // The head of the Retard pane of a consumer group: the verdict, whatever its gravity, then the band of figures (members, topics, lag,
  // behind, delay, slope, retention left, last commit, read rate). A verdict that is not healthy is also above the thread, at the arrival.
  import type { Flow, GroupDetail } from '../../lib/api';
  import { behindWords, rateWords, windowHelp, type RateWindow } from '../../lib/flow';
  import { num } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { enc } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { proofText, verdictTone, verdictWord } from '../../lib/verdict';
  import { catchView } from '../../lib/catchup';
  import { coincidesView, drainView, retentionView, trendView } from '../../lib/lagtrendText';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import Deviation from '../../components/Deviation.svelte';
  import Rate from '../../components/Rate.svelte';

  type Catchup = { view: NonNullable<ReturnType<typeof catchView>>; word: string; note: string; tone: string };
  let { group, name, base, at, keep, manual, members, lag, beyondGroup, behind, catchup, drain, readOver, slope, slopeTone, coincides, retention, stopped, fromStream, node, verdictSrc, shown, ago }: {
    group: GroupDetail;
    name: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    manual: boolean;
    members: unknown[];
    lag: number;
    beyondGroup: boolean;
    behind: Parameters<typeof behindWords>[0] | null;
    catchup: Catchup | undefined;
    drain: ReturnType<typeof drainView>;
    readOver: RateWindow;
    slope: ReturnType<typeof trendView>;
    slopeTone: string;
    coincides: ReturnType<typeof coincidesView>;
    retention: ReturnType<typeof retentionView> | undefined;
    stopped: boolean;
    fromStream: boolean;
    node: NonNullable<Flow['groups']>[number] | undefined;
    verdictSrc: string | undefined;
    shown: string;
    ago: (ms: number) => string;
  } = $props();

  const verdict = $derived(group.summary.verdict);
</script>

{#if verdict}
  <div class="verdict {verdictTone(verdict.name)}" role="group" aria-label={t('verdict.label')} data-testid="group-verdict" data-verdict={verdict.name}>
    <span class="name" data-testid="group-verdict-name">{verdictWord(verdict.name)}</span>
    <div>
      <ul>
        {#each verdict.proofs as p, i (i)}
          <li data-testid="group-verdict-proof" data-code={p.code}>{proofText(p, group.at)}{#if p.code === 'hot_partition' && p.values?.member}
              {' '}<span data-testid="group-verdict-holder">{t('group.member.holder', { who: String(p.values.client_id || p.values.member), host: String(p.values.host ?? ''), rack: p.values.rack ? t('group.member.holderRack', { rack: String(p.values.rack) }) : '' })}</span>
              {' '}<a href={keep(`${base}/g/${enc(name)}`, { view: 'members', sub: 'machines' })} data-testid="group-verdict-holder-link"><CurveIcon name="machine" size={12} testid="group-verdict-holder-icon" /> {t('group.member.holderLink')} ↗</a>{/if}</li>
        {/each}
      </ul>
      {#if verdictSrc}<span class="src" data-testid="group-verdict-source" data-source={verdictSrc}>{t(`verdict.source.${verdictSrc}` as Key)}</span>{/if}
      {#if verdict.name === 'retention' && shown !== 'retention'}<a class="lnk" href={keep(`${base}/g/${enc(name)}`, { view: 'topics', sub: 'retention' })} data-testid="group-verdict-retention">{t('retention.link')}</a>{/if}
    </div>
  </div>
{/if}

<div class="panel strip">
  {#if manual}
    <div class="figure" data-testid="group-members-figure"><b>—</b><span>{t('group.members')}</span><small>{t('group.manual.none')}</small></div>
  {:else}
    <div class="figure"><b>{num(members.length)}</b><span>{t('group.members')}</span></div>
  {/if}
  <div class="figure"><b>{num(group.summary.topics?.length ?? 0)}</b><span>{t('group.topics')}</span></div>
  <div class="figure" class:warn={lag > 0 || beyondGroup} data-testid="group-lag"><b>{lag === 0 && beyondGroup ? t('gravity.beyondEnd') : num(lag)}</b>{#if at === undefined}<Deviation figure={group.summary.usual?.lag} unit="lag" head />{/if}<span>{t('group.lag')}</span></div>
  {#if behind}
    {@const word = behindWords(behind, beyondGroup)}
    <div class="figure" class:warn={word === t('gravity.beyondEnd')} data-testid="group-behind"><b>{word}</b><span>{t('group.behindLabel')}</span></div>
  {/if}
  {#if catchup}
    <div class="figure eta {catchup.tone}" data-testid="group-catchup" data-state={catchup.view.state}>
      <b>{catchup.word}{#if catchup.view.state === 'eta' && drain?.clock}{' '}<span class="dr" data-testid="group-drain" use:tip={t('lagtrend.drain.help')}>· {drain.clock}</span>{/if}</b><span>{t('group.delay')}</span>
      {#if catchup.view.base}<small class="base" data-testid="group-catchup-base" title={windowHelp(readOver)}>{catchup.view.base}</small>{/if}
      {#if catchup.view.hypothesis}
        <div class="hyp" data-testid="group-catchup-hypothesis">
          <span class="t">{catchup.view.hypothesis.tag}</span>
          <span data-testid="group-catchup-hypothesis-line">{catchup.view.hypothesis.line}</span>
          <span class="b">{catchup.view.hypothesis.base}</span>
        </div>
      {:else if catchup.note}
        <small class="base" data-testid="group-catchup-note">{catchup.note}</small>
      {/if}
    </div>
  {/if}
  {#if slope && slope.kind !== 'up_to_date'}
    <div class="figure slope {slopeTone}" data-testid="group-slope" data-trend={slope.kind} use:tip={slope.tip || undefined}>
      <b>{#if slope.arrow}<span aria-hidden="true">{slope.arrow}</span> {/if}{slope.main}</b><span>{t('lagtrend.col')}</span>
      {#if slope.sub}<small class="base" data-testid="group-slope-base">{slope.sub}</small>{/if}
      {#if coincides}<small class="base" data-testid="group-coincides" use:tip={t('lagtrend.co.help')}><strong>{coincides.tag}</strong> {coincides.text}</small>{/if}
    </div>
  {/if}
  {#if retention}
    <div class="figure slope {retention.tone}" data-testid="group-retention-left" data-tone={retention.tone || undefined}>
      <b>{retention.main}</b><span>{t('lagtrend.ret.col')}</span>
      {#if retention.sub}<small class="base">{retention.sub}</small>{/if}
      {#if retention.note}<small class="base" data-testid="group-retention-left-note">{retention.note}</small>{/if}
      {#if group.summary.retention_left && (group.summary.retention_left.ms !== undefined || group.summary.retention_left.lost)}
        <small class="base"><a href={keep(`${base}/g/${enc(name)}`, { view: 'topics', sub: 'retention' })} data-testid="group-retention-left-link">{t('lagtrend.ret.page')}</a></small>
      {/if}
    </div>
  {/if}
  <!-- A manual group always says it (unknown without the stream); a coordinated one when the server dates its last advance. -->
  {#if at === undefined && (manual || group.summary.last_advance)}
    {@const last = manual && !fromStream ? 0 : (group.summary.last_advance ?? 0)}
    <div class="figure" class:bad={stopped} data-testid="group-last-commit">
      <b>{last ? ago(last) : '—'}</b><span>{t('group.lastAdvance')}</span>{#if !last}<small>{t('group.unknownWord')}</small>{/if}
    </div>
  {/if}
  {#if node}<div class="figure" data-testid="group-read"><b>{rateWords(node.rate)}</b>{#if at === undefined}<Deviation figure={group.summary.usual?.read} unit="rate" head />{/if}<span><Rate gesture="read" text={t('group.rate')} over={readOver} /></span></div>{/if}
</div>

<style>
  .strip {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s5);
    padding: var(--s2) var(--s3);
    margin-bottom: var(--s2);
  }
  .figure small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .figure.warn b {
    color: var(--warn-ink);
  }
  /* The catch-up says its base beside the figure, and a hypothesis in a dashed frame of its own. */
  .figure.eta {
    flex: 1 1 17rem;
    max-width: 30rem;
  }
  .figure.eta small.base {
    font-size: var(--t1);
  }
  .figure.slope {
    flex: 0 1 17rem;
  }
  .figure .dr {
    font-weight: 400;
    font-size: var(--t1);
    color: var(--muted);
  }
  .figure.slope small.base {
    display: block;
    font-size: var(--t1);
  }
  .hyp {
    display: grid;
    gap: 0;
    margin-top: var(--s1);
    padding: var(--s1) var(--s2);
    border: 1px dashed var(--border-strong);
    border-radius: var(--r1);
    background: var(--layer);
    font-size: var(--t1);
  }
  .hyp .t {
    font-size: var(--t1);
    text-transform: uppercase;
    letter-spacing: 0.03em;
  }
  .hyp .b {
    font-size: var(--t1);
  }
  .figure.bad b {
    color: var(--bad-ink);
  }
  /* The verdict: one word in the colour of its gravity, what decided it beside. */
  .verdict {
    display: flex;
    gap: var(--s3);
    align-items: flex-start;
    padding: var(--s2) var(--s3);
    margin: 0 0 var(--s2);
    border-radius: var(--r2);
    border: 1px solid var(--border);
    background: var(--panel);
    box-shadow: var(--shadow);
  }
  .verdict.bad {
    border-color: color-mix(in srgb, var(--bad) 55%, transparent);
    box-shadow: var(--shadow), inset 4px 0 0 var(--bad);
  }
  .verdict.warn {
    border-color: color-mix(in srgb, var(--warn) 60%, transparent);
    box-shadow: var(--shadow), inset 4px 0 0 var(--warn);
  }
  .verdict.ok {
    box-shadow: var(--shadow), inset 4px 0 0 var(--ok);
  }
  .verdict .name {
    font-weight: 600;
    font-size: var(--t3);
    white-space: nowrap;
  }
  .verdict.bad .name {
    color: var(--bad-ink);
  }
  .verdict.warn .name {
    color: var(--warn-ink);
  }
  .verdict.ok .name {
    color: var(--ok-ink);
  }
  .verdict ul {
    margin: var(--s1) 0 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  .verdict ul:has(> li:only-child) {
    list-style: none;
    padding-left: 0;
  }
  .verdict .src {
    font-size: var(--t1);
    color: var(--muted);
  }
  .verdict .lnk {
    display: block;
    margin-top: var(--s1);
    font-size: var(--t1);
  }
</style>
