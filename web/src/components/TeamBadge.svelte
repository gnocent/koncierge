<script lang="ts">
  // The team that owns an object, as a small label; a link to what the team owns
  // when it has an address.
  import { t } from '../lib/i18n';
  import CurveIcon from './CurveIcon.svelte';

  // `go`: the shortcut of a Résumé, with the picto of the screen it reaches and the arrow.
  let { team, href, testid, go = false }: { team: string; href?: string; testid?: string; go?: boolean } = $props();
</script>

{#if href}
  <a class="team" {href} data-testid={testid} data-team={team}>{#if go}<CurveIcon name="team" size={14} testid={`${testid}-picto`} /> {/if}{t('team.badge', { name: team })}{#if go} ↗{/if}</a>
{:else}
  <span class="team" data-testid={testid} data-team={team}>{t('team.badge', { name: team })}</span>
{/if}

<style>
  .team {
    display: inline-flex;
    margin-left: var(--s1);
    align-items: center;
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    background: var(--well);
    color: var(--text);
    font-size: var(--t1);
    font-weight: 500;
    white-space: nowrap;
  }
  a.team:hover {
    border-color: var(--accent);
    color: var(--accent);
    text-decoration: none;
  }
</style>
