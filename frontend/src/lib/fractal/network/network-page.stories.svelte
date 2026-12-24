<!-- The states of the whole page are under Screens/Fractal. These are the
     actions the page draws only when they are handed in, and its map. -->
<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';

  import { appContext } from '../../../test/app-context';
  import { fractalAnswers } from '../../../test/fractal-samples';
  import { json } from '../../../test/stub';
  import type { AppContext } from '../../screens';
  import NetworkPage from './network-page.svelte';
  import { NetworkView } from './network-view.svelte';

  const { Story } = defineMeta({
    title: 'Parts/Fractal/Network Page',
    component: NetworkPage,
  });

  const read = (answers = fractalAnswers()): AppContext => {
    const ctx = appContext(answers);
    void ctx.link.load();
    void ctx.link.readAccess();
    void ctx.fleet.load();
    void ctx.fractalNetwork.load();

    return ctx;
  };
  const nothing = read({
    ...fractalAnswers(),
    'GET /api/v1/links': json(200, { items: [] }),
  });
  const network = read();
</script>

<Story name="Empty With The Wizard" asChild>
  <NetworkPage
    link={nothing.link}
    nodes={nothing.fractalNetwork}
    interfaces={nothing.fractalInterfaces}
    view={new NetworkView()}
    devices={undefined}
    printersHref={() => '/printers'}
    actions={{ onJoin: () => undefined, onAccept: () => undefined }}
  />
</Story>

<Story name="With The Map" asChild>
  <NetworkPage
    link={network.link}
    nodes={network.fractalNetwork}
    interfaces={network.fractalInterfaces}
    view={new NetworkView()}
    devices={network.fleet.devices}
    printersHref={() => '/printers'}
    shown="map"
  />
</Story>
