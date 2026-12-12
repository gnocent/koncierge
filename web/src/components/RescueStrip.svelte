<script lang="ts">
  // The rescue account is open: the server runs in directory mode and was started with the bootstrap variable, so that `admin` signs in
  // without the directory. That door is for the day the directory is down; it stays open until the server restarts without the variable.
  // On every page, the settings included, beside the strip of the restart and not instead of it.
  import { t } from '../lib/i18n';
</script>

<div class="strip" role="status" data-testid="rescue-strip">
  <span><b>{t('rescue.title')}</b> {t('rescue.body')}</span>
</div>

<style>
  .strip {
    padding: 0.3rem 1.25rem;
    background: var(--note);
    border-bottom: 1px solid var(--note-border);
    border-left: 4px solid var(--warn);
    color: var(--note-ink);
    font-size: 0.8rem;
    overflow-wrap: anywhere;
  }
</style>
