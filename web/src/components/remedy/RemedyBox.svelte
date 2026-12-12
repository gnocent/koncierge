<script lang="ts">
  // "What to do" under a problem: what to check, the workaround, the fix for good, the procedures of the team. Written in Koncierge;
  // the figures and the gestures are those of the last pass that read the cluster (a view at a past date has the text alone).
  // It reads on opening: the box is folded until a click, and nothing here writes on the cluster.
  import { api, type Remedies } from '../../lib/api';
  import { alertError } from '../../lib/alerts';
  import { dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { LAYERS, type RemedyIssue } from '../../lib/remedy';
  import { session } from '../../lib/session.svelte';
  import { href } from '../../lib/router.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import RemedyEntry from './RemedyEntry.svelte';

  let { issue, cluster, base, past = false }: { issue: RemedyIssue; cluster: string; base: string; past?: boolean } = $props();

  let data = $state<Remedies | null>(null);
  /** The text of the catalog alone: a past date or a closed problem (`past`), or one that the last pass has not seen yet (`unseen`). */
  let textOnly = $state<'' | 'past' | 'unseen'>('');
  let failure = $state('');
  let again = $state(0);

  /** The catalog of the kind, as one answer without figures and without gestures. */
  async function catalog(signal: AbortSignal): Promise<Remedies> {
    const c = await api.remedyCatalog(issue.kind, signal);
    const entries = [...(c.items.find((i) => i.kind === issue.kind)?.entries ?? [])].sort((a, b) => LAYERS.indexOf(a.layer) - LAYERS.indexOf(b.layer));
    return { issue: issue.id, kind: issue.kind, class: 'risk', entries, procedures: [], can_act: false };
  }

  $effect(() => {
    again;
    const ctl = new AbortController();
    failure = '';
    textOnly = past ? 'past' : '';
    const read = past
      ? catalog(ctl.signal)
      : api.remedies(cluster, issue.id, ctl.signal).then((r) => {
          // A problem that the last pass has not seen yet: the text of the catalog, with the procedures of the team, the figures and the buttons at the next cycle.
          if (r.unseen) textOnly = 'unseen';
          return r;
        });
    read.then(
      (r) => (data = r),
      (e) => {
        if (!ctl.signal.aborted) failure = alertError(e);
      },
    );
    return () => ctl.abort();
  });

  /** The entries in the order the server gave, cut into one section for each layer. */
  const sections = $derived.by(() => {
    const out: { layer: (typeof LAYERS)[number]; items: Remedies['entries'] }[] = [];
    for (const e of data?.entries ?? []) {
      const last = out[out.length - 1];
      if (last && last.layer === e.layer) last.items.push(e);
      else out.push({ layer: e.layer, items: [e] });
    }
    return out;
  });
  const operation = $derived(data?.class === 'operation');
  const hasGesture = $derived((data?.entries ?? []).some((e) => e.gesture));
</script>

<div class="remed" class:ease={operation} data-testid="remedy-box" data-issue={issue.id}>
  <div class="rh">
    <CurveIcon name="note" size={18} testid="remedy-icon" />
    <b>{t('remedy.title')}</b>
    {#if data && !textOnly}<span class="cls {data.class}" data-testid="remedy-class" data-class={data.class}>{t(`remedy.class.${data.class}`)}</span>{/if}
  </div>
  {#if failure}
    <p class="bad" data-testid="remedy-failed">{t('remedy.failed', { why: failure })} <button onclick={() => again++} data-testid="remedy-retry">{t('remedy.retry')}</button></p>
  {:else if !data}
    <p class="muted">{t('remedy.loading')}</p>
  {:else}
    {#if textOnly === 'past'}<p class="note" data-testid="remedy-past">{t('remedy.past')}</p>{:else if textOnly === 'unseen'}<p class="note" data-testid="remedy-unseen">{t('remedy.notSeen')}</p>{/if}
    {#if data.stale && data.pass_at}<p class="note" data-testid="remedy-stale">{t('remedy.stale', { at: dateTime(data.pass_at) })}</p>{/if}
    {#if !textOnly && !data.can_act && hasGesture}<p class="note" data-testid="remedy-cant" data-reason={data.act_reason}>{t(`remedy.cant.${data.act_reason ?? 'role'}`)}</p>{/if}
    {#if operation}
      <p class="small" data-testid="remedy-operation">{t('remedy.operation')}</p>
      <ul>{#each data.entries as e (e.code)}<RemedyEntry entry={e} {issue} {cluster} {base} canAct={data.can_act} actReason={data.act_reason} />{/each}</ul>
    {:else}
      {#each sections as s (s.layer)}
        <h5 data-testid="remedy-layer" data-layer={s.layer}>{t(`remedy.layer.${s.layer}`)}</h5>
        <ul>{#each s.items as e (e.code)}<RemedyEntry entry={e} {issue} {cluster} {base} canAct={data.can_act} actReason={data.act_reason} />{/each}</ul>
      {/each}
    {/if}
    {#if !textOnly}
      {#if data.procedures.length}
        <h5 data-testid="remedy-procedures-title">{t('remedy.procedures')}</h5>
        <p class="lnks">
          {#each data.procedures as p (p.url)}<a href={p.url} target="_blank" rel="noopener noreferrer" data-testid="remedy-procedure">{p.label} ↗</a>{/each}
        </p>
      {:else if session.info?.super}
        <!-- No procedure set: the section is not shown; the super administrator, who can set one, is told where. -->
        <p class="small" data-testid="remedy-no-procedure"><a href={href('/settings', { section: 'alerts' })}>{t('remedy.addProcedure')} ↗</a></p>
      {/if}
    {/if}
    <p class="foot">{t('remedy.foot')}{#if data.approval} {t('remedy.foot.approval')}{/if}</p>
  {/if}
</div>

<style>
  .remed {
    margin: var(--s2) 0 var(--s1);
    padding: var(--s2) var(--s3);
    min-width: 0;
    overflow-wrap: anywhere;
    border: 1px solid color-mix(in srgb, var(--ok) 45%, var(--border));
    border-left: 3px solid var(--ok);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--ok) 7%, transparent);
    font-size: var(--t2);
  }
  .remed.ease {
    border-color: var(--border);
    border-left-color: var(--muted);
    background: none;
  }
  .rh {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
  }
  .cls {
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    color: var(--muted);
  }
  .cls.problem {
    color: var(--bad-ink);
  }
  .cls.risk {
    color: var(--warn-ink);
  }
  h5 {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t1);
    letter-spacing: 0.03em;
    text-transform: uppercase;
    color: var(--muted);
  }
  ul {
    margin: 0;
    padding: 0;
  }
  p {
    margin: var(--s1) 0 0;
    line-height: 1.35;
  }
  .note {
    padding: var(--s1) var(--s2);
    border-radius: var(--r1);
    background: var(--tint);
  }
  .bad {
    color: var(--bad-ink);
  }
  .lnks {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .foot {
    font-size: var(--t1);
    color: var(--muted);
  }
  .small {
    font-size: var(--t1);
  }
</style>
