<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import {
    acceptedLinkOf,
    linkOf,
    nodeOf,
    refusedAs,
  } from '../../../test/fractal-samples';
  import DetailStory from '../../../../test/story/fractal-detail.svelte';
  import ServerDetail from './server-detail.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Server Detail',
    component: ServerDetail,
  });
</script>

<Story name="This Server" asChild><DetailStory server="." /></Story>

<!-- The wizard hands the acts in. -->
<Story name="This Server With Its Acts" asChild>
  <DetailStory
    server="."
    actions={{
      onJoin: () => undefined,
      onAccept: () => undefined,
      onDisconnect: () => undefined,
      onChangeAccess: () => undefined,
    }}
  />
</Story>

<Story name="Accepts Other Servers" asChild>
  <DetailStory
    server="."
    link={{ ...acceptedLinkOf(), nodes: [nodeOf('lab')] }}
    actions={{ onJoin: () => undefined, onChangeSettings: () => undefined }}
  />
</Story>

<Story name="This Server With The Connection Above Lost" asChild>
  <DetailStory
    server="."
    link={linkOf({
      procedure: refusedAs('collision'),
      uplink: {
        state: 'denied',
        address: 'nats://hq.example:4222',
        fault_code: 'com.prusa.fractal/NODE_ID_IN_USE',
        reason: 'node id in use',
      },
    })}
  />
</Story>

<Story name="This Server Waits For Approval" asChild>
  <DetailStory
    server="."
    link={linkOf({
      node_path: '',
      nodes: [],
      procedure: refusedAs('waiting'),
      uplink: {
        state: 'denied',
        address: 'nats://hq.example:4222',
      },
    })}
    actions={{ onJoin: () => undefined, onDisconnect: () => undefined }}
  />
</Story>

<Story name="Connected" asChild><DetailStory server="lab" /></Story>

<Story name="Connection Lost" asChild><DetailStory server="workshop" /></Story>

<Story name="Waiting For Approval" asChild><DetailStory server="zlin" /></Story>

<Story name="Removed" asChild>
  <DetailStory
    server="plzen"
    link={linkOf({
      nodes: [nodeOf('plzen', { admission: 'revoked', alive: false })],
    })}
  />
</Story>

<Story name="Further Below" asChild><DetailStory server="lab/desk" /></Story>

<!-- The panel reads the interfaces to say how old the data is. -->
<Story name="Further Below And Lost" asChild>
  <DetailStory server="lab/shelf" />
</Story>

<Story name="Reports Nothing Itself" asChild>
  <DetailStory
    server="lab/hub"
    nodes={{
      node: 'hq/brno',
      items: [
        {
          path: 'hq/brno/lab/hub',
          kind: 'server',
          connected: false,
          interfaces: 0,
          stale: 0,
        },
      ],
    }}
  />
</Story>

<Story name="Refused By The Server Above" asChild>
  <DetailStory
    server=".."
    link={linkOf({
      procedure: refusedAs('removed'),
      uplink: {
        state: 'denied',
        address: 'nats://hq.example:4222',
        reason: 'the node was revoked',
      },
    })}
    actions={{ onChangeName: () => undefined }}
  />
</Story>

<Story name="Read Only" asChild>
  <DetailStory server="lab" allowed={false} />
</Story>
