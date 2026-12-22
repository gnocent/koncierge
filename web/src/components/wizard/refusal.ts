// The line that tells why the add of a cluster was refused (409 operation_running, from_yaml, repair_mode; 422 secret_inline and outside_secrets_dir with their fields; the rest with the words of the server).
import type { ApiError } from '../../lib/api';
import { t, type Key } from '../../lib/i18n';

export function refusal(e: ApiError): string {
  const key = `wizard.refused.${e.code}` as Key;
  if (e.status === 409 && ['operation_running', 'from_yaml', 'repair_mode'].includes(e.code)) return t(key);
  if (e.status === 422 && (e.code === 'secret_inline' || e.code === 'outside_secrets_dir')) {
    const f = e.body?.fields;
    return t(key, { fields: Array.isArray(f) ? f.join(', ') : '' });
  }
  if (e.status === 422 && e.code === 'current_password_required') return t(key);
  return t('wizard.refused.other', { msg: e.message });
}
