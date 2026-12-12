<script lang="ts">
  import { session } from '../lib/session.svelte';
  // What the cluster said of a plan without writing it (ValidateOnly): the line of what it accepted, under the warnings of the
  // preview; and, under a blocker that the cluster gave, who it concerns and the text of Kafka folded. The sentences of the
  // blockers themselves are the ones of the preview (noteBody); a cluster that could not judge only warns, there.
  import type { ActionNote, PlanValidatedView } from '../lib/api';
  import { num, timeOfDay } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import { href } from '../lib/router.svelte';
  import { codedOf, originalOf } from '../lib/refusals';
  import Icon from './Icon.svelte';
  import Info from './Info.svelte';

  let { kind, validated, blockers = [] }: { kind: string; validated?: PlanValidatedView; blockers?: ActionNote[] } = $props();

  const NAMED = 10;
  const would = $derived(blockers.filter((n) => n.code === 'cluster_would_refuse'));
  const orig = (n: ActionNote) => {
    const c = codedOf(n.detail ?? '');
    return c ? originalOf(c) : (n.detail ?? '');
  };
  const named = (names: string[]) => (names.length > NAMED ? t('refusal.would.names.more', { names: names.slice(0, NAMED).join(', '), n: num(names.length - NAMED) }) : names.join(', '));
  const partial = $derived(!!validated?.unjudged?.length);
  const alterWord = $derived(kind === 'placement.cancel' ? 'cancel' : 'move');
</script>

{#each would as n (`${n.reason}${n.detail}`)}
  <div class="would" data-testid="plan-would-refuse" data-reason={n.reason}>
    {#if n.reason === 'alter'}
      <p>{t('refusal.would.alter.why')}</p>
      {#if session.info?.super}<a data-go class="act" href={href('/koncierge/rights')} data-testid="plan-would-rights"><Icon name="shield" size={13} /> {t('refusal.would.rights')} ↗</a>{/if}
    {:else}
      {#if n.names?.length}<p data-testid="plan-would-names">{t('refusal.would.names', { names: named(n.names) })}</p>{/if}
      {#if n.detail}<details class="orig"><summary>{t('refusal.original')}</summary><pre>{orig(n)}</pre></details>{/if}
    {/if}
  </div>
{/each}

{#if validated && (validated.alter || validated.throttle || validated.what)}
  <div class="vd" class:partial data-testid="plan-validated" data-partial={partial}>
    <Icon name={partial ? 'info' : 'check'} size={18} />
    <div>
      <b>{partial ? t('refusal.validated.partial', { what: validated.unjudged!.map((u) => t(`refusal.validated.unjudged.${u}` as 'refusal.validated.unjudged.alter')).join(', ') }) : t('refusal.validated.title')}</b>
      <span class="muted small">{t('refusal.validated.at', { time: timeOfDay(Date.parse(validated.at)) })}</span><Info text={t(validated.what ? 'refusal.validated.helpWhat' : 'refusal.validated.help')} />
      <ul class="small muted">
        {#if validated.throttle}
          <li data-testid="plan-validated-throttle">{t('refusal.validated.throttle', { brokers: tn('refusal.validated.brokers', validated.throttle.brokers), topics: tn('refusal.validated.topics', validated.throttle.topics) })}</li>
        {/if}
        {#if validated.what}<li data-testid="plan-validated-what" data-what={validated.what}>{t(`refusal.validated.what.${validated.what}` as 'refusal.validated.what.config')}</li>{/if}
        {#if validated.alter && validated.not?.length}<li data-testid="plan-validated-alter">{t(`refusal.validated.alter.${alterWord}` as 'refusal.validated.alter.move')}</li>{/if}
      </ul>
    </div>
  </div>
{/if}

<style>
  .vd {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    margin: var(--s1) 0 var(--s2);
    color: var(--ok-ink);
  }
  .vd :global(svg) {
    flex: none;
    margin-top: 0;
  }
  .vd.partial {
    color: var(--muted);
  }
  .vd ul {
    margin: var(--s1) 0 0;
    padding-left: var(--s4);
  }
  .small {
    font-size: var(--t1);
  }
  .would {
    margin: var(--s1) 0 var(--s2) var(--s4);
    font-size: var(--t1);
  }
  .would p {
    margin: 0 0 var(--s1);
  }
  .orig pre {
    margin: var(--s1) 0 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
</style>
