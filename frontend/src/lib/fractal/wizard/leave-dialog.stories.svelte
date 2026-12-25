<!-- Disconnecting this server from the server above. -->
<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import WizardStory from '../../../../test/story/fractal-wizard.svelte';
  import {
    linkOf,
    setupLinkOf,
    refusedAs,
  } from '../../../test/fractal-samples';
  import { json, problem } from '../../../test/stub';
  import LeaveDialog from './leave-dialog.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Leave Dialog',
    component: LeaveDialog,
  });

  const link = linkOf({ nodes: [] });
</script>

<Story name="Allowed" asChild>
  <WizardStory act="leave" {link} answer={json(200, setupLinkOf())} />
</Story>

<Story name="Checking" asChild>
  <WizardStory act="leave" {link} answer={() => new Promise(() => undefined)} />
</Story>

<Story name="While It Waits" asChild>
  <WizardStory
    act="leave"
    link={linkOf({
      node_path: '',
      nodes: [],
      procedure: refusedAs('waiting'),
      uplink: {
        state: 'denied',
        address: 'nats://hq.example:4222',
      },
    })}
    answer={json(200, setupLinkOf())}
  />
</Story>

<Story name="Servers Below" asChild>
  <WizardStory
    act="leave"
    link={linkOf()}
    answer={problem(409, 'core.resource/LINK_HAS_SERVERS_BELOW', {
      servers: 'lab, workshop',
    })}
  />
</Story>
