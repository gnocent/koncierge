<script lang="ts">
  // The page of a group, section « Alertes et règles » (figure 4a): why someone was told, or why no one was. The created rules that would follow this
  // group here, the shipped problems that concern it, the silences that cover it, and a way to create a rule from its delay.
  import CurveIcon from '../CurveIcon.svelte';
  import { api, type ClusterRulesView } from '../../lib/api';
  import { timeOfDay } from '../../lib/format';
  import { t, tk } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { ruleSentence } from '../../lib/rules';
  import { failureWords } from '../../lib/ruleSave';

  let { cluster, name, delay }: { cluster: string; name: string; /** The delay of the group now, in seconds (the upper bound), to start a rule from. */ delay?: number } = $props();

  let view = $state.raw<ClusterRulesView | null>(null);
  let failure = $state('');
  $effect(() => {
    const [c, g] = [cluster, name];
    const ctrl = new AbortController();
    view = null;
    failure = '';
    api.rulesView(c, g, ctrl.signal).then(
      (v) => {
        if (!ctrl.signal.aborted) view = v;
      },
      (e) => {
        if (!ctrl.signal.aborted) failure = failureWords(e);
      },
    );
    return () => ctrl.abort();
  });

  // The highest delay of the group over the last 24 hours, for the threshold that "Create a rule" proposes (1.5 times, rounded up to 5 minutes). Read
  // from the curve of the delay, the one the page draws; until it comes, or when it says nothing, the delay now.
  let peak = $state<number | undefined>();
  $effect(() => {
    const [c, g] = [cluster, name];
    const ctrl = new AbortController();
    peak = undefined;
    const to = Date.now();
    api.curve(c, 'group_behind', g, to - 24 * 3_600_000, to, undefined, ctrl.signal).then(
      (points) => {
        const top = Math.max(0, ...points.map((p) => p.v));
        if (!ctrl.signal.aborted && top > 0) peak = top;
      },
      () => {},
    );
    return () => ctrl.abort();
  });
  const cov = $derived(view?.coverage);
  const lag = $derived(Math.max(peak ?? 0, delay ?? 0));
  const rulesPage = (extra: Record<string, string | number | undefined> = {}) => href(`/c/${enc(cluster)}/alerts`, { view: 'rules', ...extra });
  const label = (name: string) => tk(`rules.metric.${name}`, {}, name);
</script>

{#if failure}
  <section class="panel zone" data-testid="group-alerts"><p class="muted">{t('rules.grp.failed', { why: failure })}</p></section>
{:else if view && cov}
  <section class="panel zone" aria-label={t('rules.grp.title', { name })} data-testid="group-alerts">
    <header>
      <h2><CurveIcon name="bell" size={16} /> {t('rules.grp.title', { name })}</h2>
      <span class="spacer"></span>
      {#if view.can_write}
        <a data-go class="act" href={rulesPage({ new: 1, group: name, lag: lag ? Math.ceil(lag) : undefined })} data-testid="group-rule-create">+ {t('rules.grp.create')}</a>
      {/if}
    </header>
    {#each cov.rules as r (r.name)}
      <div class="covr" data-testid="group-rule" data-name={r.name} data-crossed={r.crossed}>
        <b>{r.name}</b>
        <span>{ruleSentence({ metric: label(r.metric), op: r.op as never, value: r.value, unit: r.unit, for: r.for })}</span>
        <span class="sev {r.severity}">{t(`events.severity.${r.severity}` as never)}</span>
        <span class:crossed={r.crossed}>{r.crossed ? t('rules.grp.crossed') : t('rules.grp.calm')}</span>
        <span class="spacer"></span>
        <a data-go class="act" href={rulesPage({ edit: r.name })} title={t('rules.grp.open')} data-testid="group-rule-link"><CurveIcon name="bell" size={13} /> ↗</a>
      </div>
    {/each}
    {#each cov.shipped as s (s.kind)}
      <div class="covr" data-testid="group-shipped" data-kind={s.kind} data-active={s.active}>
        <b>{tk(`alerts.kind.${s.kind}`, {}, s.kind)}</b>
        <span class="muted">{t(s.active ? 'rules.grp.shipped' : 'rules.grp.shippedOff')}</span>
        <span class:crossed={s.crossed && s.active}>{s.crossed && s.active ? t('rules.grp.crossed') : t('rules.grp.calm')}</span>
        <span class="spacer"></span>
        <a data-go class="act" href={rulesPage()} title={t('rules.grp.open')}><CurveIcon name="bell" size={13} /> ↗</a>
      </div>
    {/each}
    {#each cov.silences as s (s.id)}
      <div class="covr" data-testid="group-silence">
        <b>{t('rules.grp.silence')}</b>
        <span>{t(`rules.grp.silenceOn.${s.scope}` as never, { until: timeOfDay(s.until) })}{s.reason ? t('rules.grp.silenceReason', { reason: s.reason }) : ''}</span>
        <span class="spacer"></span>
        <a data-go class="act" href={href(`/c/${enc(cluster)}/alerts`)} title={t('rules.grp.open')}><CurveIcon name="bell" size={13} /> ↗</a>
      </div>
    {/each}
    {#if !cov.rules.length}<p class="muted small" data-testid="group-no-rule">{t('rules.grp.noCreated')}</p>{/if}
  </section>
{/if}

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .spacer {
    flex: 1;
  }
  .covr {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    padding: var(--s1) 0;
    border-top: 1px solid var(--border);
    font-size: var(--t1);
  }
  .small {
    font-size: var(--t1);
  }
  .crossed {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .sev {
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
  }
  .sev.severe {
    color: var(--bad-ink);
    border-color: var(--bad);
  }
  .sev.warn {
    color: var(--warn-ink);
    border-color: var(--warn);
  }
</style>
