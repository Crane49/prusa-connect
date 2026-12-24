import type { LinkSetup } from '@prusa/connect-ui/data';

/** Takes this server out of the network. True once it left. */
export const leaveNetwork = async (setup: LinkSetup): Promise<boolean> => {
  const answer = await setup.run({ kind: 'leave' });

  // The server leaves although its answer got lost.
  return (
    answer !== undefined ||
    (setup.unanswered && setup.link?.procedure?.step === 'not_configured')
  );
};
