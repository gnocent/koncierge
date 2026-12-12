<script lang="ts">
  // The reminder on the pages of a cluster while an upgrade is in progress (figure 2a): two versions at once, or an
  // operation `version_upgrade` active. It reads the versions from the collection; it says nothing while there is nothing to say.
  import { untrack } from 'svelte';
  import { api, type Versions } from '../../lib/api';
  import { frameBandes } from '../../lib/frame.svelte';
  import { t } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { stripLine, tally } from '../../lib/versions';
  
  let { cluster, href, active = false }: { cluster: string; href: string; active?: boolean } = $props();

  // One reading a minute, and none while the tab is hidden; the tab read again as soon as it is seen.
  const EVERY_MS = 60_000;
  const poll = new Poll();
  let read = $state.raw<{ cluster: string; v: Versions; at: number } | null>(null);
  $effect(() => {
    const c = cluster;
    untrack(() =>
      poll.start(async (signal) => {
        if (document.hidden && read) return;
        const at = Date.now();
        const v = await api.versions(c, at - 60_000, 0, signal);
        if (!signal.aborted) read = { cluster: c, v, at };
      }, true, EVERY_MS),
    );
    const seen = () => {
      if (!document.hidden) poll.reload();
    };
    document.addEventListener('visibilitychange', seen);
    return () => {
      document.removeEventListener('visibilitychange', seen);
      poll.stop();
    };
  });
  const sum = $derived(read && read.cluster === cluster ? tally(read.v, read.at) : null);
  // The pill beside the title (`Screen` draws it) and the sentence and link of « Que faire ? »; nothing while there is nothing to say.
  $effect(() => {
    if (!sum || !(sum.mixed || (active && sum.versions.length))) return;
    const mine = {
      pill: { testid: 'versions-strip', titre: t('versions.strip.title') },
      ligne: { testid: 'versions-strip-line', texte: stripLine(sum) },
      lien: { testid: 'versions-strip-link', texte: `${t('versions.strip.link')} ↗`, href },
    };
    frameBandes.versions = mine;
    return () => {
      if (frameBandes.versions === mine) frameBandes.versions = undefined;
    };
  });
</script>
