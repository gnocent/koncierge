<script lang="ts">
  // A version of a subject, or the whole subject, deleted in the two times the
  // registry has: first softly (the versions stay readable, marked deleted, and
  // come back by registering their schema again), then for good, for what was
  // deleted softly already. The first is a plain action; the second is final and
  // takes the name of the subject typed again. A choice that cannot be taken stays
  // in view with its reason. A version that others refer to is refused by the
  // registry, and the preview says who refers to it.
  import type { ActionBody } from '../lib/api';
  import { t } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';

  type Scope = 'version' | 'subject';
  type How = 'soft' | 'hard';

  let {
    cluster,
    subject,
    versions,
    current,
    onclose,
    ongone,
  }: {
    cluster: string;
    subject: string;
    /** Every version the registry holds, the ones deleted softly marked. */
    versions: { version: number; deleted: boolean }[];
    /** The version on screen: the one a deletion of a version takes. */
    current: number;
    onclose: () => void;
    /** The subject is no longer in the registry. */
    ongone: () => void;
  } = $props();

  let scope = $state<Scope>('version');
  let picked = $state<How | null>(null);

  const taken = $derived(scope === 'subject' ? versions : versions.filter((v) => v.version === current));
  const gone = $derived(taken.filter((v) => v.deleted).length);
  // Soft needs something left to delete; for good needs something already deleted softly.
  const softOff = $derived(gone === taken.length);
  const hardOff = $derived(gone === 0);
  const how = $derived<How>(picked === 'soft' && !softOff ? 'soft' : picked === 'hard' && !hardOff ? 'hard' : softOff ? 'hard' : 'soft');

  const scopes = $derived<Choice<Scope>[]>([
    { value: 'version', text: t('schemas.delete.scope.version', { v: current }) },
    { value: 'subject', text: t('schemas.delete.scope.subject'), tag: t('schemas.delete.count', { n: versions.length }) },
  ]);
  const hows = $derived<Choice<How>[]>([
    { value: 'soft', text: t('schemas.delete.how.soft'), off: softOff, why: softOff ? t('schemas.delete.softOff') : undefined },
    { value: 'hard', text: t('schemas.delete.how.hard'), off: hardOff, why: hardOff ? t('schemas.delete.hardOff') : undefined },
  ]);
  const note = $derived(softOff ? t('schemas.delete.softOff') : hardOff ? t('schemas.delete.hardOff') : '');

  const request = $derived<ActionBody>({ kind: 'schema.delete', subject, scope, ...(scope === 'version' ? { version: current } : {}), permanent: how === 'hard' });
</script>

<ActionPanel
  {cluster}
  title={t(how === 'hard' ? 'schemas.delete.titleHard' : 'schemas.delete.title', { subject })}
  help={t(how === 'hard' ? 'schemas.delete.helpHard' : 'schemas.delete.help')}
  {request}
  label={t(how === 'hard' ? 'schemas.delete.confirmHard' : 'schemas.delete.confirm')}
  live
  {onclose}
  ondone={(r) => {
    if (r?.permanent && r.scope === 'subject') ongone();
  }}
>
  <Blocks label={t('schemas.delete.scope')} choices={scopes} value={scope} onchange={(v: Scope) => (scope = v)} name="schema-delete-scope" />
  <Blocks label={t('schemas.delete.how')} choices={hows} value={how} onchange={(v: How) => (picked = v)} {note} name="schema-delete-how" />
</ActionPanel>
