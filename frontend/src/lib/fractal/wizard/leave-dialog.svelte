<!--
  Disconnects this server from the server above (ADR-20261222-34r rules 20 to
  23). The dry run says first whether the server may leave. The server above
  learns nothing from it, so the first thing said is what a person has to do
  there. A server that still waits takes its request back the same way.
-->
<script lang="ts">
  import { type LinkSetup, uplinkStateOf } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Button, ConfirmDialog, toast } from '@prusa/connect-ui/primitives';
  import { onMount, untrack } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import { leaveNetwork } from './leave';
  import { aboveNameOf, ownNameOf } from './names';
  import SetupState from './setup-state.svelte';

  const {
    setup,
    onclose,
    onshow,
  }: {
    setup: LinkSetup;
    onclose: () => void;
    /** Shows a server below on the page, for the person to remove it. */
    onshow: (server: string) => void;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const WIZARD = 'app.fractal.network.wizard';
  const KEY = `${WIZARD}.leave`;

  const EFFECTS = ['access', 'printing', 'history'] as const;
  const SERVERS_BELOW = 'core.resource/LINK_HAS_SERVERS_BELOW';

  // The names stay while the answer of the server takes the place away.
  const { link } = untrack(() => setup);
  const asking = uplinkStateOf(link) === 'waiting';
  const names = { server: ownNameOf(link), above: aboveNameOf(link) };
  const REQUEST = `${WIZARD}.join.cancel`;

  // Undefined unless servers below keep this one from leaving.
  const below = $derived(
    setup.fault?.code === SERVERS_BELOW
      ? String(setup.fault.params.servers ?? '')
          .split(', ')
          .filter((one) => one !== '')
      : undefined,
  );

  let allowed = $state(false);
  onMount(async () => {
    allowed = (await setup.check({ kind: 'leave' })) !== undefined;
  });

  const close = (): void => {
    setup.dismiss();
    onclose();
  };
  const leave = async (): Promise<void> => {
    if (!allowed || !(await leaveNetwork(setup))) return;
    toast.success(t(asking ? `${REQUEST}.done` : `${KEY}.done`));
    onclose();
  };
</script>

<ConfirmDialog
  bind:open={() => true, () => undefined}
  onOpenChange={(open: boolean) => {
    if (!open && !setup.running) close();
  }}
  title={t(
    below === undefined
      ? `${asking ? REQUEST : KEY}.title`
      : `${KEY}.blocked.title`,
    names,
  )}
  description={t(
    below === undefined
      ? `${asking ? REQUEST : KEY}.note`
      : `${KEY}.blocked.note`,
    { ...names, address: names.above },
  )}
  confirmLabel={below === undefined
    ? t(asking ? REQUEST : `${KEY}.confirm`)
    : undefined}
  cancelLabel={asking ? t(`${REQUEST}.keep`) : undefined}
  confirmDisabled={!allowed || setup.busy}
  onConfirm={() => void leave()}
>
  {#if below === undefined}
    {#if !asking}
      <ul class="flex list-disc flex-col gap-1 ps-5 text-sm">
        {#each EFFECTS as effect (effect)}
          <li>{t(`${KEY}.effect.${effect}`, names)}</li>
        {/each}
      </ul>
    {/if}
    <SetupState
      {setup}
      checking={t(`${KEY}.checking`)}
      running={t(asking ? `${REQUEST}.running` : `${KEY}.running`)}
    />
  {:else}
    <div class="flex flex-wrap gap-2" data-part="servers-below">
      {#each below as server (server)}
        <Button
          variant="secondary"
          onclick={() => {
            close();
            onshow(server);
          }}
        >
          {t(`${KEY}.blocked.show`, { server })}
        </Button>
      {/each}
    </div>
  {/if}
</ConfirmDialog>
