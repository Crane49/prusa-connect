import { t } from '../../i18n';

/**
 * The servers of a path as one line, from this server's side down. A server
 * name is a name in every language, so the joint is the only mark added.
 */
export const sourcePathText = (path: readonly string[]): string =>
  path.join(' › ');

/**
 * A printer's name with the path of the server below that holds it, for a
 * place with room for one line of text only, such as a list of choices. A
 * printer of this server keeps its name alone.
 */
export const nameWithSourcePath = (
  name: string,
  path: readonly string[] | undefined,
): string =>
  path === undefined || path.length === 0
    ? name
    : t('primitives.sourcePath.named', { name, path: sourcePathText(path) });
