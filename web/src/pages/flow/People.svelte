<script lang="ts">
  // The members of the chosen consumer group, each with where it runs and what it holds.
  import type { FlowNode } from '../../lib/api/flow';
  import { count, kilo, per } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { pictos } from '../../lib/pictos';
  import { tip } from '../../lib/tip';
  import { peopleOf } from './detail';

  let { members, mute }: { members: FlowNode[]; mute: boolean } = $props();

  const list = $derived(peopleOf(members));
  const speed = (v: number) => (mute ? '–' : t('flowp.top.rate', { v: v >= 1e4 ? kilo(v) : per(v) }));
  const unread = (n: number) => t(n === 1 ? 'flowp.line.unread.one' : 'flowp.line.unread.other', { n: kilo(n) });
</script>

{#if list.length}
  <div class="people" data-testid="flow-people">
    <h5>{t('flowp.of.members')}</h5>
    <ul>
      {#each list as m (m.id)}
        <li data-testid="flow-member">
          <div class="who">
            {#if m.leader}
              <span class="crown" role="img" aria-label={t('flowp.member.leader')} use:tip={t('flowp.member.leader')}><svg width="14" height="14" viewBox="0 0 24 24"><path d="M3 7l5 4 4-7 4 7 5-4-2 12H5z" fill="var(--warn)" /></svg></span>
            {:else if m.kind === 'member'}
              <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.person}</svg>
            {/if}
            <b use:tip={m.name}>{m.kind === 'unheld' ? t('flowp.member.held') : m.kind === 'rest' ? tn('flowp.table.rest', m.count, { n: count(m.count) }) : m.name}</b>
          </div>
          {#if m.kind === 'member'}<div class="muted">{[m.machine, m.rack || t('flowp.broker.noRack')].filter(Boolean).join(' · ')}</div>{/if}
          {#if m.partitions !== undefined}
            <div class="held">{t('flowp.member.partitions')}&nbsp;: {count(m.partitions)}{#if m.held}{' '}<span class="muted">{m.held}{m.more ? ` ${t('flowp.member.more', { n: count(m.more) })}` : ''}</span>{/if}</div>
          {/if}
          <div class={m.state === 'bad' || m.state === 'warn' ? m.state : 'muted'}>{[m.kind === 'unheld' ? '' : t('flowp.line.reads', { v: speed(m.rate) }), m.lag ? unread(m.lag) : ''].filter(Boolean).join(', ')}</div>
        </li>
      {/each}
    </ul>
  </div>
{/if}

<style>
  .people {
    margin-top: var(--s2);
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
  h5 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  ul {
    max-height: 300px;
    margin: 0;
    padding: 0;
    overflow-y: auto;
    list-style: none;
    font-size: var(--t1);
  }
  li {
    padding: var(--s1) 0;
    overflow-wrap: anywhere;
  }
  li + li {
    border-top: 1px solid var(--border);
  }
  .who {
    display: flex;
    align-items: center;
    gap: var(--s1);
  }
  .who svg {
    flex: none;
  }
  .muted {
    color: var(--muted);
  }
  .warn {
    color: var(--warn-ink);
  }
  .bad {
    color: var(--bad-ink);
  }
</style>
