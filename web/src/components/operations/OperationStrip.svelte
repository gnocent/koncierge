<script lang="ts">
  // The declared operation in progress, for the pages of a cluster: a pill beside the title (`Screen` draws it), its kind, the units followed,
  // the advice of the moment and the way to its tab in « Que faire ? ». Read from the engine alone (`operations/current`), so it holds on a
  // cluster that does not answer. It draws nothing itself: it hands what it says to the frame.
  import type { FleetOperation } from '../../lib/api';
  import { frameBandes } from '../../lib/frame.svelte';
  import { t } from '../../lib/i18n';
  import { declaredLine, kindLabel } from '../../lib/operations';

  let { current, href }: { current: FleetOperation; href: string } = $props();

  $effect(() => {
    const mine = {
      pill: { testid: 'operation-strip', titre: t('operation.strip.title', { kind: kindLabel(current.op ?? '') }) },
      ligne: { testid: 'operation-strip-line', texte: declaredLine(current) },
      lien: { testid: 'operation-strip-link', texte: t('operation.title'), href },
    };
    frameBandes.operation = mine;
    return () => {
      if (frameBandes.operation === mine) frameBandes.operation = undefined;
    };
  });
</script>
