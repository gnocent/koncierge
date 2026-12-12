<script lang="ts">
  // The portfolios of the teams compared (EQ-1): one row for each team, with its channel, its first names, three bars (topics, groups,
  // principals) against the biggest portfolio and the rate it writes with its part of the cluster. A bar tells its count in figures, a team with
  // no channel and what no team owns say it in words: colour is never alone. The name of the team opens its sheet (`onpick`); the counts
  // are links to the lists of the team; the channels and the state of the principals (the Liste of the v33) close the row.
  import type { Portfolios } from '../../lib/teamPortfolios';
  import type { SecurityState } from '../../lib/api/security';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let {
    portfolios,
    picked = null,
    onpick,
    base,
    keep,
    principalsState = 'ok',
  }: {
    portfolios: Portfolios;
    picked?: string | null;
    onpick: (name: string) => void;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** How the ACLs were read: anything but `ok` is said once above the grid. */
    principalsState?: SecurityState;
  } = $props();
  const listOf = (name: string, tab: 'topics' | 'groups') => keep(`${base}/org`, { tab, team: name || '-' });
  const secured = (name: string) => keep(`${base}/security`, { tab: 'users', team: name || '-' });
  const pct = (share: number | null) => (share === null ? '' : `${Math.round(share * 100)} %`);
</script>

