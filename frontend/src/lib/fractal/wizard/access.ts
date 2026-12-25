// What a person lets the server above do, and the members of the request that
// say it (ADR-20261222-34r rules 24 and 30).
import type { LinkAccessRequest } from '@prusa/connect-ui/data';

import { MAX_PRINTERS } from './printers';

export type ParentAccess = LinkAccessRequest['parent_access'];

export interface AccessDraft {
  access: ParentAccess;
  /** The printers the server above may control, by id. */
  devices: string[];
}

/** Whether the person selected the printers their choice needs. */
export const accessReady = ({ access, devices }: AccessDraft): boolean =>
  access !== 'selected' ||
  (devices.length > 0 && devices.length <= MAX_PRINTERS);

export const accessOf = ({
  access,
  devices,
}: AccessDraft): LinkAccessRequest => ({
  parent_access: access,
  ...(access === 'selected' ? { devices: [...devices] } : {}),
});
