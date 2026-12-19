// The requests behind per-printer access: the grants written on one printer,
// the grants written for one person, and the writes that change them.
import type { PrusaConnect } from '@prusa/connect';

import type { AccessStep } from '../../domain/printer-access';

/** One grant as the server spells it: `device:<id>`, a relation, `user:<id>`. */
export type Grant = NonNullable<
  Awaited<ReturnType<PrusaConnect['listGrants']>>['items']
>[number];

/** What the grants store needs of the SDK. */
export type GrantsClient = Pick<
  PrusaConnect,
  'listGrants' | 'listSubjectDirectGrants' | 'writeGrant' | 'withdrawGrant'
>;

/** Every grant written on one printer. Only its administrator may read them. */
export const readDeviceGrants = async (
  client: GrantsClient,
  deviceId: string,
  signal?: AbortSignal,
): Promise<readonly Grant[]> =>
  (
    await client.listGrants(
      { path: { object_type: 'device', object_id: deviceId } },
      signal,
    )
  ).items ?? [];

/** Every grant written on a printer for one subject, on printers the caller administers. */
export const readSubjectGrants = async (
  client: GrantsClient,
  subject: string,
  signal?: AbortSignal,
): Promise<readonly Grant[]> =>
  (await client.listSubjectDirectGrants({ path: { subject } }, signal)).items ??
  [];

/**
 * Runs the steps in order and stops at the first refusal, which it throws.
 * The order is the plan's: writes before withdrawals.
 */
export const applyAccessSteps = async (
  client: GrantsClient,
  deviceId: string,
  subject: string,
  steps: readonly AccessStep[],
): Promise<void> => {
  const path = { object_type: 'device' as const, object_id: deviceId };
  for (const step of steps) {
    if (step.op === 'write') {
      await client.writeGrant({
        path,
        body: { relation: step.relation, subject },
      });
    } else {
      await client.withdrawGrant({
        path,
        query: { relation: step.relation, subject },
      });
    }
  }
};

/** The resource kind whose viewers may read this server's storage. */
const STORAGE_KIND = 'storage';

/**
 * Lets a server above control one printer, or stops it. On writes operator on
 * the printer and viewer on the storage, which a print from above reads its
 * file through. Off withdraws the operator, and the storage viewer only once
 * no other printer still lets that server in.
 */
export const applyNodeControl = async (
  client: GrantsClient,
  deviceId: string,
  subject: string,
  on: boolean,
): Promise<void> => {
  const device = { object_type: 'device' as const, object_id: deviceId };
  const storage = {
    object_type: 'resource_kind' as const,
    object_id: STORAGE_KIND,
  };
  if (on) {
    await client.writeGrant({
      path: device,
      body: { relation: 'operator', subject },
    });
    await client.writeGrant({
      path: storage,
      body: { relation: 'viewer', subject },
    });

    return;
  }

  await client.withdrawGrant({
    path: device,
    query: { relation: 'operator', subject },
  });
  const left = await readSubjectGrants(client, subject);
  if (left.some((grant) => grant.relation === 'operator')) return;
  await client.withdrawGrant({
    path: storage,
    query: { relation: 'viewer', subject },
  });
};
