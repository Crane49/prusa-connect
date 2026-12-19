/**
 * The servers of a path as one line, from this server's side down. A server
 * name is a name in every language, so the joint is the only mark added.
 */
export const sourcePathText = (path: readonly string[]): string =>
  path.join(' › ');
