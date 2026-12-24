// One request of a module as a line, for every place that lists them.
import { formatNumber, translateFor } from '@prusa/connect-ui/i18n';

import { APP_NAMESPACE } from '../i18n';
import type { ModuleRequest } from './requests';

const t = translateFor(APP_NAMESPACE);

/**
 * What a request asks for, in a sentence. `instance` is the manifest name of
 * the module, which names its folder under `module-data` (not its namespace).
 */
export const requestLineOf = (
  request: ModuleRequest,
  instance: string,
): string => {
  switch (request.kind) {
    case 'permission':
      return t('app.settings.extensions.request.permission', {
        permission: request.permission,
      });
    case 'check':
      return t('app.settings.extensions.request.check', {
        permission: request.permission,
      });
    case 'event':
      return t('app.settings.extensions.request.event', {
        name: request.name,
      });
    case 'absentPeople':
      return t('app.settings.extensions.request.absentPeople');
    case 'listPeople':
      return t('app.settings.extensions.request.listPeople');
    case 'call':
      return t('app.settings.extensions.request.call', {
        namespace: request.namespace,
      });
    case 'public':
      return t('app.settings.extensions.request.public', {
        route: request.route,
      });
    case 'staged':
      return t('app.settings.extensions.request.staged', {
        route: `${request.method} ${request.path}`,
        size: formatNumber(request.mib),
      });
    case 'header':
      // The line ends the sentence, so a reason written as a sentence
      // does not end it twice.
      return t(
        request.required
          ? 'app.settings.extensions.request.headerRequired'
          : 'app.settings.extensions.request.header',
        {
          name: request.name,
          reason: request.reason.replace(/\.+$/, ''),
        },
      );
    case 'origin':
      return t('app.settings.extensions.request.origin', {
        origin: request.origin,
      });
    case 'records':
      return t('app.settings.extensions.request.records', {
        size: formatNumber(request.mib),
      });
    case 'memory':
      return t('app.settings.extensions.request.memory', {
        size: formatNumber(request.mib),
      });
    case 'data':
      return t('app.settings.extensions.request.data', { instance });
    case 'database':
      return t('app.settings.extensions.request.database');
    case 'listen':
      return t('app.settings.extensions.request.listen', {
        network: request.network.toUpperCase(),
        port: String(request.port),
        why: request.why,
      });
    case 'other':
      return request.line;
  }
};
