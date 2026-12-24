<!-- The Fractal page over the stores of the app (ADR-20261222-ayn). -->
<script lang="ts">
  import { NetworkPage, NetworkView } from '../fractal/network';
  import {
    fractalHref,
    type FractalView,
    fractalViewOf,
    printersFilteredHref,
  } from '../routes';
  import type { AppContext } from '../screens';

  let { ctx }: { ctx: AppContext } = $props();

  const view = new NetworkView();

  const link = $derived(ctx.link);
  const nodes = $derived(ctx.fractalNetwork);

  $effect(() => {
    void link.load();
    void link.readAccess();

    return link.listen();
  });

  // The routes of the module answer only while the link runs.
  const running = $derived(link.running);
  $effect(() => (running ? nodes.listen() : undefined));
</script>

<NetworkPage
  {link}
  {nodes}
  interfaces={ctx.fractalInterfaces}
  {view}
  devices={ctx.fleet.loaded ? ctx.fleet.devices : undefined}
  documentation={ctx.settings.documentation}
  bind:shown={
    () => fractalViewOf(ctx.search),
    (next: FractalView) => {
      ctx.go(fractalHref(next), { replace: true });
    }
  }
  printersHref={(server) =>
    printersFilteredHref({ servers: server === undefined ? [] : [server] })}
/>
