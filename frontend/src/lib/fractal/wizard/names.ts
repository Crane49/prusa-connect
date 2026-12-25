// What the texts of the wizard call the two servers of a connection.
import type { LinkInstance } from '@prusa/connect-ui/data';
import { parentNodeOf } from '@prusa/connect-ui/domain';
import { translateFor } from '@prusa/connect-ui/i18n';

import { APP_NAMESPACE } from '../../i18n';
import { hostOf } from './carried-out';

const t = translateFor(APP_NAMESPACE);

/** The server above by its name, else by the address this server joins it at. */
export const aboveNameOf = (link: LinkInstance | undefined): string => {
  const { node_path: path, uplink } = link ?? {};
  const address =
    uplink?.address === undefined ? undefined : hostOf(uplink.address);

  return parentNodeOf(path) ?? address ?? t('app.fractal.network.unnamedAbove');
};

/** This server by the name it has in the network. */
export const ownNameOf = (link: LinkInstance | undefined): string =>
  link?.node_id ?? t('app.fractal.network.unnamedSelf');
