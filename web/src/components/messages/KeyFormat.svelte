<script lang="ts">
  // The format that the keys are read in: five blocks, kept for this topic. It is a parameter of the reading: a change waits for « Lire ».
  import type { KeyFormat } from '../../lib/api';
  import { t, type Key } from '../../lib/i18n';
  import { KEY_FORMATS } from '../../lib/messages/keyFormat';
  import Blocks, { type Choice } from '../Blocks.svelte';

  let { topic, value, masked, onchange }: { topic: string; value: KeyFormat | ''; masked: boolean; onchange: (f: KeyFormat) => void } = $props();

  // A rule that hides the key makes the server ignore the format: the blocks are off, and say why.
  const choices = $derived<Choice<KeyFormat>[]>(KEY_FORMATS.map((f) => ({ value: f, text: t(`messages.keyAs.${f}` as Key), off: masked && f !== 'auto', why: masked && f !== 'auto' ? t('messages.keyAs.masked') : undefined })));
</script>

<Blocks label={t('messages.keyAs.label', { topic })} name="messages-keyas" {choices} value={value || 'auto'} {onchange} />
