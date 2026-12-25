// The requests the Fractal page makes. A service names the SDK operation and
// its parameters and keeps no state (svelte-data.md).
//
// Fractal is the link between two Prusa Connect servers. A link instance says
// which role this server has, how a node joins, and which nodes have joined.
import type { PrusaConnect } from '@prusa/connect';

/** Every link this server declares, as `list-links` answers. */
export type LinkPage = Awaited<ReturnType<PrusaConnect['listLinks']>>;

/** One link instance: its mode, its enrolment, its key and its nodes. */
export type LinkInstance = NonNullable<LinkPage['items']>[number];

/** One other server on the link, with `alive`, `latency_ms` and `admission`. */
export type LinkNode = NonNullable<LinkInstance['nodes']>[number];

/** Where the link stands between accept, join and leave, and what a person needs for them. */
export type LinkProcedure = NonNullable<LinkInstance['procedure']>;

/** One port a server below has to reach on this one. */
export type LinkPort = NonNullable<LinkProcedure['ports']>[number];

/** What lets other servers connect under this one. */
export type LinkAcceptRequest = Parameters<
  PrusaConnect['acceptLink']
>[0]['body'];

/** What puts this server under another one. */
export type LinkJoinRequest = Parameters<PrusaConnect['joinLink']>[0]['body'];

/** What the server above may do with the printers of this one. */
export type LinkAccessRequest = Parameters<
  PrusaConnect['setLinkAccess']
>[0]['body'];

/** One of the operations of ADR-20261222-34r, with its request. */
export type LinkOperation =
  | { readonly kind: 'accept'; readonly body: LinkAcceptRequest }
  | { readonly kind: 'join'; readonly body: LinkJoinRequest }
  | { readonly kind: 'access'; readonly body: LinkAccessRequest }
  | { readonly kind: 'leave' };

/** What the operations need of the SDK. */
export type LinkSetupClient = Pick<
  PrusaConnect,
  'acceptLink' | 'joinLink' | 'setLinkAccess' | 'leaveLink'
>;

/** The one link the operations set up, whether or not it is there yet. */
export const FRACTAL_LINK = 'fractal';

/** What the link store needs of the SDK, and no more. */
export type LinkClient = Pick<
  PrusaConnect,
  | 'listLinks'
  | 'getLink'
  | 'approveLinkNode'
  | 'rejectLinkNode'
  | 'revokeLinkNode'
  | 'checkAccess'
>;

/** What a person may do to every link of this server. */
export interface LinkAccess {
  /** Add a link, and change what it is set to. */
  readonly configure: boolean;
  /** Run accept, join, access and leave. */
  readonly connect: boolean;
  /** Approve, reject and remove a server below. */
  readonly operate: boolean;
}

/** What a person decides about one server directly below. */
export type NodeDecision = 'approve' | 'reject' | 'revoke';

/** A node this server has admitted, against one still waiting for a decision. */
export const NODE_PENDING = 'pending';

/** Every link instance this caller may see. */
export const readLinks = (client: LinkClient): Promise<LinkPage> =>
  client.listLinks();

/** One link instance by the name it was declared under. */
export const readLink = (
  client: LinkClient,
  name: string,
): Promise<LinkInstance> => client.getLink({ path: { name } });

const DECISIONS = {
  approve: 'approveLinkNode',
  reject: 'rejectLinkNode',
  revoke: 'revokeLinkNode',
} as const;

/**
 * Carries out one decision. The answer is the whole link instance again, so
 * the store replaces its row from the answer instead of reading the list.
 * `publicKey` is the key a person compared: the server approves no other.
 */
export const decideNode = (
  client: LinkClient,
  decision: NodeDecision,
  name: string,
  nodeId: string,
  publicKey?: string,
): Promise<LinkInstance> => {
  const path = { name, id: nodeId };
  if (decision === 'approve' && publicKey !== undefined) {
    return client.approveLinkNode({ path, body: { public_key: publicKey } });
  }

  return client[DECISIONS[decision]]({ path });
};

/**
 * Carries out one operation. With `dryRun` the server makes every check and
 * changes nothing. The answer is the whole link either way.
 */
export const operateLink = (
  client: LinkSetupClient,
  operation: LinkOperation,
  dryRun: boolean,
  signal?: AbortSignal,
): Promise<LinkInstance> => {
  const request = { path: { name: FRACTAL_LINK }, query: { dry_run: dryRun } };
  switch (operation.kind) {
    case 'accept':
      return client.acceptLink({ ...request, body: operation.body }, signal);
    case 'join':
      return client.joinLink({ ...request, body: operation.body }, signal);
    case 'access':
      return client.setLinkAccess({ ...request, body: operation.body }, signal);
    case 'leave':
      return client.leaveLink(request, signal);
  }
};

// The rights of the operations are more than one access check can ask for, so
// the link says whether this caller has them. It answers so before the
// extension is installed too. A caller who may not read it has none.
const mayConnect = async (client: LinkClient): Promise<boolean> => {
  try {
    const link = await readLink(client, FRACTAL_LINK);

    return link.procedure?.may_configure === true;
  } catch {
    return false;
  }
};

/** What this caller may do to the links of this server. */
export const readLinkAccess = async (
  client: LinkClient,
): Promise<LinkAccess> => {
  const may = async (action: string): Promise<boolean> =>
    (
      await client.checkAccess({
        body: { object_type: 'resource_kind', object_id: 'link', action },
      })
    ).allowed;
  const [configure, operate, connect] = await Promise.all([
    may('configure_resource'),
    may('operate_resource'),
    mayConnect(client),
  ]);

  return { configure, connect, operate };
};
