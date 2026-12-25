<!-- The page of the wizard that connects this server to a server above. -->
<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import { failed, pending, refused } from '../../../test/story/api';
  import AppAt from '../../../test/story/app-at.svelte';
  import { fractalAnswers, setupLinkOf } from '../../test/fractal-samples';
  import { json } from '../../test/stub';
  import { PATHS } from '../routes';

  const { Story } = defineMeta({ title: 'Screens/Fractal Join' });

  const LINKS = 'GET /api/v1/links';
  const link = setupLinkOf();
</script>

<Story name="Loading" asChild>
  <AppAt path={PATHS.fractalJoin} overrides={{ [LINKS]: pending }} />
</Story>

<Story name="Failed" asChild>
  <AppAt path={PATHS.fractalJoin} overrides={{ [LINKS]: failed() }} />
</Story>

<Story name="Refused" asChild>
  <AppAt path={PATHS.fractalJoin} overrides={{ [LINKS]: refused() }} />
</Story>

<!-- The person sees the network and may not change it. -->
<Story name="Not Allowed" asChild>
  <AppAt
    path={PATHS.fractalJoin}
    overrides={fractalAnswers({ link, allowed: false })}
  />
</Story>

<!-- The server has no link yet, so the wizard installs what it needs. -->
<Story name="First Step" asChild>
  <AppAt
    path={PATHS.fractalJoin}
    overrides={{
      ...fractalAnswers({ link }),
      [LINKS]: json(200, { items: [] }),
    }}
  />
</Story>

<!-- A reload comes back to the request. -->
<Story name="Waiting For Approval" asChild>
  <AppAt
    path={PATHS.fractalJoin}
    overrides={fractalAnswers({
      link: setupLinkOf(
        { step: 'waiting_for_approval', refusal: 'waiting' },
        {
          uplink: {
            state: 'denied',
            address: 'tls://hq.example.com:4222',
          },
        },
      ),
    })}
  />
</Story>
