import type { LinkPort } from '@prusa/connect-ui/data';
import { translateFor } from '@prusa/connect-ui/i18n';
import type { KeyValueRow } from '@prusa/connect-ui/primitives';

import { APP_NAMESPACE } from '../../i18n';

const t = translateFor(APP_NAMESPACE);

const HIGHEST = 65_535;

/** The port a person entered, or undefined when it is none. */
export const portOf = (entered: string): number | undefined => {
  const port = Number(entered);

  return Number.isInteger(port) && port >= 1 && port <= HIGHEST
    ? port
    : undefined;
};

/**
 * A row for each port, named as the wizard of the other server asks for it.
 */
export const portRowsOf = (ports: readonly LinkPort[]): KeyValueRow[] =>
  ports.map(({ name, port, protocol }) => ({
    id: `port-${name}`,
    label: t(`app.fractal.network.port.${name}`),
    value: `${String(port)}/${protocol}`,
    mono: true,
    copyable: true,
  }));

/** The lines a compose file needs for a server that runs in a container. */
export const composeLinesOf = (ports: readonly LinkPort[]): string =>
  [
    'ports:',
    ...ports.map(({ port, protocol }) => {
      const both = `${String(port)}:${String(port)}`;

      return `  - "${protocol === 'tcp' ? both : `${both}/${protocol}`}"`;
    }),
  ].join('\n');
