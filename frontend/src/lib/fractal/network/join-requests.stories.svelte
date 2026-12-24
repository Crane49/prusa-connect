<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import { appContext } from '../../../test/app-context';
  import {
    fractalAnswers,
    IN_A_DAY,
    linkOf,
    nodeOf,
  } from '../../../test/fractal-samples';
  import { problem } from '../../../test/stub';
  import JoinRequests from './join-requests.svelte';
  import { networkOf } from './network';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Join Requests',
    component: JoinRequests,
  });

  const waiting = (count: number) =>
    networkOf(
      linkOf({
        nodes: Array.from({ length: count }, (_, at) =>
          nodeOf(`branch-${String(at + 1)}`, {
            admission: 'pending',
            alive: false,
            expires_at: IN_A_DAY,
          }),
        ),
      }),
      undefined,
    ).self.children;

  const read = () => {
    const { link } = appContext(fractalAnswers());
    void link.load();

    return link;
  };
  const refused = () => {
    const { link } = appContext({
      ...fractalAnswers(),
      'POST /api/v1/links/fractal/nodes/branch-1/approve': problem(
        409,
        'core.resource/LINK_REQUEST_CHANGED',
      ),
    });
    void link.load().then(() => link.approve('branch-1'));

    return link;
  };
</script>

<Story name="One Server" asChild>
  <JoinRequests servers={waiting(1)} link={read()} shownElsewhere={undefined} />
</Story>

<Story name="Many Servers" asChild>
  <JoinRequests
    servers={waiting(120)}
    link={read()}
    shownElsewhere={undefined}
  />
</Story>

<Story name="Refused" asChild>
  <JoinRequests
    servers={waiting(2)}
    link={refused()}
    shownElsewhere={undefined}
  />
</Story>
