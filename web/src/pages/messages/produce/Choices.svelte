<script lang="ts">
  // The panels of the sentence: the messages, the partition they go to, the format of their value and of their key. One choice of
  // partition and of format holds for all the messages.
  import { untrack } from 'svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import NamePicker from '../../../components/NamePicker.svelte';
  import { api, type SchemaSubject } from '../../../lib/api';
  import { num, rate } from '../../../lib/format';
  import { t, tn, type Key } from '../../../lib/i18n';
  import type { Picto } from '../../../lib/pictos';
  import { MAX_MESSAGES, type Format, type Side } from '../../../lib/produce';
  import { blank, type Typed } from './Form.svelte';

  let {
    id,
    cluster,
    topic,
    registry,
    partitions,
    drafts = $bindable(),
    current = $bindable(),
    partition = $bindable(),
    value = $bindable(),
    key = $bindable(),
  }: {
    id: 'messages' | 'partition' | 'format';
    cluster: string;
    topic: string;
    /** The cluster declares a Schema Registry: the encoded formats are offered. */
    registry: boolean;
    partitions: { id: number; broker: number | null; rate?: number }[];
    drafts: Typed[];
    current: number;
    /** Null: the one of the key. */
    partition: number | null;
    value: Side;
    key: Side;
  } = $props();

  // The subjects the registry lists at most (its page limit); past that, a name is typed. The versions drawn.
  const SUBJECTS = 500;
  const VERSIONS = 12;
  /** Past this many partitions, a tile says its number alone. */
  const TILES = 60;
  const SIDES = ['value', 'key'] as const;
  type Role = (typeof SIDES)[number];
  const FORMATS: { f: Format; icon: Picto }[] = [
    { f: 'text', icon: 'note' },
    { f: 'json', icon: 'configuration' },
    { f: 'avro', icon: 'schema' },
    { f: 'jsonschema', icon: 'certificate' },
    { f: 'protobuf', icon: 'schema' },
  ];
  const WANT = { avro: 'AVRO', jsonschema: 'JSON', protobuf: 'PROTOBUF' } as const;

  const sides = $derived({ value, key });
  const put = (role: Role, side: Side) => (role === 'value' ? (value = side) : (key = side));
  const want = (side: Side) => (side.format === 'text' || side.format === 'json' ? null : WANT[side.format]);

  let proposed = $state<Partial<Record<Role, string>>>({});
  let asked = $state(false);
  let other = $state<Partial<Record<Role, boolean>>>({});
  let tried = $state<Partial<Record<Role, string>>>({});
  let infos = $state.raw<Partial<Record<Role, SchemaSubject>>>({});
  let failures = $state<Partial<Record<Role, string>>>({});
  let names = $state.raw<string[] | null>(null);
  let more = $state(false);
  const encoded = $derived(id === 'format' && !!(want(value) || want(key)));

  // The subjects of the topic, proposed once a format asks for the registry.
  $effect(() => {
    if (!encoded) return;
    const ctrl = new AbortController();
    api
      .topicSchemas(cluster, topic, ctrl.signal)
      .then(({ items }) => {
        if (ctrl.signal.aborted) return;
        proposed = Object.fromEntries(items.map((i) => [i.role, i.subject]));
        asked = true;
      })
      .catch((e: Error) => !ctrl.signal.aborted && ((failures.value = e.message), (asked = true)));
    return () => ctrl.abort();
  });
  $effect(() => {
    if (!encoded || !(other.value || other.key || (asked && SIDES.some((r) => want(sides[r]) && !proposed[r]))) || names) return;
    api
      .schemas(cluster, { limit: SUBJECTS, offset: 0 })
      .then((p) => {
        names = p.items.map((i) => i.subject);
        more = p.total > names.length;
      })
      .catch(() => ((names = []), (more = true)));
  });
  // The subject in view on each side: the one chosen, else the one of the topic. Read by role, so that one side does not reread the other.
  const inValue = $derived(want(value) ? (value.schema?.subject ?? tried.value ?? (other.value ? '' : (proposed.value ?? ''))) : '');
  const inKey = $derived(want(key) ? (key.schema?.subject ?? tried.key ?? (other.key ? '' : (proposed.key ?? ''))) : '');
  const shown = $derived({ value: inValue, key: inKey });
  function follow(role: Role, subject: () => string) {
    $effect(() => {
      const s = subject();
      if (id !== 'format' || !s) return;
      const ctrl = new AbortController();
      api
        .schemaSubject(cluster, s, ctrl.signal)
        .then((r) => {
          if (ctrl.signal.aborted) return;
          infos = { ...infos, [role]: r };
          failures[role] = '';
        })
        .catch((e: Error) => !ctrl.signal.aborted && (failures[role] = e.message));
      return () => ctrl.abort();
    });
    // A subject of the right type is taken as soon as it is known, at its last version.
    $effect(() => {
      const [s, info, side] = [subject(), infos[role], sides[role]];
      if (s && info?.subject === s && info.type === want(side) && !side.schema) put(role, { ...side, schema: { subject: s, latest: true } });
    });
  }
  follow('value', () => inValue);
  follow('key', () => inKey);

  function format(role: Role, f: Format) {
    if (sides[role].format === f) return;
    tried[role] = undefined;
    put(role, { format: f, schema: null });
  }
  function subject(role: Role, s: string) {
    tried[role] = s;
    put(role, { ...sides[role], schema: null });
  }
  function version(role: Role, v: number | 'latest') {
    const s = shown[role];
    put(role, { ...sides[role], schema: v === 'latest' ? { subject: s, latest: true } : { subject: s, version: v } });
  }
  // The messages a Protobuf schema holds, at the version chosen: the one picked is the one encoded.
  let names_of = $state.raw<Partial<Record<Role, string[]>>>({});
  function listMessages(role: Role) {
    const asked = $derived.by(() => {
      const s = sides[role].format === 'protobuf' ? sides[role].schema : null;
      return s ? JSON.stringify([s.subject, s.latest ? 'latest' : (s.version ?? 'latest')]) : '';
    });
    $effect(() => {
      names_of = { ...untrack(() => names_of), [role]: [] };
      if (id !== 'format' || !asked) return;
      const [s, v] = JSON.parse(asked) as [string, number | 'latest'];
      const ctrl = new AbortController();
      api
        .schemaVersion(cluster, s, v, ctrl.signal)
        .then((r) => !ctrl.signal.aborted && (names_of = { ...names_of, [role]: r.messages ?? [] }))
        .catch((e: Error) => !ctrl.signal.aborted && (failures[role] = e.message));
      return () => ctrl.abort();
    });
  }
  listMessages('value');
  listMessages('key');
  const older = (info: SchemaSubject) => [...info.versions].reverse().filter((v) => v !== info.version).slice(0, VERSIONS - 1);

  const top = $derived(Math.max(0, ...partitions.map((p) => p.rate ?? 0)));
  const dense = $derived(partitions.length > TILES);
  function add() {
    drafts = [...drafts, blank(Math.max(0, ...drafts.map((d) => d.id)) + 1)];
    current = drafts.length - 1;
  }
