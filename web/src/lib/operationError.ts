import { ApiError } from './api';
import { t, tk } from './i18n';

/** What a refused or failed call on an operation says on screen: a sentence of ours, never the message of the server. */
export function operationFailure(e: unknown): string {
  if (e instanceof ApiError) return tk(`operation.error.${e.code}`, {}, e.status === 403 ? t('operation.error.forbidden') : t('operation.error.generic'));
  return t('operation.error.generic');
}
