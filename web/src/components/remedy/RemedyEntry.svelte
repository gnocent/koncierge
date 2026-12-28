<script lang="ts">
  // One entry of "what to do": its sentence, then a button for each object whose gesture Koncierge prepares (five at most, "N others"
  // for the rest), a shortcut to the screen that shows it, or "outside Koncierge" when it is done elsewhere.
  import type { RemedyEntry } from '../../lib/api';
  import { t, tn } from '../../lib/i18n';
  import { type RemedyIssue, gestureHref, gestureList, gestureText, linkHref, linkPicto, pagePicto, reasonText, remedyText, remedyVars } from '../../lib/remedy';
  import { href } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { tip } from '../../lib/tip';
  import CurveIcon from '../CurveIcon.svelte';

  let {
    entry,
    issue,
    cluster,
    base,
    canAct,
    actReason,
  }: {
    entry: RemedyEntry;
    issue: RemedyIssue;
    cluster: string;
    base: string;
    canAct: boolean;
    actReason?: string;
  } = $props();

  const gestures = $derived(gestureList(entry));
  // The page of the rights opens for a super administrator only, and a link that prepares a gesture (`gesture=`) is for who may act: the
  // sentence of the remedy stays for all, its link does not.
  const to = $derived(entry.link && !entry.outside && (entry.link !== 'rights' || session.info?.super) && (canAct || !entry.link.includes('gesture=')) ? linkHref(base, entry.link, issue) : '');
</script>

<li data-testid="remedy-entry" data-code={entry.code}>
  {#if gestures.length}
    {#each gestures as g (g.item ?? '')}
      {@const text = gestureText(entry.code, g)}
      <div class="gesture" data-testid="remedy-gesture" data-item={g.item ?? ''}>
        <span class="tx">
          <b>{text.do}</b>
          {#if g.reason}<small data-testid="remedy-reason" data-reason={g.reason}>{reasonText(g.reason, g.params)}</small>{:else if text.note}<small>{text.note}</small>{/if}
        </span>
        {#if !g.reason && g.body}
          {#if canAct}
            <a class="prep" href={gestureHref(cluster, issue.id, entry.code, g)} data-testid="remedy-prepare" data-code={entry.code} data-item={g.item ?? ''} use:tip={t('remedy.prepareTitle')}>
              <CurveIcon name={pagePicto(g.page)} size={15} testid="remedy-prepare-icon" />{t('remedy.prepare')} ↗
            </a>
          {:else if actReason !== 'actions_closed'}
            <span class="prep off" aria-disabled="true" data-testid="remedy-prepare-off" use:tip={t('remedy.cant.role')}>
              <CurveIcon name={pagePicto(g.page)} size={15} testid="remedy-prepare-icon" />{t('remedy.reserved')}
            </span>
          {/if}
        {/if}
      </div>
    {/each}
    {#if entry.more}<p class="more" data-testid="remedy-more"><a href={href(base, { focus: issue.id })} data-testid="remedy-more-link">{tn('remedy.more', entry.more)} ↗</a></p>{/if}
  {:else}
    <div class="gesture">
      <span class="tx">{remedyText(entry.code)}</span>
      {#if entry.outside}
        <span class="notext" data-testid="remedy-outside">{t('remedy.outside')}</span>
      {:else if to}
        <a class="go" href={to} data-testid="remedy-link" data-link={entry.link} aria-label={remedyText(entry.code)}><CurveIcon name={linkPicto(entry.link)} size={15} testid="remedy-link-icon" /> ↗</a>
      {/if}
    </div>
  {/if}
</li>

<style>
  li {
    list-style: none;
    margin: var(--s1) 0;
  }
  .gesture {
    display: flex;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--s2);
  }
  .tx {
    min-width: 0;
    line-height: 1.35;
  }
  .tx b {
    font-weight: 600;
  }
  small {
    display: block;
    color: var(--muted);
    line-height: 1.35;
  }
  .prep,
  .go {
    display: inline-flex;
    flex: none;
    align-items: center;
    gap: var(--s1);
    white-space: nowrap;
    font-size: var(--t1);
  }
  .prep {
    padding: var(--s1) var(--s2);
    border: 1px solid var(--ok);
    border-radius: var(--r1);
    color: var(--ok-ink);
    text-decoration: none;
  }
  .prep.off {
    border-color: var(--border);
    color: var(--muted);
    cursor: not-allowed;
  }
  .notext {
    flex: none;
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
  }
  .more {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