{#if principalsState !== 'ok'}
  <p class="banner warn" data-testid="teams-principals-state">{t('org.teams.principalsState', { state: principalsState })}</p>
{/if}
<div data-testid="org-teams">
<div class="grid" data-testid="team-portfolios">
  <span class="rowhead" data-testid="team-counts">
    <b class="head">{t('teams.portfolios.head.team')}</b>
    <b class="head">{t('teams.portfolios.head.topics')}</b>
    <b class="head">{t('teams.portfolios.head.groups')}</b>
    <b class="head">{t('teams.portfolios.head.principals')}</b>
    <b class="head">{t('teams.portfolios.head.rate')}</b>
    <b class="head">{t('teams.portfolios.head.channels')}</b>
    <b class="head">{t('teams.portfolios.head.state')}</b>
  </span>
  {#each portfolios.rows as r (r.name)}
    <div class="row" class:on={picked === r.name} class:none={r.none} data-testid="team-portfolio" data-team={r.name}>
      <span class="team">
        <button type="button" class="open" aria-pressed={picked === r.name} onclick={() => onpick(r.name)} data-testid="team-portfolio-open">
          <b class="name" use:tip={r.none ? t('team.none') : r.name}>{r.none ? t('team.none') : r.name}</b>
        </button>
        {#if r.none}
          <span class="word warn" data-testid="team-portfolio-state">{t('teams.portfolios.toAttach')}</span>
        {/if}
        <span class="first mono" use:tip={r.first.join(', ')}>{r.first.join(', ')}{r.more > 0 ? ` + ${num(r.more)}` : ''}</span>
      </span>
      <span class="cell" data-testid="team-portfolio-topics">
        <span class="bar" class:warn={r.none}><i style:width="{r.topics > 0 ? Math.max(3, r.bars.topics * 100) : 0}%"></i></span>
        <a href={listOf(r.name, 'topics')} data-testid="team-topics-link"><b data-testid="team-topics-count">{num(r.topics)}</b> ↗</a>
      </span>
      <span class="cell" data-testid="team-portfolio-groups">
        <span class="bar" class:warn={r.none}><i style:width="{r.groups > 0 ? Math.max(3, r.bars.groups * 100) : 0}%"></i></span>
        <a href={listOf(r.name, 'groups')} data-testid="team-groups-link"><b data-testid="team-groups-count">{num(r.groups)}</b> ↗</a>
      </span>
      <span class="cell" data-testid="team-portfolio-principals">
        <span class="bar" class:warn={r.none}><i style:width="{r.principals > 0 ? Math.max(3, r.bars.principals * 100) : 0}%"></i></span>
        <a href={secured(r.name)} data-testid="team-principals-link"><b data-testid="team-principals-count">{num(r.principals)}</b> ↗</a>
      </span>
      <span class="cell" data-testid="team-portfolio-rate">
        {#if r.rate === null}
          <span class="muted">{t('teams.portfolios.noRate')}</span>
        {:else}
          <span class="bar" class:warn={r.none}><i style:width="{r.share === null ? 0 : Math.max(3, r.share * 100)}%"></i></span>
          <b data-testid="team-rate">{t('teams.portfolios.rate', { n: num(r.rate), part: pct(r.share) })}</b>
        {/if}
      </span>
      <span class="cell">
        {#if r.none}
          <span class="muted">—</span>
        {:else}
          <span class="muted" data-testid="team-channels">{#each r.channelNames as c (c)}<span class="token" data-testid="team-channel">{c === 'mail' ? t('al.ch.mail') : c === 'webhook' ? t('al.ch.webhook') : c}</span>{:else}{t('teams.portfolios.noChannels')}{/each}</span>
        {/if}
      </span>
      <span class="cell" data-testid="team-portfolio-health">
        <span>{tn('teams.portfolios.principals', r.principals)}</span>
        {#if r.withoutAcl === null}
          <span class="word">{t('teams.portfolios.aclUnreadable')}</span>
        {:else if r.withoutAcl > 0}
          <span class="word warn" data-testid="team-without-acl">{t('teams.portfolios.withoutAcl', { n: num(r.withoutAcl) })}</span>
        {/if}
        {#if r.noAlert}
          <span class="word warn" data-testid="team-no-alert">{t('teams.portfolios.noAlert')}</span>
        {/if}
        {#if r.withoutAcl === 0 && !r.noAlert}
          <span class="word">{t('teams.portfolios.upToDate')}</span>
        {/if}
      </span>
    </div>
  {/each}
</div>
</div>
<ul class="legend" data-testid="team-portfolios-legend">
  <li><span class="bar sample"><i style:width="60%"></i></span>{t('teams.portfolios.legend.bar')}</li>
  <li><span class="bar sample"><i style:width="60%"></i></span>{t('teams.portfolios.legend.team')}</li>
  <li><span class="bar sample warn"><i style:width="60%"></i></span>{t('teams.portfolios.legend.none')}</li>
</ul>

<style>
  .grid {
    display: grid;
    grid-template-columns: minmax(200px, 2fr) repeat(3, minmax(100px, 1fr)) minmax(160px, 1.4fr) minmax(120px, 1fr) minmax(160px, 1.4fr);
    gap: var(--s1) var(--s3);
    align-items: center;
    overflow-x: auto;
  }
  .head {
    font-size: var(--t1);
    color: var(--muted);
  }
  .rowhead {
    display: grid;
    grid-column: 1 / -1;
    grid-template-columns: subgrid;
    padding: 0 var(--s2);
  }
  .banner {
    margin: 0 0 var(--s2);
  }
  .open {
    padding: 0;
    border: 0;
    background: transparent;
    color: inherit;
    font-family: inherit;
    text-align: left;
    cursor: pointer;
  }
  .open:hover .name {
    text-decoration: underline;
  }
  .open:focus-visible {
    outline: 2px solid var(--accent);
  }
  .row {
    display: grid;
    grid-column: 1 / -1;
    grid-template-columns: subgrid;
    align-items: center;
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
  }
  .row:hover {
    background: var(--accent-soft);
  }
  .row.on {
    background: var(--accent-soft);
    outline: 1px solid var(--accent);
  }
  .row:focus-visible {
    outline: 2px solid var(--accent);
  }
  .team {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .name {
    overflow-wrap: anywhere;
    font-size: var(--t2);
  }
  .word {
    font-size: var(--t1);
    color: var(--muted);
  }
  .word.warn {
    color: var(--warn);
  }
  .first {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--t1);
    color: var(--muted);
  }
  .cell {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
    font-size: var(--t1);
  }
  .token {
    display: inline-block;
    margin-right: var(--s1);
    padding: 0 var(--s2);
    border: 1px solid var(--border);
    border-radius: 999px;
  }
  .bar {
    display: block;
    height: 6px;
    border-radius: var(--r1);
    background: var(--border);
  }
  .bar i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
    background: var(--accent);
  }
  .bar.warn i {
    background: var(--warn);
  }
  .bar.sample {
    display: inline-block;
    flex: none;
    width: 40px;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s3);
    margin: var(--s3) 0 0;
    padding: 0;
    list-style: none;
    color: var(--muted);
    font-size: var(--t1);
  }
  .legend li {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
</style>
