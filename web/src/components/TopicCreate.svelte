<script lang="ts">
  // A new topic, from the list of the topics: its name, from a family of the
  // cluster or free, its partitions on notches, its factor in blocks, the usual
  // settings as controls; the other keys are typed, and Kafka checks them at
  // the preview.
  import { guardrails, newPartitionMarks, parsePairs, RETENTION_MARKS } from '../lib/actions';
  import { api, type ActionBody, type ClusterMap } from '../lib/api';
  import { num } from '../lib/format';
  import { t, tn } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';
  import StepSlider from './StepSlider.svelte';

  let { cluster, onclose }: { cluster: string; onclose: () => void } = $props();

  // What a name of topic takes, as the server checks it.
  const NAME = /^[a-zA-Z0-9._-]{1,249}$/;
  // The families offered, the largest first, and the blocks of a factor.
  const FAMILIES = 12;
  const FACTORS = 6;
  const HOUR = 3_600_000;

  let families = $state.raw<string[]>([]);
  let map = $state.raw<ClusterMap | null>(null);
  // Free, or the family the name starts from: then only the rest is typed.
  let family = $state('');
  let rest = $state('');
  let partitions = $state<number | null>(6);
  let replication = $state(3);
  // Nothing set by default: the topic takes the defaults of the cluster.
  let retention = $state<number | null>(0);
  let cleanup = $state('');
  let minIsr = $state(0);
  let config = $state('');

  const g = $derived(guardrails(cluster));

  $effect(() => {
    const ctrl = new AbortController();
    api
      .families(cluster, { sort: 'topics', desc: true, limit: FAMILIES, offset: 0 }, ctrl.signal)
      .then((r) => (families = (r.items ?? []).map((f) => f.name).filter((n) => NAME.test(n) && !n.startsWith('_'))))
      .catch(() => {});
    api
      .map(cluster, undefined, ctrl.signal)
      .then((m) => {
        map = m;
        // Three copies, unless fewer brokers are alive.
        replication = Math.min(replication, Math.max(1, alive.length));
      })
      .catch(() => {});
    return () => ctrl.abort();
  });

  /** A family is the start of its names, followed by its last separator. */
  const prefixOf = (f: string) => (f ? f + (f.match(/[._-]/g)?.pop() ?? '.') : '');
  const name = $derived(prefixOf(family) + rest);
  const valid = $derived(NAME.test(name) && name !== '.' && name !== '..');

  const alive = $derived((map?.racks ?? []).flatMap((d) => d.machines.flatMap((m) => m.brokers)).filter((b) => !b.lost));
  const top = $derived(Math.max(1, Math.min(alive.length || 3, Math.max(FACTORS, g.max_replication))));
  const past = (n: number) => n > g.max_replication;
  const factors = $derived(
    Array.from({ length: top }, (_, i): Choice<number> => {
      const n = i + 1;
      return { value: n, text: String(n), off: past(n) && g.strict, beyond: past(n) && !g.strict, why: past(n) ? t(g.strict ? 'guard.strict' : 'guard.beyond') : undefined };
    }),
  );
  const minimums = $derived<Choice<number>[]>([
    { value: 0, key: 'default', text: t('create.default') },
    ...Array.from({ length: top }, (_, i): Choice<number> => {
      const n = i + 1;
      return { value: n, text: String(n), off: n > replication, why: n > replication ? t('create.minIsr.above') : undefined };
    }),
  ]);
  const policies: Choice<string>[] = $derived([
    { value: '', key: 'default', text: t('create.default') },
    { value: 'delete', text: 'delete' },
    { value: 'compact', text: 'compact' },
    { value: 'compact,delete', key: 'both', text: t('create.cleanup.both') },
  ]);

  function pickFactor(n: number) {
    replication = n;
    if (minIsr > n) minIsr = 0;
  }

  const hours = (h: number) => (h % 24 === 0 ? tn('unit.days', h / 24) : tn('unit.hours', h));
  const pairs = $derived(parsePairs(config));
  const settings = $derived.by(() => {
    const out: Record<string, string> = {};
    if (retention) out['retention.ms'] = String(Math.round(retention * HOUR));
    if (cleanup) out['cleanup.policy'] = cleanup;
    if (minIsr) out['min.insync.replicas'] = String(minIsr);
    return out;
  });
  const request = $derived.by((): ActionBody | null => {
    if (!valid || !partitions || retention === null || pairs === null) return null;
    // The keys typed come last: they win over the controls.
    const all = { ...settings, ...pairs };
    return { kind: 'topic.create', topic: name, partitions, replication, ...(Object.keys(all).length ? { config: all } : {}) };
  });
</script>

<ActionPanel {cluster} title={t('action.title.create')} help={t('action.help.create')} {request} label={t('action.confirm.create')} {onclose}>
  {#if families.length}
    <Blocks
      label={t('create.family')}
      choices={[{ value: '', key: 'free', text: t('create.free') }, ...families.map((f) => ({ value: f, text: f }))]}
      value={family}
      onchange={(f) => (family = f)}
      note={t('create.familyHelp')}
      name="create-family"
    />
  {/if}
  <label class="wide">{t('action.create.name')}
    <span class="named">
      {#if family}<span class="prefix" data-testid="create-prefix">{prefixOf(family)}</span>{/if}
      <input type="text" autocomplete="off" spellcheck="false" bind:value={rest} aria-invalid={!!rest && !valid} data-testid="create-name" />
    </span>
  </label>
  <StepSlider
    label={t('col.partitions')}
    marks={newPartitionMarks(g)}
    value={partitions}
    onchange={(v) => (partitions = v)}
    words={(v) => tn('unit.partitions', v) + (v > g.max_partitions ? ` · ${t('guard.beyond')}` : '')}
    impossible={(v) => g.strict && v > g.max_partitions}
    beyond={(v) => v > g.max_partitions}
    why={() => t('action.partitions.strict', { max: num(g.max_partitions) })}
    exact={{}}
    name="create-partitions"
  />
  <Blocks label={t('topic.replication')} choices={factors} value={replication} onchange={pickFactor} said={tn('placement.copies', replication)} name="create-replication" />
  <Blocks label="min.insync.replicas" choices={minimums} value={minIsr} onchange={(v) => (minIsr = v)} name="create-min-isr" />
  <Blocks label="cleanup.policy" choices={policies} value={cleanup} onchange={(v) => (cleanup = v)} name="create-cleanup" />
  <StepSlider
    label="retention.ms"
    marks={RETENTION_MARKS}
    value={retention}
    onchange={(v) => (retention = v)}
    short={(h) => (h === 0 ? t('create.default') : h % 24 === 0 ? t('create.days', { n: h / 24 }) : t('create.hours', { n: h }))}
    words={(h) => (h === 0 ? t('create.retention.default') : `${hours(h)} (${num(Math.round(h * HOUR))} ms)`)}
    exact={{ unit: 'h', decimals: true }}
    name="create-retention"
  />
  <label class="wide">{t('action.create.config')}<textarea rows="2" spellcheck="false" placeholder="max.message.bytes=2097152" bind:value={config} aria-invalid={pairs === null} data-testid="create-config"></textarea></label>
</ActionPanel>

<style>
  .named {
    display: flex;
    align-items: center;
    gap: var(--s1);
    max-width: 40rem;
  }
  .prefix {
    font-family: var(--mono);
    font-size: var(--t1);
    color: var(--text);
    white-space: nowrap;
  }
  .named input {
    flex: 1 1 auto;
    min-width: 0;
  }
</style>
