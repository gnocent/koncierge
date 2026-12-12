<script lang="ts">
  // The SCRAM accounts as cards (v34, SE-3): the name, the mechanisms, the iterations on a gauge (amber at the minimum Kafka accepts),
  // the team, a super user told. A click picks the account; its sheet opens on the right. The secret of an account is never read.
  import type { AccountCard } from '../../lib/accountCards';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';

  let { cards, picked = null, onpick }: { cards: AccountCard[]; picked?: string | null; onpick: (principal: string) => void } = $props();

  const title = (c: AccountCard) =>
    [c.principal, c.mechanisms.map((m) => t('security.accounts.mechanism', { name: m.mechanism, n: num(m.iterations) })).join('\n'), c.superUser ? t('security.accounts.superTip') : '', c.team ?? t('security.accounts.noTeam')]
      .filter(Boolean)
      .join('\n');
  const activate = (e: KeyboardEvent, c: AccountCard) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onpick(c.principal);
    }
  };
</script>

<div class="cards" data-testid="account-cards">
  {#each cards as c (c.name)}
    <div class="card" class:warn={c.low} class:on={c.principal === picked} role="button" tabindex="0" aria-pressed={c.principal === picked} use:tip={title(c)} onclick={() => onpick(c.principal)} onkeydown={(e) => activate(e, c)} data-testid="account-card" data-user={c.name}>
      <b class="mono name" data-testid="account-card-name">{c.name}</b>
      <span class="line">
        {#each c.mechanisms as m (m.mechanism)}<span class="me" class:v2={m.short === '512'} data-testid="account-card-mechanism">{m.short}</span>{/each}
        <span class="gauge" class:warn={c.low}><i style:width="{c.gauge}%"></i></span>
        <span class="small" class:amber={c.low} data-testid="account-card-iterations">{t('security.accounts.iterations', { n: num(c.iterations) })}</span>
      </span>
      <span class="line small">
        {#if c.superUser}<span class="pill amber" data-testid="account-card-super">{t('security.accounts.super')}</span>{/if}
        {#if c.aclCount !== undefined}<span class="muted" data-testid="account-card-acls">{tn('security.accounts.acls', c.aclCount)}</span>{/if}
        <span class="team muted" data-testid="account-card-team">{c.team ?? t('security.accounts.noTeam')}</span>
      </span>
    </div>
  {/each}
</div>
<ul class="legend" data-testid="account-cards-legend">
  <li><span class="me">256</span><span class="me v2">512</span>{t('security.accounts.legend.mechanisms')}</li>
  <li><span class="gauge sample"><i style:width="40%"></i></span>{t('security.accounts.legend.iterations')}</li>
  <li>{t('security.accounts.legend.secret')}</li>
</ul>

<style>
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    gap: var(--s2);
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--panel);
    cursor: pointer;
  }
  .card:hover,
  .card.on {
    border-color: var(--accent);
  }
  .card.on {
    background: var(--accent-soft);
  }
  .card.warn {
    border-left: 3px solid var(--warn);
  }
  .card:focus-visible {
    outline: 2px solid var(--accent);
  }
  .name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--t2);
  }
  .line {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .small {
    font-size: var(--t1);
  }
  .team {
    margin-left: auto;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .me {
    padding: 0 var(--s1);
    border-radius: var(--r1);
    background: var(--accent-soft);
    font-size: var(--t1);
    font-weight: 600;
  }
  .me.v2 {
    background: var(--border);
  }
  .gauge {
    flex: 1;
    min-width: 24px;
    height: 6px;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .gauge.sample {
    flex: none;
    width: 40px;
  }
  .gauge i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .gauge.warn i {
    background: var(--warn);
  }
  .amber {
    color: var(--warn-ink);
  }
  .pill.amber {
    padding: 0 var(--s2);
    border-radius: var(--r1);
    background: var(--warn);
    color: var(--surface);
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
