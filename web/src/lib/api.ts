// Typed client of the koncierge REST API (internal/api). Types mirror the Go
// JSON structures; dates are epoch milliseconds (UTC).
export { ApiError, get, MASKING_UNAVAILABLE, post, put, query, send, sendBlob, setCSRF, setUnauthorizedHandler, stream } from './api/http';
export * from './api/common';
export * from './api/home';
export * from './api/topics';
export * from './api/groups';
export * from './api/messages';
export * from './api/alerts';
export * from './api/ecosystem';
export * from './api/schemas';
export * from './api/actions';
export * from './api/outside';
export * from './api/security';
export * from './api/flow';
export * from './api/platform';
export * from './api/operations';
export * from './api/compose';
export * from './api/chronicle';
export * from './api/zones';
export * from './api/cleanup';
export * from './api/checks';
export * from './api/dashboard';
export * from './api/brokerFlow';
import { commonApi } from './api/common';
import { homeApi } from './api/home';
import { topicsApi } from './api/topics';
import { groupsApi } from './api/groups';
import { messagesApi } from './api/messages';
import { alertsApi } from './api/alerts';
import { ecosystemApi } from './api/ecosystem';
import { schemasApi } from './api/schemas';
import { actionsApi } from './api/actions';
import { outsideApi } from './api/outside';
import { securityApi } from './api/security';
import { flowApi } from './api/flow';
import { platformBaseApi } from './api/platform';
import { operationsApi, versionsApi } from './api/operations';
import { composeApi } from './api/compose';
import { chronicleApi } from './api/chronicle';
import { zonesApi } from './api/zones';
import { cleanupApi } from './api/cleanup';
import { checksApi } from './api/checks';
import { dashboardApi } from './api/dashboard';
import { brokerFlowApi } from './api/brokerFlow';

/** Every call of the API, by name; each domain keeps its own in web/src/lib/api/<domain>.ts. */
export const api = {
  ...commonApi,
  ...homeApi,
  ...topicsApi,
  ...groupsApi,
  ...messagesApi,
  ...alertsApi,
  ...ecosystemApi,
  ...schemasApi,
  ...actionsApi,
  ...outsideApi,
  ...securityApi,
  ...flowApi,
  ...operationsApi,
  ...versionsApi,
  ...chronicleApi,
  ...platformBaseApi,
  ...composeApi,
  ...zonesApi,
  ...cleanupApi,
  ...checksApi,
  ...dashboardApi,
  ...brokerFlowApi,
};
