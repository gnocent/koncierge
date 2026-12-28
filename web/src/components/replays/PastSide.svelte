<script lang="ts">
  import See from '../frame/See.svelte';
  import Ways from '../frame/Ways.svelte';
  // The column of the past replays: the last ones that lost messages, and the way to the journal.
  import type { ReplayJob } from '../../lib/api/actions';
  import { replayTarget } from '../../lib/actions';
  import { num } from '../../lib/format';
  import { count, when } from '../../lib/groupSay';
  import { t } from '../../lib/i18n';

  let { jobs, now, href, journalHref }: { jobs: ReplayJob[]; now: number; href: (id: number) => string; journalHref: string } = $props();

  const hurt = $derived(jobs.filter((j) => j.lost > 0).slice(0, 2));
</script>

<section class="side" data-testid="replays-past-side">
  {#each hurt as p (p.id)}
    <See href={href(p.id)} name={t('rps.axis.job', { id: p.id })} />
    <dl>
      <dt>{t('rps.side.started')}</dt>
      <dd>{t('rps.side.by', { time: when(p.created / 1000, now / 1000), actor: p.actor })}</dd>
      <dt>{t('rps.past.col.lost')}</dt>
      <dd class="bad">{num(p.lost)}</dd>
      <dt>{t('rps.past.copied')}</dt>
      <dd>{count(p.done_messages)}</dd>
    </dl>
    <p class="mono">{p.source} → {replayTarget(p.target, p.target_cluster)}</p>
  {/each}
  <Ways ways={[{ href: journalHref, testid: 'replay-go-journal' }]} />
</section>

<style>
  .side {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  p,
  dd {
    margin: 0;
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0;
    font-variant-numeric: tabular-nums;
  }
  dt {
    color: var(--muted);
  }
  dd {
    text-align: right;
  }
  .bad {
    color: var(--bad-ink, var(--bad));
  }
</style>
