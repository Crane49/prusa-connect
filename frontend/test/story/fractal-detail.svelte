<!-- The panel of one server of a sample network, over real stores. -->
<script lang="ts">
  import { Link, type LinkInstance } from '@prusa/connect-ui/data';
  import { bind } from 'fractal-client';
  import { untrack } from 'svelte';

  import type { NetworkActions } from '../../src/lib/fractal/network/actions';
  import {
    networkOf,
    type NodeReading,
  } from '../../src/lib/fractal/network/network';
  import { printersByServerOf } from '../../src/lib/fractal/network/printers';
  import ServerDetail from '../../src/lib/fractal/network/server-detail.svelte';
  import { FractalInterfaces } from '../../src/lib/stores/fractal-network.svelte';
  import {
    devicesOf,
    fractalAnswers,
    linkOf,
    NODES,
    NOW,
  } from '../../src/test/fractal-samples';
  import { stubClient } from '../../src/test/stub';

  let {
    server,
    link: reading = linkOf(),
    nodes = NODES,
    allowed = true,
    actions,
  }: {
    /** The key of the server. */
    server: string;
    link?: LinkInstance;
    nodes?: NodeReading;
    allowed?: boolean;
    actions?: NetworkActions;
  } = $props();

  const { client } = stubClient(
    untrack(() => fractalAnswers({ link: reading, allowed })),
  );
  const link = new Link(client);
  void link.load();
  void link.readAccess();
  const interfaces = new FractalInterfaces(bind(client));

  const network = $derived(networkOf(reading, nodes));
  const shown = $derived(network.servers.get(server));
</script>

{#if shown}
  <ServerDetail
    {network}
    server={shown}
    {link}
    {reading}
    {interfaces}
    printers={printersByServerOf(devicesOf(nodes))}
    now={NOW}
    documentation="https://docs.example/"
    printersHref={() => '/printers'}
    {actions}
  />
{/if}
