<script lang="ts">
  // The verdict of the crossing of a group and a topic, at the top of its partitions: the partition that the group does not move on
  // (or that holds the lag), with the date from which it has stood still and what the others say, or the plain statement that no
  // partition is in cause, with what was checked and set aside. Read from what the collection holds, live only; a correlation, not a
  // cause. Each hypothesis that was set aside says what it was set aside on.
  import Icon from './Icon.svelte';
  import type { CrossingTeam, CrossingVerdict, Position } from '../lib/api';
  import CrossingTrail from './CrossingTrail.svelte';
  import { dateTime, num } from '../lib/format';
  import { t, type Key } from '../lib/i18n';

  let {
    verdict,
    positions,
    onview,
    onskip,
    team,
    subjects = [],
    base = '',
    topic = '',
  }: {
    verdict: CrossingVerdict;
    positions: Position[];
    /** For the trail: the team of the group, the subjects tied to the topic, and where the topic is. */
    team?: CrossingTeam;
    subjects?: string[];
    base?: string;
    topic?: string;
    onview: (view: 'members' | 'flow') => void;
    /** Opens the jump on the partition designated: absent where the actions are not offered. */
    onskip?: (partition: number) => void;
  } = $props();

  const designated = $derived(verdict.partition === undefined ? undefined : positions.find((p) => p.partition === verdict.partition));
  const vars = $derived({
    p: String(verdict.partition ?? ''),
    since: verdict.since ? dateTime(verdict.since) : '',
    lag: num(verdict.lag ?? 0),
    n: String(verdict.others?.partitions ?? 0),
    min: num(verdict.others?.min ?? 0),
    max: num(verdict.others?.max ?? 0),
    member: designated?.member ?? '',
  });
  const title = $derived(t(`crossing.verdict.title.${verdict.kind}` as Key, vars));
  const ruled = (r: CrossingVerdict['ruled_out'][number]): string => {
    const v = { n: String(r.partitions ?? 0), min: num(r.min ?? 0), max: num(r.max ?? 0), ratio: r.ratio === undefined ? '' : (Math.round(r.ratio * 10) / 10).toLocaleString(), window: String(Math.round((r.window_ms ?? 0) / 60_000)) };
    return t(`crossing.verdict.ruled.${r.code}${r.code === 'hot' && r.ratio !== undefined ? '.ratio' : ''}` as Key, v);
  };
</script>

<section class="panel zone verdict {verdict.kind}" aria-label={t('crossing.verdict.label')} data-testid="crossing-verdict" data-kind={verdict.kind} data-partition={verdict.partition ?? ''}>
  <header>
    <Icon name={verdict.kind === 'none' ? 'check' : verdict.kind === 'unknown' ? 'info' : 'losses'} size={16} />
    <h2 data-testid="crossing-verdict-title">{title}</h2>
  </header>
  {#if verdict.kind === 'blocked'}
    <p data-testid="crossing-verdict-text">
      {verdict.no_commit ? t('crossing.verdict.blocked.nocommit', vars) : t('crossing.verdict.blocked.text', vars)}
      {#if verdict.others}{t('crossing.verdict.others', vars)}{/if}
      {#if vars.member}{t('crossing.verdict.member', vars)}{/if}
    </p>
  {:else if verdict.kind === 'hot'}
    <p data-testid="crossing-verdict-text">{t('crossing.verdict.hot.text', vars)} {#if verdict.others}{t('crossing.verdict.others', vars)}{/if}</p>
  {:else if verdict.kind === 'unknown'}
    <p data-testid="crossing-verdict-text">{t(`crossing.verdict.unknown.${verdict.reason ?? 'no_activity'}` as Key, vars)}</p>
    {#if verdict.partition !== undefined}<p class="muted small" data-testid="crossing-verdict-still">{t('crossing.verdict.unknown.still', vars)}</p>{/if}
  {:else}
    <p data-testid="crossing-verdict-text">{t('crossing.verdict.none.text')}</p>
  {/if}
  {#if verdict.blocked > 1}<p class="muted small" data-testid="crossing-verdict-more">{t('crossing.verdict.more', { n: String(verdict.blocked - 1) })}</p>{/if}
  {#if verdict.ruled_out.length}
    <ul class="ruled" data-testid="crossing-verdict-ruled">
      {#each verdict.ruled_out as r (r.code)}<li data-code={r.code}>{ruled(r)}</li>{/each}
    </ul>
  {/if}
  <CrossingTrail {verdict} {designated} {team} {subjects} {base} {topic} {onskip} />
  {#if verdict.kind === 'none'}
    <p class="go">
      <button type="button" class="act" onclick={() => onview('members')} data-testid="crossing-verdict-members">{t('crossing.verdict.members')}</button>
      <button type="button" class="act" onclick={() => onview('flow')} data-testid="crossing-verdict-flow">{t('crossing.verdict.flow')}</button>
    </p>
  {/if}
</section>

<style>
  .verdict {
    display: grid;
    gap: var(--s1);
    margin-bottom: var(--s3);
  }
  .verdict header {
    display: flex;
    gap: var(--s2);
    align-items: center;
  }
  .verdict h2 {
    margin: 0;
    font-size: var(--t3);
  }
  .verdict p {
    margin: 0;
  }
  .verdict.blocked,
  .verdict.hot {
    border-left: 3px solid var(--warn, #b7791f);
  }
  .verdict.none {
    border-left: 3px solid var(--ok, #2f855a);
  }
  .verdict.unknown {
    border-left: 3px solid var(--border);
  }
  .ruled {
    margin: 0;
    padding-left: var(--s4);
    color: var(--muted);
    font-size: var(--t1);
  }
  .go {
    display: flex;
    gap: var(--s2);
    flex-wrap: wrap;
  }
</style>
