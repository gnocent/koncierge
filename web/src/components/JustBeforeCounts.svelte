<script lang="ts">
  // "Just before" in three bars (v33, lot D4a, steps 35 and 36): on the object, next to it, elsewhere, for the minutes before a date. Read when
  // it opens, once; the full drawing is one click away. Time and distance only: close in time, not necessarily linked.
  import type { Snippet } from 'svelte';
  import ChronicleNotes from './ChronicleNotes.svelte';
  import { api, type ChronicleAnswer, type ChronicleBefore, type ChronicleKind } from '../lib/api';
  import { activityHref } from '../lib/marksLinks';
  import { beforeCounts } from '../lib/justBefore';
  import { timeOfDay } from '../lib/format';
  import { t, type Key } from '../lib/i18n';

  let { cluster, kind, name, before, see = 'before.chronicle', more }: { cluster: string; kind: ChronicleKind; name: string; /** The date, ms. */ before: number; see?: Key; more?: Snippet } = $props();

  let answer = $state.raw<ChronicleBefore | null>(null);
  let whole = $state.raw<ChronicleAnswer | null>(null);
  let failed = $state(false);
  let tries = $state(0);

  $effect(() => {
    void tries;
    const [c, k, n, b] = [cluster, kind, name, before];
    const ctl = new AbortController();
    answer = null;
    whole = null;
    failed = false;
    api
      .chronicle(c, { kind: k, name: n, before: b, back: '30m', near: 'near' }, ctl.signal)
      .then((r) => {
        if (ctl.signal.aborted) return;
        answer = r.before ?? null;
        whole = r;
      })
      .catch(() => {
        if (!ctl.signal.aborted) failed = true;
      });
    // A history that does not answer is given up: the three bars would wait for ever.
    const timer = setTimeout(() => {
      if (!answer) {
        failed = true;
        ctl.abort();
      }
    }, 30_000);
    return () => {
      clearTimeout(timer);
      ctl.abort();
    };
  });

  const counts = $derived(answer ? beforeCounts(answer, kind, name) : null);
  const max = $derived(counts ? Math.max(1, counts.self, counts.near, counts.elsewhere) : 1);
  const which = $derived(kind === 'topic' || kind === 'group' || kind === 'cluster' ? kind : 'other');
  const rows = $derived(
    counts
      ? [
          { id: 'self', label: t('before.self', { what: t(`before.this.${which}` as Key) }), n: counts.self },
          { id: 'near', label: t('before.near'), n: counts.near },
          { id: 'elsewhere', label: t('before.elsewhere'), n: counts.elsewhere },
        ]
      : [],
  );
</script>

<div class="jbc" data-testid="jb-counts">
  {#if failed}
    <p data-testid="jbc-error"><b>{t('before.error.title')}</b> · {t('before.error.body')} <button class="link" onclick={() => (tries++)} data-testid="jbc-retry">{t('before.retry')}</button></p>
  {:else if !counts}
    <p class="muted small" data-testid="jbc-loading">{t('before.loading')}</p>
  {:else}
    <p class="muted small" data-testid="jbc-sub">{t('before.sub', { back: t('before.back.30m'), at: timeOfDay(before) })}</p>
    <ChronicleNotes answer={whole} prefix="jbc" />
    {#each rows as r (r.id)}
      <div class="row" data-testid={`jbc-${r.id}`} data-count={r.n}>
        <span class="lab">{r.label}</span>
        <span class="bar"><i style:width="{(r.n / max) * 100}%"></i></span>
        <b>{r.n}</b>
      </div>
    {/each}
    {#if counts.acl}<p class="muted small" data-testid="jbc-acl">{t('before.acl', { what: t(`before.this.${which}` as Key), n: counts.acl })}</p>{/if}
    <p class="acts"><a class="go" href={activityHref(cluster, kind, name, { before })} data-testid="jbc-see">{t(see)} ↗</a></p>
  {/if}
  {@render more?.()}
</div>

<style>
  .jbc {
    display: grid;
    gap: var(--s1);
    margin-top: var(--s1);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
    font-size: var(--t1);
  }
  p {
    margin: 0;
  }
  .small {
    font-size: var(--t1);
  }
  .row {
    display: grid;
    grid-template-columns: minmax(5rem, 9rem) minmax(0, 1fr) 2rem;
    gap: var(--s2);
    align-items: center;
  }
  .lab {
    overflow-wrap: anywhere;
  }
  .bar {
    height: 0.5rem;
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--muted) 18%, transparent);
  }
  .bar i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
    background: var(--accent);
  }
  b {
    text-align: right;
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    align-items: center;
  }
  .go {
    font-weight: 500;
  }
</style>
