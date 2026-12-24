<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import {
    LARGE_LINK,
    largeNodes,
    linkOf,
    NODES,
    NOW,
  } from '../../../test/fractal-samples';
  import { networkOf } from './network';
  import NetworkTree from './network-tree.svelte';
  import { NetworkView } from './network-view.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Network Tree',
    component: NetworkTree,
  });

  const small = networkOf(linkOf(), NODES);
  const large = networkOf(LARGE_LINK, largeNodes());

  const viewOf = (prepare: (view: NetworkView) => void): NetworkView => {
    const view = new NetworkView();
    prepare(view);

    return view;
  };
</script>

<Story name="Closed Rows" asChild>
  <NetworkTree
    network={small}
    printers={undefined}
    view={new NetworkView()}
    now={NOW}
  />
</Story>

<Story name="Selected Further Below" asChild>
  <NetworkTree
    network={small}
    printers={undefined}
    view={viewOf((view) => {
      view.toggle('lab');
      view.select('lab/desk');
    })}
    now={NOW}
  />
</Story>

<Story name="Two Hundred Open Rows" asChild>
  <NetworkTree
    network={large}
    printers={undefined}
    view={viewOf((view) => {
      view.toggle('brno');
    })}
    now={NOW}
  />
</Story>

<Story name="Only Problems" asChild>
  <NetworkTree
    network={large}
    printers={undefined}
    view={viewOf((view) => {
      view.narrow({ problems: true });
    })}
    now={NOW}
  />
</Story>

<Story name="No Match" asChild>
  <NetworkTree
    network={small}
    printers={undefined}
    view={viewOf((view) => {
      view.narrow({ search: 'ostrava' });
    })}
    now={NOW}
  />
</Story>
