<script lang="ts">
  // The right column of the Activity tab: what was chosen in the drawing, its figures and the ways to its other screens.
  import ObjectDetail from '../../../components/group/draw/ObjectDetail.svelte';
  import type { DashboardBlock } from '../../../lib/api';
  import type { Picto } from '../../../lib/pictos';
  import type { Way } from '../../../lib/ways';

  export interface Detail {
    icon: Picto;
    title: string;
    rows: { label: string; value: string; tone?: 'bad' }[];
    links: Way[];
    pin?: { block: DashboardBlock; testid: string };
  }

  let { detail }: { detail: Detail } = $props();
</script>

<div data-testid="topic-live-detail">
  {#key JSON.stringify(detail.pin?.block)}
    <ObjectDetail icon={detail.icon} title={detail.title} rows={detail.rows} links={detail.links} pin={detail.pin} />
  {/key}
</div>
