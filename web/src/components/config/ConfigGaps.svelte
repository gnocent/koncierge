<script lang="ts">
  // The settings of a topic as bars of gap to their default (TO-14): presentation only, the page reads and hands over what it knows.
  // Three states: the reading is awaited (greyed bars), it failed (the reason, a retry, the date of the last reading), or it is there.
  import { dateTime } from '../../lib/format';
  import type { Gap } from '../../lib/config/gaps';
  import { t } from '../../lib/i18n';

  let {
    state,
    gaps,
    text,
    origin,
    listHref,
    message = '',
    readAt,
    onretry,
    limit = 6,
  }: {
    state: 'waiting' | 'failed' | 'ready';
    gaps: Gap[];
    /** The value of a setting in its form to read. */
    text: (key: string) => string;
    /** Where the value comes from, in words. */
    origin: (key: string) => string;
    /** The address of the list of all the settings. */
    listHref: string;
    /** With `failed`: why the reading failed. */
    message?: string;
    /** The date of the last reading that worked, when there was one. */
    readAt?: number;
    onretry?: () => void;
    /** How many bars are drawn before the link to the list. */
    limit?: number;
  } = $props();

  // A bar is drawn from the default (the middle) toward more or toward less; the full half is a factor of 16.
  const HALF = Math.log(16);
  const reach = (g: Gap) => (g.ratio ? Math.min(Math.abs(Math.log(g.ratio)) / HALF, 1) * 50 : 0);
  const shown = $derived(gaps.slice(0, limit));
  const word = (g: Gap) => (g.kind === 'same' ? t('donnees.set.gaps.same') : g.kind === 'unknown' ? t('donnees.set.gaps.unknown') : g.kind === 'inherited' ? t('donnees.set.gaps.inherited') : g.ratio ? `×${g.ratio >= 10 ? Math.round(g.ratio) : Math.round(g.ratio * 10) / 10}` : t('donnees.set.gaps.differs'));
</script>

<section class="gaps" aria-label={t('donnees.set.gaps.label')} aria-busy={state === 'waiting'} data-testid="config-gaps" data-state={state}>
  {#if state === 'waiting'}
    <p class="muted say" role="status" data-testid="config-gaps-wait">{t('donnees.set.gaps.waiting')}</p>
    {#each [0, 1, 2, 3, 4, 5] as i (i)}
      <div class="row wait" aria-hidden="true"><span class="key"></span><span class="track"></span></div>
    {/each}
  {:else if state === 'failed'}
    <div class="banner warn" role="alert" data-testid="config-gaps-failed">
      <b>{t('donnees.set.gaps.failed')}</b>
      <p data-testid="config-gaps-reason">{message}</p>
      <p class="muted" data-testid="config-gaps-read-at">{readAt ? t('donnees.set.gaps.lastRead', { date: dateTime(readAt, true) }) : t('donnees.set.gaps.neverRead')}</p>
      {#if onretry}<button onclick={onretry} data-testid="config-gaps-retry">{t('donnees.set.gaps.retry')}</button>{/if}
    </div>
  {:else if !gaps.length}
    <p class="muted say" data-testid="config-gaps-none">{t('donnees.set.gaps.none')}</p>
  {:else}
    <p class="muted say">{t('donnees.set.gaps.legend')}</p>
    {#each shown as g (g.key)}
      <div class="row" data-testid={`config-gap-${g.key}`} data-kind={g.kind}>
        <span class="key mono" title={g.key}>{g.key}</span>
        <span class="track" role="img" aria-label={`${g.key} : ${word(g)}`}>
          <i class="mid"></i>
          {#if g.ratio && g.kind === 'differs'}
            <i class="fill" class:more={g.ratio > 1} style={g.ratio > 1 ? `left:50%;width:${reach(g)}%` : `right:50%;width:${reach(g)}%`}></i>
          {/if}
        </span>
        <span class="val mono" title={text(g.key)}>{text(g.key)}</span>
        <span class="word" class:differs={g.kind === 'differs'}>{g.kind === 'differs' ? '◆ ' : ''}{word(g)}</span>
        <span class="origin muted">{origin(g.key)}</span>
      </div>
    {/each}
    <a class="more-link" href={listHref} data-testid="config-gaps-more">{t('donnees.set.gaps.more', { n: gaps.length })}</a>
  {/if}
</section>

<style>
  .gaps {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .say {
    margin: 0;
    font-size: var(--t2);
  }
  .row {
    display: grid;
    grid-template-columns: minmax(0, 16rem) minmax(6rem, 1fr) minmax(0, 10rem) 5rem minmax(0, 9rem);
    gap: var(--s3);
    align-items: center;
    min-width: 0;
    font-size: var(--t2);
  }
  .key,
  .val,
  .origin {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .origin {
    font-size: var(--t1);
  }
  .track {
    position: relative;
    height: var(--s3);
    border-radius: var(--r2);
    background: var(--border);
  }
  .mid {
    position: absolute;
    left: 50%;
    top: calc(-1 * var(--s1));
    bottom: calc(-1 * var(--s1));
    width: 2px;
    background: var(--text);
  }
  .fill {
    position: absolute;
    top: 0;
    bottom: 0;
    background: var(--accent);
    border-radius: var(--r2);
  }
  .word {
    font-size: var(--t1);
    color: var(--muted);
    white-space: nowrap;
  }
  .word.differs {
    color: var(--text);
    font-weight: 600;
  }
  .row.wait {
    grid-template-columns: minmax(0, 16rem) minmax(6rem, 1fr);
  }
  .row.wait .key {
    height: var(--s3);
    border-radius: var(--r2);
    background: var(--border);
    opacity: 0.6;
  }
  .row.wait .track {
    opacity: 0.6;
  }
  .banner p {
    margin: var(--s1) 0 var(--s2);
  }
  .more-link {
    align-self: flex-start;
    font-size: var(--t2);
  }
  @media (max-width: 720px) {
    .row {
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    }
  }
</style>
