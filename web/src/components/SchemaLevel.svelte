<script lang="ts">
  // The compatibility level of a subject, or of the registry as a whole when there
  // is no subject: one of the seven levels in blocks, and for a subject "follow the
  // global one", which removes the level it has of its own. Nothing is chosen for
  // the person; the preview, at each choice, says which level applied before and
  // which applies after. It changes no version and no message, only what the
  // registry takes from now on.
  import type { ActionBody } from '../lib/api';
  import { t, type Key } from '../lib/i18n';
  import ActionPanel from './ActionPanel.svelte';
  import Blocks, { type Choice } from './Blocks.svelte';

  let {
    cluster,
    subject = '',
    own = '',
    global,
    onclose,
  }: {
    cluster: string;
    /** The subject; the whole registry when empty. */
    subject?: string;
    /** The level set on the subject; empty when it follows the global one. */
    own?: string;
    /** The global level. */
    global: string;
    onclose: () => void;
  } = $props();

  const LEVELS = ['BACKWARD', 'BACKWARD_TRANSITIVE', 'FORWARD', 'FORWARD_TRANSITIVE', 'FULL', 'FULL_TRANSITIVE', 'NONE'] as const;
  const FOLLOW = 'follow';

  let picked = $state<string | null>(null);

  // What the registry has now, so that the block of the level in force is marked.
  const current = $derived(subject ? own || FOLLOW : global);
  const choices = $derived<Choice<string>[]>([
    ...LEVELS.map((v) => ({ value: v, text: v, tag: v === current ? t('compat.current') : undefined })),
    ...(subject ? [{ value: FOLLOW, text: t('compat.follow'), tag: current === FOLLOW ? t('compat.current') : undefined }] : []),
  ]);
  const said = $derived(picked === null ? undefined : picked === FOLLOW ? t('compat.words.follow', { level: global }) : t(`compat.words.${picked}` as Key));

  const request = $derived.by((): ActionBody | null => {
    if (picked === null) return null;
    const where = subject ? { subject } : {};
    return picked === FOLLOW ? { kind: 'schema.compat', ...where, reset: true } : { kind: 'schema.compat', ...where, level: picked };
  });
</script>

<ActionPanel
  {cluster}
  title={subject ? t('compat.title', { subject }) : t('compat.titleGlobal')}
  help={subject ? t('compat.help') : t('compat.helpGlobal')}
  {request}
  label={t('compat.confirm')}
  live
  {onclose}
>
  <Blocks label={t('compat.level')} {choices} value={picked} onchange={(v: string) => (picked = v)} {said} name="compat-level" />
</ActionPanel>
