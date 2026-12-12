<script lang="ts">
  // What encodes the value (or the key) of a message to produce: its text as it is, or a
  // schema of the registry, picked as blocks, never typed: the subject (the one of the topic
  // is proposed; the others are picked among those of the registry), its version or the last
  // one, and for a Protobuf schema its message. It says what it has through onchange: the
  // schema, null while the choice is not whole. With `want`, the encoding is the only way (no block to
  // leave it) and the subject must be of that type: the batch form picks the format first.
  import { untrack } from 'svelte';
  import { api, type ProducedSchema, type SchemaSubject } from '../lib/api';
  import { t, type Key } from '../lib/i18n';
  import Blocks, { type Choice } from './Blocks.svelte';
  import NamePicker from './NamePicker.svelte';

  let {
    cluster,
    topic,
    role,
    want,
    onchange,
  }: {
    cluster: string;
    topic: string;
    role: 'value' | 'key';
    want?: 'AVRO' | 'JSON';
    onchange: (on: boolean, schema: ProducedSchema | null) => void;
  } = $props();

  // The subjects the registry lists at most (its page limit); past that, a name is typed.
  const SUBJECTS = 500;
  // The versions drawn as blocks.
  const VERSIONS = 12;
  const OTHER = '\u0000other';

  let chosen = $state(false);
  const on = $derived(want !== undefined || chosen);
  let proposed = $state<string | null>(null);
  let other = $state(false);
  let names = $state.raw<string[]>([]);
  let more = $state(false);
  let subject = $state('');
  let info = $state.raw<SchemaSubject | null>(null);
  let version = $state<number | 'latest'>('latest');
  let messages = $state.raw<string[]>([]);
  let message = $state('');
  let failure = $state('');

  const mode = $derived<Choice<string>[]>([
    { value: 'raw', text: t('produce.raw') },
    { value: 'schema', text: t('produce.encoded') },
  ]);

  // The subject proposed for the topic, once the mode asks for the registry.
  let asked = false;
  $effect(() => {
    if (!on || asked) return;
    asked = true;
    api
      .topicSchemas(cluster, topic)
      .then(({ items }) => {
        proposed = items.find((i) => i.role === role)?.subject ?? null;
        if (proposed) subject = proposed;
        else other = true;
      })
      .catch((e: Error) => {
        failure = e.message;
        other = true;
      });
  });

  // The other subjects of the registry, read when asked.
  let listed = false;
  $effect(() => {
    if (!on || !(other || !proposed) || listed) return;
    listed = true;
    api
      .schemas(cluster, { limit: SUBJECTS, offset: 0 })
      .then((p) => {
        names = p.items.map((i) => i.subject);
        more = p.total > names.length;
      })
      .catch(() => (more = true));
  });

  // The versions and the type of the subject chosen.
  $effect(() => {
    const s = subject;
    untrack(() => {
      info = null;
      version = 'latest';
      messages = [];
      message = '';
    });
    if (!s) return;
    const ctrl = new AbortController();
    api
      .schemaSubject(cluster, s, ctrl.signal)
      .then((d) => {
        info = d;
        failure = '';
      })
      .catch((e: Error) => {
        if (!ctrl.signal.aborted) failure = e.message;
      });
    return () => ctrl.abort();
  });

  // The messages of a Protobuf schema, at the version chosen.
  $effect(() => {
    const [s, v] = [subject, version];
    if (!s || info?.subject !== s || info.type !== 'PROTOBUF') return;
    const ctrl = new AbortController();
    api
      .schemaVersion(cluster, s, v, ctrl.signal)
      .then((d) => {
        messages = d.messages ?? [];
        if (!messages.includes(untrack(() => message))) message = messages[0] ?? '';
      })
      .catch(() => {});
    return () => ctrl.abort();
  });

  const schema = $derived.by((): ProducedSchema | null => {
    if (!on || !subject || info?.subject !== subject || (want && info.type !== want)) return null;
    const s: ProducedSchema = version === 'latest' ? { subject, latest: true } : { subject, version };
    if (info.type === 'PROTOBUF' && message) s.message = message;
    return s;
  });
  $effect(() => onchange(on, schema));

  const sure = $derived(info?.subject === subject ? info : null);
  const subjects = $derived<Choice<string>[]>([
    ...(proposed ? [{ value: proposed, key: 'proposed', text: proposed, tag: t('produce.proposed') }] : []),
    { value: OTHER, key: 'other', text: t('produce.otherSubject') },
  ]);
  const versions = $derived.by((): Choice<string | number>[] => {
    if (!sure) return [];
    const last = [...sure.versions].reverse().slice(0, VERSIONS);
    return [{ value: 'latest', text: t('produce.latest'), tag: `v${sure.version}` }, ...last.map((v) => ({ value: v, text: `v${v}` }))];
  });

  function pick(v: string) {
    if (v === OTHER) {
      other = true;
      if (subject === proposed) subject = '';
    } else {
      other = false;
      subject = v;
    }
  }
</script>

<div class="side" data-testid={`produce-${role}-schema`}>
  {#if !want}
    <Blocks
      label={t(role === 'value' ? 'messages.value' : 'messages.key')}
      choices={mode}
      value={on ? 'schema' : 'raw'}
      onchange={(v) => (chosen = v === 'schema')}
      name={`produce-${role}-mode`}
    />
  {/if}
  {#if on}
    {#if proposed}
      <Blocks label={t(`produce.subject.${role}` as Key)} choices={subjects} value={other ? OTHER : subject} onchange={pick} name={`produce-${role}-subject`} />
    {/if}
    {#if other || !proposed}
      <NamePicker
        title={t(`produce.subject.${role}` as Key)}
        {names}
        picked={subject && subject !== proposed ? [subject] : []}
        onchange={(v) => (subject = v[0] ?? '')}
        single
        free={more}
        name={`produce-${role}-subjects`}
      />
    {/if}
    {#if failure}<p class="bad" data-testid={`produce-${role}-failure`}>{t('common.error', { msg: failure })}</p>{/if}
    {#if sure && want && sure.type !== want}
      <p class="bad" data-testid={`produce-${role}-wrongtype`}>{t('produce.wrongType', { subject: sure.subject, type: t(`schemas.type.${sure.type}` as Key), want: t(`schemas.type.${want}` as Key) })}</p>
    {:else if sure}
      <Blocks
        label={t('produce.version')}
        choices={versions}
        value={version}
        onchange={(v) => (version = v === 'latest' ? 'latest' : Number(v))}
        said={t(`schemas.type.${sure.type}` as Key)}
        note={sure.versions.length > VERSIONS ? t('produce.versionsCapped', { n: VERSIONS, total: sure.versions.length }) : undefined}
        name={`produce-${role}-version`}
      />
      {#if messages.length}
        <Blocks label={t('produce.message')} choices={messages.map((m): Choice<string> => ({ value: m, text: m }))} value={message} onchange={(v) => (message = v)} name={`produce-${role}-message`} />
      {/if}
    {/if}
  {/if}
</div>

<style>
  .side {
    display: grid;
    gap: var(--s1);
    flex: 1 1 100%;
    min-width: 0;
  }
  .bad {
    margin: 0;
    font-size: var(--t1);
    color: var(--bad-ink);
  }
</style>
