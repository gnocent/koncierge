<script lang="ts">
  // The key of the cells of the member cards of a group of the consumer protocol (Kafka 4.x): said once for the tab, above the cards.
  import { t } from '../../lib/i18n';
</script>

<div class="legend small muted" data-testid="group-target-legend">
  <span><i class="sw kept"></i><b>{t('group.target.legend.kept')}</b></span>
  <span><i class="sw give"></i><b>{t('group.target.legend.give')}</b>{t('group.target.legend.giveWhy')}</span>
  <span><i class="sw await"></i><b>{t('group.target.legend.await')}</b>{t('group.target.legend.awaitWhy')}</span>
  <span>{t('group.target.legend.number')}</span>
</div>

<style>
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    font-size: var(--t1);
    color: var(--muted);
  }
  .legend span {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .sw {
    display: inline-block;
    width: 14px;
    height: 12px;
    border-radius: var(--r1);
    flex: none;
  }
  .sw.kept {
    background: linear-gradient(135deg, color-mix(in srgb, var(--ok) 30%, var(--surface)), color-mix(in srgb, var(--ok) 12%, var(--surface)));
    border: 1px solid color-mix(in srgb, var(--ok) 55%, transparent);
  }
  .sw.give {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--warn) 45%, var(--surface)) 0 3px, color-mix(in srgb, var(--warn) 12%, var(--surface)) 3px 6px);
    border: 1px solid var(--warn);
  }
  .sw.await {
    background: radial-gradient(circle, color-mix(in srgb, var(--accent) 35%, transparent) 1px, transparent 1.5px) 0 0 / 5px 5px;
    border: 1px dashed var(--accent);
  }
</style>