</script>

{#snippet mode(icon: Picto, name: string, sub: string, on: boolean, onclick: () => void, testid: string)}
  <button type="button" class="mode" class:on aria-pressed={on} {onclick} data-testid={testid}>
    <CurveIcon name={icon} size={24} />
    <span><b>{name}</b><small>{sub}</small></span>
  </button>
{/snippet}

{#snippet block(text: string, on: boolean, onclick: () => void, testid: string)}
  <button type="button" class="block" class:on aria-pressed={on} {onclick} data-testid={testid}>{text}</button>
{/snippet}

{#if id === 'messages'}
  <div class="row">
    {#each drafts as d, i (d.id)}
      {@render block(t('mprod.form.message', { n: i + 1 }), i === current, () => (current = i), `produce-choose-msg-${i}`)}
    {/each}
    <button type="button" class="block" disabled={drafts.length >= MAX_MESSAGES} onclick={add} data-testid="produce-choose-add">{t('mprod.form.add')}</button>
  </div>
{:else if id === 'partition'}
  <div class="modes two">
    {@render mode('cible', t('mprod.choice.byKey'), t('mprod.choice.byKeySub'), partition === null, () => (partition = null), 'produce-partition-mode-auto')}
    {@render mode('gesture', t('mprod.choice.chosen'), t('mprod.choice.chosenSub'), partition !== null, () => (partition ??= partitions[0]?.id ?? null), 'produce-partition-mode-chosen')}
  </div>
  <div class="tiles" class:dense>
    {#each partitions as p (p.id)}
      <button type="button" class="tile" class:on={partition === p.id} aria-pressed={partition === p.id} onclick={() => (partition = p.id)} data-testid={`produce-pick-${p.id}`}>
        <b>p{num(p.id)}</b>
        {#if !dense}
          <small class="right">{p.rate === undefined ? t('mprod.way.notMeasured') : `${rate(p.rate)} msg/s`}</small>
          <small>{p.broker === null ? t('mprod.way.noLeader') : t('mprod.way.broker', { n: p.broker })}</small>
          {#if p.rate !== undefined && top > 0}<span class="bed" style:width={`${(p.rate / top) * 100}%`}></span>{/if}
        {/if}
      </button>
    {/each}
  </div>
{:else}
  {#each SIDES as role (role)}
    {@const side = sides[role]}
    {@const need = want(side)}
    {@const info = infos[role]?.subject === shown[role] ? infos[role] : undefined}
    <p class="cap"><b>{t(`mprod.choice.${role}` as Key)}</b></p>
    <div class="modes" data-testid={`produce-${role}-side`}>
      {#each FORMATS as { f, icon } (f)}
        {#if registry || !(f in WANT)}
          {@render mode(icon, t(`produce.format.${f}` as Key), t(`mprod.choice.sub.${f}` as Key), side.format === f, () => format(role, f), `produce-${role}-format-${f}`)}
        {/if}
      {/each}
    </div>
    {#if need}
      <div class="row" data-testid={`produce-${role}-schema`}>
        <b>{t('mprod.choice.schema')}</b>
        {#if proposed[role]}
          {@render block(proposed[role]!, shown[role] === proposed[role], () => ((other[role] = false), subject(role, proposed[role]!)), `produce-${role}-subject-proposed`)}
          {@render block(t('mprod.choice.other'), !!shown[role] && shown[role] !== proposed[role], () => ((other[role] = true), subject(role, '')), `produce-${role}-subject-other`)}
        {:else if shown[role]}
          <span>{shown[role]}</span>
        {/if}
        {#if info && info.type === need}
          <b class="to">{t('mprod.choice.version')}</b>
          {@render block(t('mprod.choice.latest', { v: info.version }), !!side.schema?.latest, () => version(role, 'latest'), `produce-${role}-version-latest`)}
          {#each older(info) as v (v)}
            {@render block(String(v), side.schema?.version === v, () => version(role, v), `produce-${role}-version-${v}`)}
          {/each}
          {#if info.versions.length > VERSIONS}<small>{tn('mprod.choice.capped', VERSIONS, { n: VERSIONS })}</small>{/if}
        {/if}
      </div>
      {#if side.schema && names_of[role]?.length}
        <div class="row">
          <b>{t('mprod.choice.message')}</b>
          {#each names_of[role]! as m (m)}
            {@render block(m, side.schema.message === m, () => put(role, { ...side, schema: { ...side.schema!, message: m } }), `produce-${role}-message-${m}`)}
          {/each}
        </div>
      {/if}
      {#if other[role] || (asked && !proposed[role])}
        <NamePicker title={t('mprod.choice.schema')} names={names ?? []} picked={shown[role] ? [shown[role]] : []} onchange={(v) => subject(role, v[0] ?? '')} single free={more} name={`produce-${role}-subjects`} />
      {/if}
      {#if failures[role]}<p class="bad" data-testid={`produce-${role}-failure`}>{t('common.error', { msg: failures[role]! })}</p>{/if}
      {#if info && info.type !== need}
        <p class="bad" data-testid={`produce-${role}-wrongtype`}>{t('produce.wrongType', { subject: info.subject, type: t(`schemas.type.${info.type}` as Key), want: t(`schemas.type.${need}` as Key) })}</p>
      {/if}
    {/if}
  {/each}
{/if}

<style>
  button {
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--text);
    text-align: left;
  }
  button.on {
    border: 2px solid var(--accent);
    background: var(--accent-soft);
  }
  button:disabled {
    opacity: 0.45;
  }
  .modes {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr));
    gap: var(--s3);
  }
  .modes.two {
    margin-bottom: var(--s3);
  }
  .mode {
    display: flex;
    align-items: center;
    gap: var(--s3);
    min-height: 62px;
    padding: var(--s2) var(--s3);
  }
  b {
    font-weight: 600;
  }
  small {
    color: var(--muted);
    font-size: var(--t1);
  }
  .mode b,
  .mode small {
    display: block;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    margin-top: var(--s3);
  }
  .block {
    min-height: 32px;
    padding: 0 var(--s3);
  }
  .to {
    margin-left: var(--s4);
  }
  /* The list of subjects is read in this panel like the rest of it: nothing under the smallest size of a screen. */
  .modes ~ :global(.names .top),
  .modes ~ :global(.names .bulk),
  .modes ~ :global(.names .name),
  .modes ~ :global(.names .more) {
    font-size: var(--t1);
  }
  .cap {
    margin: var(--s3) 0 var(--s2);
  }
  .cap:first-child {
    margin-top: 0;
  }
  .tiles {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(10rem, 1fr));
    gap: var(--s2);
  }
  .tiles.dense {
    grid-template-columns: repeat(auto-fill, minmax(4rem, 1fr));
    gap: var(--s1);
  }
  .tile {
    display: grid;
    grid-template-columns: auto 1fr;
    align-items: center;
    column-gap: var(--s2);
    min-height: 52px;
    padding: var(--s1) var(--s3);
    font-variant-numeric: tabular-nums;
  }
  .dense .tile {
    min-height: 32px;
    padding: 0 var(--s2);
  }
  .right {
    justify-self: end;
  }
  .bed {
    justify-self: end;
    height: 8px;
    border: 1px solid var(--series-1);
    border-radius: var(--r1);
    background: linear-gradient(color-mix(in srgb, var(--series-1) 40%, var(--surface)), color-mix(in srgb, var(--series-1) 15%, var(--surface)));
  }
  .bad {
    margin: var(--s2) 0 0;
    color: var(--bad-ink);
    font-size: var(--t2);
  }
</style>
