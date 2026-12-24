<!--
  Approve or reject a server that asks to join (ADR-20261222-ayn rule 19). The
  list at the top of the page and the panel of the server draw the same two
  buttons, and both ask before they act.
-->
<script lang="ts">
  import type { Link } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Button, ConfirmDialog } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import Fingerprint from '../fingerprint.svelte';
  import { restoreFocus } from '../focus';
  import type { NetworkServer } from './network';
  import { nameOf } from './words';

  const {
    server,
    link,
    ondecided,
  }: {
    server: NetworkServer;
    link: Link;
    /** Called once this server took the decision. */
    ondecided?: (() => void) | undefined;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network';

  const name = $derived(nameOf(server));
  // The dialog keeps the fingerprint it opened with, because the page reads
  // the link again behind it. The server refuses when that key is not current.
  let fingerprint = $state<string>();
  const deciding = $derived(link.deciding(server.name));

  let buttons = $state<HTMLElement>();
  const decide = async (act: 'approve' | 'reject'): Promise<void> => {
    const decided =
      act === 'approve'
        ? link.approve(server.name, fingerprint)
        : link.reject(server.name);
    if (await decided) {
      ondecided?.();

      return;
    }
    await restoreFocus(() =>
      buttons?.querySelector<HTMLElement>(`[data-decision="${act}"]`),
    );
  };
</script>

<div bind:this={buttons} class="flex flex-wrap gap-2" data-part="decision">
  <ConfirmDialog
    variant="confirm"
    title={t(`${KEY}.approve.title`, { name })}
    description={fingerprint === undefined
      ? t(`${KEY}.approve.noKey`)
      : t(`${KEY}.approve.note`, {
          name,
          page: t(`${KEY}.wizard.join.title`),
          step: t(`${KEY}.wizard.join.step.approval`),
        })}
    confirmLabel={t(`${KEY}.approve`)}
    onOpenChange={(open) => {
      if (open) fingerprint = server.node?.public_key;
    }}
    onConfirm={() => void decide('approve')}
  >
    {#snippet trigger({ props })}
      <Button
        {...props}
        size="sm"
        data-decision="approve"
        pending={deciding === 'approve'}
        disabled={deciding !== undefined}
      >
        {t(`${KEY}.approve`)}
      </Button>
    {/snippet}
    {#if fingerprint !== undefined}
      <Fingerprint server={name} value={fingerprint} />
    {/if}
  </ConfirmDialog>
  <ConfirmDialog
    title={t(`${KEY}.reject.title`, { name })}
    description={t(`${KEY}.reject.note`, { name })}
    confirmLabel={t(`${KEY}.reject`)}
    onConfirm={() => void decide('reject')}
  >
    {#snippet trigger({ props })}
      <Button
        {...props}
        size="sm"
        variant="secondary"
        data-decision="reject"
        pending={deciding === 'reject'}
        disabled={deciding !== undefined}
      >
        {t(`${KEY}.reject`)}
      </Button>
    {/snippet}
  </ConfirmDialog>
</div>
