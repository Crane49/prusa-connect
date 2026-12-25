<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import { linkOf, nodeOf, NODES } from '../../../test/fractal-samples';
  import ConnectionBadge from './connection-badge.svelte';
  import { networkOf } from './network';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Connection Badge',
    component: ConnectionBadge,
  });

  const network = networkOf(
    linkOf({
      nodes: [
        ...(linkOf().nodes ?? []),
        nodeOf('plzen', { admission: 'revoked', alive: false }),
      ],
    }),
    {
      node: NODES.node,
      items: [
        ...NODES.items,
        {
          path: 'hq/brno/workshop/bench',
          kind: 'server',
          connected: false,
          interfaces: 1,
          stale: 1,
        },
      ],
    },
  );
  const servers = [...network.servers.values()];
</script>

<!-- Every state, with the name of the server beside it. -->
<Story name="Every State" asChild>
  <ul class="flex flex-col gap-2">
    {#each servers as server (server.key)}
      <li class="flex items-center gap-2 text-sm">
        <ConnectionBadge {server} />
        {server.place}
      </li>
    {/each}
  </ul>
</Story>
