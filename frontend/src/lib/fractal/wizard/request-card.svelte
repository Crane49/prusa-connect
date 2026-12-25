<!--
  One server that asks to connect under this one: its name, the fingerprint a
  person compares, and the decision (ADR-20261222-ayn rule 19).
-->
<script lang="ts">
  import CheckIcon from '@lucide/svelte/icons/check';
  import XIcon from '@lucide/svelte/icons/x';
  import type { Link, LinkNode } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    Button,
    ConfirmDialog,
    FaultAlert,
  } from '@prusa/connect-ui/primitives';

  import { untrack } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import Fingerprint from '../fingerprint.svelte';
  import { restoreFocus } from '../focus';
  import { requestExpiryText } from '../request-expiry';
  import { setupFaultTextOf } from './setup-fault';

  const {
    link,
    server,
    onreject,
    ondecided,
  }: {
    link: Link;
    server: LinkNode;
    /** Called as the person turns the server away. */
    onreject: () => void;
    /** Called once this server took the decision. */
    ondecided: () => void;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const NETWORK = 'app.fractal.network';
  const KEY = `${NETWORK}.wizard.accept.approve`;

  const deciding = $derived(link.deciding(server.id));
  const expiry = $derived(requestExpiryText(server));
  const refusal = $derived(link.refusalOf(server.id));

  // The key this card first showed. Approve sends it, so a key that changed
  // while the person compared is refused. They then compare the new one.
  let compared = $state(untrack(() => server.public_key));

  let card = $state<HTMLElement>();
  const decide = async (act: 'approve' | 'reject'): Promise<void> => {
    if (act === 'reject') onreject();
    const decided =
      act === 'approve'
        ? link.approve(server.id, compared ?? server.public_key)
        : link.reject(server.id);
    if (await decided) {
      ondecided();

      return;
    }
    compared = server.public_key;
    await restoreFocus(() =>
      card?.querySelector<HTMLElement>(`[data-decision="${act}"]`),
    );
  };
</script>

<div
  bind:this={card}
  class="@container/request flex flex-col gap-4 rounded-md border border-border p-4"
  data-part="request"
  data-server={server.id}
>
  <h3 class="text-base font-semibold wrap-anywhere">{server.id}</h3>
  {#if server.public_key === undefined}
    <Alert variant="warning">
      <AlertDescription>{t(`${NETWORK}.approve.noKey`)}</AlertDescription>
    </Alert>
  {:else}
    <p class="text-sm text-muted-foreground">
      {t(`${KEY}.compare`, {
        server: server.id,
        step: t(`${NETWORK}.wizard.join.step.approval`),
      })}
    </p>
    <Fingerprint server={server.id} value={server.public_key} />
  {/if}
  {#if expiry !== undefined}
    <p class="text-sm text-muted-foreground">{expiry}</p>
  {/if}

  {#if link.access.operate}
    <div class="flex flex-wrap gap-2">
      <Button
        size="lg"
        class="flex-1 basis-40 @lg/request:flex-none"
        aria-label={t(`${KEY}.approveNamed`, { server: server.id })}
        pending={deciding === 'approve'}
        disabled={deciding !== undefined}
        data-decision="approve"
        onclick={() => void decide('approve')}
      >
        <CheckIcon aria-hidden="true" />
        {t(`${NETWORK}.approve`)}
      </Button>
      <ConfirmDialog
        title={t(`${KEY}.reject.title`, { server: server.id })}
        description={t(`${NETWORK}.reject.note`, { name: server.id })}
        confirmLabel={t(`${NETWORK}.reject`)}
        onConfirm={() => void decide('reject')}
      >
        {#snippet trigger({ props })}
          <Button
            {...props}
            variant="secondary"
            size="lg"
            class="flex-1 basis-40 @lg/request:flex-none"
            aria-label={t(`${KEY}.rejectNamed`, { server: server.id })}
            pending={deciding === 'reject'}
            disabled={deciding !== undefined}
            data-decision="reject"
          >
            <XIcon aria-hidden="true" />
            {t(`${NETWORK}.reject`)}
          </Button>
        {/snippet}
      </ConfirmDialog>
    </div>
  {:else}
    <p class="text-sm text-muted-foreground">{t(`${NETWORK}.waiting.note`)}</p>
  {/if}

  <FaultAlert
    folded
    fault={refusal === undefined ? undefined : setupFaultTextOf(refusal)}
  />
</div>
