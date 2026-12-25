<script module lang="ts">
  import { Button } from '@prusa/connect-ui/primitives';
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import {
    devicesOf,
    LARGE_LINK,
    largeNodes,
    linkOf,
    nodeOf,
    NODES,
    NOW,
  } from '../../../test/fractal-samples';
  import { networkOf } from './network';
  import NetworkMap from './network-map.svelte';
  import { NetworkView } from './network-view.svelte';
  import { printersByServerOf } from './printers';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Network Map',
    component: NetworkMap,
  });

  const small = networkOf(linkOf(), NODES);
  const branches = networkOf(
    linkOf({
      nodes: Array.from({ length: 30 }, (_, at) =>
        nodeOf(`branch-${String(at + 1)}`, {
          alive: at % 13 !== 4,
          admission: at === 7 ? 'pending' : 'admitted',
        }),
      ),
    }),
    undefined,
  );
  const lost = networkOf(
    linkOf({
      node_id: 'hq',
      node_path: 'hq',
      uplink: { state: 'not_configured' },
      nodes: Array.from({ length: 400 }, (_, at) =>
        nodeOf(`branch-${String(at + 1)}`, {
          path: `hq/branch-${String(at + 1)}`,
          alive: false,
        }),
      ),
    }),
    undefined,
  );
  const largeReading = largeNodes();
  const large = networkOf(LARGE_LINK, largeReading);
  const calm = networkOf(linkOf({ nodes: [nodeOf('lab')] }), undefined);

  const viewOf = (prepare: (view: NetworkView) => void): NetworkView => {
    const view = new NetworkView();
    prepare(view);

    return view;
  };
  const shared = {
    complete: true,
    now: NOW,
    printers: printersByServerOf(devicesOf(NODES)),
    onOpenGroup: (): void => undefined,
  };
</script>

{#snippet drawer(onclose: () => void)}
  <div class="flex flex-col gap-2 text-sm">
    <p>The panel of the selected server.</p>
    <Button variant="secondary" onclick={onclose}>Close</Button>
  </div>
{/snippet}

<Story name="Small Network" asChild>
  <NetworkMap network={small} view={new NetworkView()} {...shared} />
</Story>

<Story name="Selected With The Panel" asChild>
  <NetworkMap
    network={small}
    view={viewOf((view) => {
      view.select('workshop');
    })}
    {...shared}
    {drawer}
  />
</Story>

<Story name="Printers Not Read Yet" asChild>
  <NetworkMap
    network={small}
    view={new NetworkView()}
    {...shared}
    printers={undefined}
  />
</Story>

<Story name="With A Removed Server" asChild>
  <NetworkMap
    network={networkOf(
      linkOf({
        nodes: [
          nodeOf('lab'),
          nodeOf('plzen', { admission: 'revoked', alive: false }),
        ],
      }),
      undefined,
    )}
    view={new NetworkView()}
    {...shared}
  />
</Story>

<Story name="Only Problems" asChild>
  <NetworkMap
    network={small}
    view={viewOf((view) => {
      view.narrow({ problems: true });
    })}
    {...shared}
  />
</Story>

<Story name="Only Problems With None" asChild>
  <NetworkMap
    network={calm}
    view={viewOf((view) => {
      view.narrow({ problems: true });
    })}
    {...shared}
  />
</Story>

<Story name="Thirty Branches" asChild>
  <NetworkMap network={branches} view={new NetworkView()} {...shared} />
</Story>

<Story name="Four Hundred Connections Lost" asChild>
  <NetworkMap network={lost} view={new NetworkView()} {...shared} />
</Story>

<Story name="Four Hundred Sites With Problems" asChild>
  <NetworkMap
    network={large}
    view={new NetworkView()}
    {...shared}
    printers={printersByServerOf(devicesOf(largeReading))}
  />
</Story>
