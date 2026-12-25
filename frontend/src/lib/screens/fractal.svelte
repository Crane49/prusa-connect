<!-- The Fractal page over the stores of the app (ADR-20261222-ayn). -->
<script lang="ts">
  import type { LinkSetup } from '@prusa/connect-ui/data';

  import { mainOf, restoreFocus } from '../fractal/focus';
  import {
    type NetworkActions,
    NetworkPage,
    NetworkView,
  } from '../fractal/network';
  import { AccessDialog, AccessFlow, LeaveDialog } from '../fractal/wizard';
  import {
    fractalChangeHref,
    fractalHref,
    type FractalView,
    fractalViewOf,
    PATHS,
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

  // Which dialog is open, with the state of this one opening.
  let access = $state.raw<AccessFlow>();
  let leave = $state.raw<LinkSetup>();
  const close = (): void => {
    access = undefined;
    leave = undefined;
    void link.load();
    void restoreFocus(mainOf);
  };

  const actions = $derived<NetworkActions>(
    link.access.connect && link.current?.declared_in_file === undefined
      ? {
          onAccept: () => {
            ctx.go(PATHS.fractalAccept);
          },
          onJoin: () => {
            ctx.go(PATHS.fractalJoin);
          },
          onChangeSettings: () => {
            ctx.go(fractalChangeHref(PATHS.fractalAccept));
          },
          onChangeName: () => {
            ctx.go(fractalChangeHref(PATHS.fractalJoin));
          },
          onChangeAccess: () => {
            access = new AccessFlow(ctx.linkSetup());
          },
          onDisconnect: () => {
            leave = ctx.linkSetup();
          },
        }
      : {},
  );
</script>

<NetworkPage
  {link}
  {nodes}
  interfaces={ctx.fractalInterfaces}
  {view}
  devices={ctx.fleet.loaded ? ctx.fleet.devices : undefined}
  documentation={ctx.settings.documentation}
  {actions}
  bind:shown={
    () => fractalViewOf(ctx.search),
    (next: FractalView) => {
      ctx.go(fractalHref(next), { replace: true });
    }
  }
  printersHref={(server) =>
    printersFilteredHref({ servers: server === undefined ? [] : [server] })}
/>

{#if access}
  <AccessDialog flow={access} fleet={ctx.fleet} onclose={close} />
{:else if leave}
  <LeaveDialog
    setup={leave}
    onclose={close}
    onshow={(server: string) => {
      view.select(server);
    }}
  />
{/if}
