<script lang="ts">
  // Who uses a subject: the topics of the cluster that its name ties it to (<topic>-key or <topic>-value, or <topic>-<name of the
  // record>), the groups that read each of them with their state, and the schemas that refer to it. All of it comes from the
  // collection: nothing is asked of the cluster or of the registry when the page is drawn. Each object leads to its other views.
  import CurveIcon from '../CurveIcon.svelte';
  import type { SchemaUsage } from '../../lib/api';
  import { num, rate, timeOfDay } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';

  let { usage, base }: { usage: SchemaUsage; base: string } = $props();
  const enc = encodeURIComponent;
  const groups = $derived([...new Set(usage.topics.flatMap((x) => x.readers.map((r) => r.group)))]);
  const dot = (h?: string) => (h === 'ok' ? 'ok' : h === 'warn' ? 'warn' : h === 'bad' ? 'bad' : 'off');
  const subjectHref = (name: string, v: number) => href(`${base}/schemas`, { subject: name, v });
</script>

<section class="usage" data-testid="schema-usage" data-groups={groups.length}>
  <div class="src">
    {#if usage.at}{t('sreg.usage.from', { at: timeOfDay(usage.at) })}{:else}{t('sreg.usage.unread')}{/if}
    {t('sreg.usage.how')}
  </div>
  <div class="cols">
    <div class="col" data-testid="schema-usage-topics">
      <h4><CurveIcon name="cylinder" size={18} testid="schema-usage-icon" />{usage.topics.length ? tn('sreg.usage.topics', usage.topics.length) : t('sreg.usage.noTopic')}</h4>
      {#each usage.topics as tp (tp.name)}
        <div class="rr" data-testid="schema-usage-topic" data-topic={tp.name} data-match={tp.match}>
          <span class="ot mono">{tp.name}</span>
          <a class="go" href={`${base}/t/${enc(tp.name)}`} title={t('sreg.usage.topic')} data-testid="schema-usage-topic-open">↗</a>
          <a href={href(`${base}/flow`, { topic: tp.name })} title={t('tab.flow')} data-testid="schema-usage-flow"><CurveIcon name="flow" size={16} /></a>
          <a href={href(`${base}/messages`, { topic: tp.name })} title={t('tab.messages')} data-testid="schema-usage-messages"><CurveIcon name="messages" size={16} /></a>
          <span class="muted small">
            {#if tp.never}{t('sreg.usage.never')}{:else if tp.rate !== undefined}{rate(tp.rate)} msg/s{/if}
          </span>
        </div>
      {/each}
      {#if !usage.topics.length}
        <p class="muted small" data-testid="schema-usage-none">
          {#if usage.no_topic}{t(`sreg.usage.no.${usage.no_topic}` as Key)}{/if}
        </p>
      {/if}
    </div>
    {#if usage.topics.length}
      <div class="col" data-testid="schema-usage-readers">
        <h4><CurveIcon name="people" size={18} testid="schema-usage-icon" />{groups.length ? tn('sreg.usage.groups', groups.length) : t('sreg.usage.noGroup')}</h4>
        {#each usage.topics as tp (tp.name)}
          {#each tp.readers as r (tp.name + r.group)}
            <div class="rr" data-testid="schema-usage-reader" data-group={r.group} data-health={r.health ?? ''}>
              <span class={['dot', dot(r.health)]} title={r.state}></span>
              <span class="ot mono">{r.group}</span>
              <a class="go" href={`${base}/g/${enc(r.group)}`} title={t('sreg.usage.group')}>↗</a>
              {#if r.members === 0}<span class="muted small">{t('sreg.usage.noMember')}</span>{:else if r.health && r.health !== 'ok' && r.lag !== undefined}<span class="muted small">{t('sreg.usage.lag', { n: num(r.lag) })}</span>{/if}
            </div>
          {/each}
        {/each}
      </div>
    {/if}
    <div class="col" data-testid="schema-usage-refs">
      <h4><CurveIcon name="schema" size={18} testid="schema-usage-icon" />{t('sreg.usage.referencedBy')}</h4>
      {#each usage.referenced_by as r (r.subject)}
        <div class="rr" data-testid="schema-usage-ref">
          <a class="ot mono" href={subjectHref(r.subject, r.version)}>{r.subject}</a>
          <span class="muted small">{t('sreg.usage.imports', { v: r.version, name: r.name ?? '' })}</span>
        </div>
      {:else}
        <p class="muted small" data-testid="schema-usage-noref">{t('sreg.usage.noRef')}</p>
      {/each}
      {#if usage.references.length}
        <h5>{t('sreg.usage.refers')}</h5>
        {#each usage.references as r (r.subject)}
          <div class="rr"><a class="ot mono" href={subjectHref(r.subject, r.version)}>{r.subject}</a><span class="muted small">v{r.version}</span></div>
        {/each}
      {/if}
      <p class="small muted" data-testid="schema-usage-scope">{t('sreg.usage.scope')}</p>
    </div>
  </div>
</section>

<style>
  /* The fixed width letters are set smaller by the app: never under the smallest size. */
  .usage :global(.mono) {
    font-size: var(--t1);
  }
  .src {
    margin: var(--s1) 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
    font-size: var(--t1);
  }
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(16rem, 1fr));
    gap: var(--s3);
  }
  .col h4 {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .col h5 {
    margin: var(--s2) 0 var(--s1);
    font-size: var(--t1);
    color: var(--muted);
  }
  .rr {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    padding: var(--s1) 0;
    font-size: var(--t1);
  }
  .ot {
    overflow-wrap: anywhere;
  }
  .go {
    color: var(--accent);
    font-weight: 600;
  }
  .small {
    font-size: var(--t1);
  }
  .dot {
    flex: none;
    width: 0.6rem;
    height: 0.6rem;
    border-radius: 50%;
    background: var(--muted);
  }
  .dot.ok {
    background: var(--ok);
  }
  .dot.warn {
    background: var(--warn);
  }
  .dot.bad {
    background: var(--bad);
  }
  .dot.off {
    background: transparent;
    border: 1.5px solid var(--muted);
  }
</style>
