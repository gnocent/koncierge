<script lang="ts">
  // The page « Courriers »: what was sent, or the draft in hand, by ?tab=.
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import Board from './mails/Board.svelte';
  import Draft from './mails/Draft.svelte';
  import { readAddress } from './mails/address';
  import { t } from '../lib/i18n';
  import { href, router } from '../lib/router.svelte';

  const q = $derived(router.query);
  const tab = $derived(readAddress(q).tab);

  /** The panes of line 2, as links: the address keeps what it holds but the sent mail (?id=), the link parameters (as afterLink: a
   *  pane pushed with them would bring the link back, and a second draft, by the Back button) and says the pane by ?tab=. */
  const LINK = ['tpl', 'cluster', 'object', 'episode', 'team', 'at'];
  const paneHref = (v: 'draft' | 'sent') => {
    const p: Record<string, string> = {};
    q.forEach((val, k) => { if (!['tab', 'id', 'ch', 'by', 'as', 'span'].includes(k) && !LINK.includes(k)) p[k] = val; });
    p.tab = v;
    return href('/courriers', p);
  };
</script>

{#snippet titre()}<h1><CurveIcon name="mail" size={22} testid="compose-picto" />{t('compose.page.title')}</h1>{/snippet}
{#snippet volets()}
  <PanelTabs
    items={[
      { id: 'draft', titre: t('compose.tab.draft'), href: paneHref('draft'), testid: 'compose-tab-draft' },
      { id: 'sent', titre: t('compose.tab.sent'), href: paneHref('sent'), testid: 'compose-tab-sent' },
    ]}
    courant={tab}
  />
{/snippet}
{#if tab === 'sent'}
  <Board {titre} {volets} />
{:else}
  <Draft {titre} {volets} />
{/if}

<style>
  h1 {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
</style>
