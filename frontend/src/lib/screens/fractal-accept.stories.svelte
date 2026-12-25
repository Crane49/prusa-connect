<!-- The page of the wizard that lets other servers connect to this one. -->
<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import { failed, pending, refused } from '../../../test/story/api';
  import AppAt from '../../../test/story/app-at.svelte';
  import {
    acceptedLinkOf,
    fractalAnswers,
    nodeOf,
    setupLinkOf,
  } from '../../test/fractal-samples';
  import { json } from '../../test/stub';
  import { PATHS } from '../routes';

  const { Story } = defineMeta({ title: 'Screens/Fractal Accept' });

  const LINKS = 'GET /api/v1/links';
  const link = setupLinkOf();
</script>

<Story name="Loading" asChild>
  <AppAt path={PATHS.fractalAccept} overrides={{ [LINKS]: pending }} />
</Story>

<Story name="Failed" asChild>
  <AppAt path={PATHS.fractalAccept} overrides={{ [LINKS]: failed() }} />
</Story>

<Story name="Refused" asChild>
  <AppAt path={PATHS.fractalAccept} overrides={{ [LINKS]: refused() }} />
</Story>

<!-- The person sees the network and may not change it. -->
<Story name="Not Allowed" asChild>
  <AppAt
    path={PATHS.fractalAccept}
    overrides={fractalAnswers({ link, allowed: false })}
  />
</Story>

<!-- The server has no link yet, so the wizard installs what it needs. -->
<Story name="First Step" asChild>
  <AppAt
    path={PATHS.fractalAccept}
    overrides={{
      ...fractalAnswers({ link }),
      [LINKS]: json(200, { items: [] }),
    }}
  />
</Story>

<!-- A server that is set up opens on what the other server needs. -->
<Story name="Set Up" asChild>
  <AppAt
    path={PATHS.fractalAccept}
    overrides={fractalAnswers({ link: acceptedLinkOf() })}
  />
</Story>

<Story name="A Server Asks" asChild>
  <AppAt
    path={PATHS.fractalAccept}
    overrides={fractalAnswers({
      link: {
        ...acceptedLinkOf(),
        enrolment: 'explicit',
        nodes: [nodeOf('zlin', { admission: 'pending', alive: false })],
      },
    })}
  />
</Story>
