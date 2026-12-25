<!--
  What the server said about the last request: that the answer is on its way,
  or why it refused and what to do about it. The advice points at the values
  of the fault, so they are listed under it.

  The control a person pressed cannot keep the focus while the server works, so
  this takes it, and hands it to the refused field afterwards.
-->
<script lang="ts">
  import type { LinkSetup } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    FaultAlert,
    KeyValueList,
    Spinner,
  } from '@prusa/connect-ui/primitives';
  import { tick } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import { fingerprintGroupsOf } from '../fingerprint';
  import { isGone } from '../focus';
  import { aboveNameOf } from './names';
  import {
    fieldLabelOf,
    refusedFieldOf,
    setupFaultTextOf,
  } from './setup-fault';

  const {
    setup,
    checking,
    running,
    hidden = [],
    above,
    marks = [],
  }: {
    setup: LinkSetup;
    /** What the server does while it checks the request. */
    checking: string;
    /** What it does while it carries the request out. */
    running: string;
    /** The values the step around it shows already. */
    hidden?: readonly string[];
    /** What the page calls the other server. */
    above?: string | undefined;
    /** The fields the step marks itself, with what is wrong about them. */
    marks?: readonly string[];
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard.fault';

  const NOT_TRUSTED = 'core.resource/LINK_AUTHORITY_NOT_TRUSTED';
  const PARAMS = [
    'place',
    'servers',
    'found',
    'port',
    'file',
    'folder',
    'reason',
  ] as const;

  const shown = (id: string, value: string): string => {
    // What was found at the address is a fingerprint for this fault alone.
    if (id === 'found' && setup.fault?.code === NOT_TRUSTED) {
      return fingerprintGroupsOf(value).join(' ');
    }
    // The page calls a port by its number, and the fault names what it is for.
    if (id === 'port') {
      return /:(\d+)$/.exec(String(setup.fault?.params.address))?.[1] ?? value;
    }

    return value;
  };

  const field = $derived(refusedFieldOf(setup.fault));
  const marked = $derived(field !== undefined && marks.includes(field));
  const rows = $derived([
    ...(field === undefined
      ? []
      : [
          {
            id: 'field',
            label: t(`${KEY}.field`),
            value: fieldLabelOf(field),
          },
        ]),
    ...PARAMS.flatMap((id) => {
      const value = setup.fault?.params[id];

      return value === undefined || value === '' || hidden.includes(id)
        ? []
        : [{ id, label: t(`${KEY}.${id}`), value: shown(id, String(value)) }];
    }),
  ]);

  let box = $state<HTMLElement>();
  let held = false;
  $effect.pre(() => {
    if (!setup.busy) return;
    const from = document.activeElement;
    void tick().then(() => {
      if (from === document.body || !isGone(from)) return;
      box?.focus();
      held = true;
    });
  });
  $effect(() => {
    if (setup.busy || setup.fault === undefined || !held) return;
    held = false;
    const now = document.activeElement;
    if (now !== box && !isGone(now)) return;
    const refused = box
      ?.closest('[data-part="step-card"]')
      ?.querySelector<HTMLElement>('[aria-invalid="true"]');
    (refused ?? box)?.focus();
  });
</script>

<div
  bind:this={box}
  tabindex="-1"
  class="outline-none empty:hidden"
  data-part="setup-state"
>
  {#if setup.busy}
    <p role="status" class="flex items-center gap-2 text-sm">
      <Spinner />
      {#if setup.looking}
        {t('app.fractal.network.wizard.looking')}
      {:else}
        {setup.running ? running : checking}
      {/if}
    </p>
  {:else if setup.fault !== undefined && !marked}
    <FaultAlert
      folded
      fault={setupFaultTextOf(setup.fault, {
        unanswered: setup.unanswered,
        above: above ?? aboveNameOf(setup.link),
      })}
    >
      {#if rows.length > 0}
        <KeyValueList class="w-full py-1" {rows} />
      {/if}
    </FaultAlert>
  {/if}
</div>
