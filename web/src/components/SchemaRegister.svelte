<script lang="ts">
  // A schema registered as a version of a subject, or as the first one of a new
  // subject (no subject given: its name is asked). The text starts from the last
  // version of the subject, to be edited; the type is the one of the subject, in
  // blocks. The preview is the registry's own: whether it would take the schema at
  // the level that applies, its reasons as it gives them when it would not, the
  // id it already knows when the schema is registered. Nothing is written before
  // the click, and the click gives the version and the id.
  import { onMount } from 'svelte';
  import { api, type ActionBody, type ActionPlan, type ActionResult, type RegisterView, type SchemaReference, type SchemaType } from '../lib/api';
  import { t, type Key } from '../lib/i18n';
  import SchemaReferences from './schemas/SchemaReferences.svelte';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';

  let {
    cluster,
    subject = '',
    type = 'AVRO',
    onclose,
    ondone,
  }: {
    cluster: string;
    /** The subject; empty for a new one, whose name is asked. */
    subject?: string;
    /** The type of the subject, the one the blocks start on. */
    type?: SchemaType;
    onclose: () => void;
    /** Called with the subject the schema went into, once it is registered. */
    ondone: (subject: string) => void;
  } = $props();

  const TYPES: SchemaType[] = ['AVRO', 'PROTOBUF', 'JSON'];

  let name = $state('');
  let picked = $state<SchemaType | null>(null);
  let text = $state('');
  // What the last version imports: a new version of it imports the same, there being nothing here to change that.
  let references = $state.raw<SchemaReference[]>([]);
  let reading = $state(false);
  const kind = $derived(picked ?? type);
  const target = $derived(subject || name.trim());
  const choices = $derived(TYPES.map((v): Choice<SchemaType> => ({ value: v, text: t(`schemas.type.${v}` as Key) })));

  // The last version, as the starting point of the text; a subject that has none live starts empty.
  onMount(() => {
    if (!subject) return;
    reading = true;
    const ctrl = new AbortController();
    api
      .schemaVersion(cluster, subject, 'latest', ctrl.signal)
      .then((v) => {
        if (ctrl.signal.aborted) return;
        if (!text) text = v.formatted;
        references = v.references ?? [];
      })
      .catch(() => {})
      .finally(() => (reading = false));
    return () => ctrl.abort();
  });

  const request = $derived.by((): ActionBody | null => {
    if (!target || !text.trim()) return null;
    const complete = references.filter((r) => r.name.trim() && r.subject.trim() && r.version >= 1);
    return { kind: 'schema.register', subject: target, schema: text, schema_type: kind, ...(complete.length ? { references: complete } : {}) };
  });

  // What the registry says when it takes the schema: a sentence above the button.
  const said = (plan: ActionPlan) => {
    const to = plan.after as RegisterView;
    if (plan.blockers.length || plan.warnings.length || !to?.version) return '';
    return t('schemas.register.compatible', { version: to.version, level: to.level ?? '' });
  };
</script>

<ActionPanel
  {cluster}
  title={subject ? t('schemas.register.title', { subject }) : t('schemas.register.titleNew')}
  help={t(subject ? 'schemas.register.help' : 'schemas.register.helpNew')}
  {request}
  label={t('schemas.register.confirm')}
  {said}
  {onclose}
  ondone={(r: ActionResult | undefined) => ondone(String(r?.subject ?? target))}
>
  {#if !subject}
    <label class="grow">
      <span>{t('schemas.register.name')}</span>
      <input type="text" class="mono" autocomplete="off" spellcheck="false" placeholder="orders-value" bind:value={name} data-testid="schema-register-name" />
    </label>
  {/if}
  <div class="wide">
    <Blocks label={t('schemas.register.type')} {choices} value={kind} onchange={(v: SchemaType) => (picked = v)} name="schema-register-type" />
  </div>
  <label class="wide">
    <span>{t('schemas.register.schema')}</span>
    <textarea class="mono" rows="12" spellcheck="false" autocomplete="off" placeholder={reading ? t('schemas.register.reading') : t('schemas.test.placeholder')} bind:value={text} data-testid="schema-register-text"></textarea>
  </label>
  <SchemaReferences {cluster} bind:references />
</ActionPanel>

<style>
  .wide {
    flex: 1 1 100%;
  }
  textarea {
    width: 100%;
    box-sizing: border-box;
    padding: var(--s1) var(--s2);
    line-height: 1.4;
    white-space: pre;
    resize: vertical;
  }
</style>
