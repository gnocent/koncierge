<script lang="ts">
  // How much of what an account may reach was used over the last 24 hours, or why that is not known.
  import Info from '../../../components/Info.svelte';
  import type { SecurityAccess } from '../../../lib/api/security';
  import { num } from '../../../lib/format';
  import { t } from '../../../lib/i18n';

  let { access: a }: { access: SecurityAccess } = $props();
</script>

{#if a.touches || (a.touches_absent && a.touches_absent !== 'not_asked')}
  <div class="touch" data-testid="principal-touches" data-absent={a.touches_absent ?? ''}>
    <span class="small"><b>{t('security.touch.title')}</b> <span class="muted">{t('security.touch.period')}</span><Info text={t('security.touch.help')} /></span>
    {#if a.touches}
      {#each [{ id: 'topics', v: a.touches.topics, words: 'security.touch.topics', none: 'security.touch.noTopics' }, { id: 'groups', v: a.touches.groups, words: 'security.touch.groups', none: 'security.touch.noGroups' }] as g (g.id)}
        {@const words = g.v.covered ? t(g.words as 'security.touch.topics', { used: num(g.v.used), covered: num(g.v.covered) }) : t(g.none as 'security.touch.noTopics')}
        <div class="meter" role="meter" aria-valuemin="0" aria-valuemax={g.v.covered} aria-valuenow={g.v.used} aria-label={words} data-testid="principal-touch-{g.id}" data-used={g.v.used} data-covered={g.v.covered}>
          <i style:width="{g.v.covered ? Math.round((g.v.used / g.v.covered) * 100) : 0}%"></i>
        </div>
        <span class="muted small" data-testid="principal-touch-{g.id}-words">{words}</span>
      {/each}
    {:else}
      <span class="muted small" data-testid="principal-touches-absent">{t(`security.touch.${a.touches_absent}` as 'security.touch.no_collection')}</span>
    {/if}
  </div>
{/if}

<style>
  .touch {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin-top: var(--s2);
  }
  .meter {
    height: var(--s2);
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .meter i {
    display: block;
    height: 100%;
    background: var(--series-1);
  }
  .small {
    font-size: var(--t1);
  }
</style>
