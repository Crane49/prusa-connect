<!--
  Connects this server under another one (ADR-20261222-ayn rules 24, 26 and
  27). After the request it follows the state of the link until the server
  above approves, and a reload comes back to the same place.
-->
<script lang="ts">
  import type { Fleet } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Button,
    ConfirmDialog,
    StepWizard,
    toast,
  } from '@prusa/connect-ui/primitives';
  import { onDestroy, onMount, untrack } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import { PATHS } from '../../routes';
  import { linkFaultOf, wantsOtherName } from '../network/uplink-fault';
  import JoinAccess from './join-access.svelte';
  import JoinApproval from './join-approval.svelte';
  import JoinConnected from './join-connected.svelte';
  import JoinFingerprint from './join-fingerprint.svelte';
  import { JOIN_STEPS, type JoinFlow } from './join-flow.svelte';
  import JoinServer from './join-server.svelte';
  import { moveStep } from './move';
  import NextButton from './next-button.svelte';
  import SetupState from './setup-state.svelte';

  const {
    begin,
    fleet,
    oncancelled,
    renames = false,
    helpAfterMs = 60_000,
  }: {
    begin: () => JoinFlow;
    fleet: Pick<Fleet, 'devices' | 'loaded' | 'error' | 'load'>;
    /** Called once this server stopped asking. */
    oncancelled: () => void;
    /** The person came to give this server another name. */
    renames?: boolean;
    helpAfterMs?: number;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const NETWORK = 'app.fractal.network';
  const KEY = `${NETWORK}.wizard`;
  const formId = $props.id();

  const flow = untrack(() => begin());
  let heading = $state<HTMLElement>();
  let cancelling = $state(false);

  const failed = $derived(
    flow.outcome === 'refused' || flow.outcome === 'unreachable',
  );
  const asked = $derived(
    flow.outcome === 'waiting_for_approval' ? 'waiting' : 'joining',
  );
  const title = $derived.by(() => {
    switch (flow.step) {
      case 'access':
        return t(`${KEY}.access.question`, { above: flow.address });
      case 'approval':
        return t(`${KEY}.join.approval.${failed ? 'failed' : asked}.title`);
      default:
        return t(`${KEY}.join.${flow.step}.title`);
    }
  });
  const lead = $derived.by(() => {
    // The server may have changed already, and the lead says what it will do.
    if (flow.setup.unanswered) return undefined;
    if (flow.step === 'approval') {
      return failed
        ? undefined
        : t(`${KEY}.join.approval.lead`, { address: flow.address });
    }
    // Without a fingerprint the step says why there is nothing to compare.
    if (
      flow.step === 'fingerprint' &&
      (flow.uncompared !== undefined || flow.fingerprint === undefined)
    ) {
      return undefined;
    }

    return t(`${KEY}.join.${flow.step}.lead`, { page: t('app.nav.fractal') });
  });

  const move = (act: () => void | Promise<void>): Promise<void> =>
    moveStep({ step: () => flow.step, heading: () => heading }, act);
  const next = (): void => {
    void move(() => flow.next());
  };
  const focusName = (): void => {
    heading
      ?.closest('[data-part="step-card"]')
      ?.querySelector<HTMLElement>('[data-field="name"]')
      ?.focus();
  };
  const otherName = $derived(wantsOtherName(linkFaultOf(flow.link)));
  const restart = async (): Promise<void> => {
    const naming = otherName;
    await move(() => {
      flow.restart();
    });
    if (naming) focusName();
  };
  onMount(() => {
    if (renames) focusName();
    // A reload comes back to the step it left, after the same check.
    void move(() => flow.resume());
  });
  $effect(() => {
    flow.keep();
  });

  const cancel = async (): Promise<void> => {
    cancelling = false;
    if (!(await flow.cancel())) return;
    toast.success(t(`${KEY}.join.cancel.done`));
    oncancelled();
  };

  // The server finishes an operation that runs. Only the check is dropped.
  onDestroy(() => {
    flow.close();
  });
</script>

{#snippet leading()}
  <Button
    variant="ghost"
    disabled={flow.setup.busy}
    onclick={() => {
      cancelling = true;
    }}
  >
    {t(`${KEY}.join.cancel`)}
  </Button>
{/snippet}

{#snippet actions()}
  {#if flow.step === 'server'}
    <NextButton
      setup={flow.setup}
      label={t(`${KEY}.next`)}
      againLabel={t(`${KEY}.checkAgain`)}
      disabled={!flow.canContinue}
      form={formId}
    />
  {:else if flow.step === 'fingerprint'}
    <NextButton
      setup={flow.setup}
      label={t(`${KEY}.next`)}
      disabled={!flow.canContinue}
      onnext={next}
    />
  {:else if flow.step === 'access'}
    <NextButton
      setup={flow.setup}
      label={t(`${KEY}.join.finish`)}
      disabled={!flow.canContinue}
      onnext={next}
    />
  {:else if failed}
    <Button disabled={flow.setup.busy} onclick={() => void restart()}>
      {t(otherName ? `${NETWORK}.changeName` : `${KEY}.change`)}
    </Button>
  {:else}
    <Button variant={flow.step === 'connected' ? 'default' : 'secondary'}>
      {#snippet child({ props })}
        <a {...props} href={PATHS.fractal}>{t(`${KEY}.join.show`)}</a>
      {/snippet}
    </Button>
  {/if}
{/snippet}

<StepWizard
  label={t(`${KEY}.join.steps.label`)}
  steps={JOIN_STEPS.map((id) => ({
    id,
    label: t(`${KEY}.join.step.${id}`),
    description: t(`${KEY}.join.step.${id}.caption`),
  }))}
  current={flow.step}
  finished={flow.step === 'connected'}
  {title}
  {lead}
  bind:heading
  onback={flow.step === 'fingerprint' || flow.step === 'access'
    ? () =>
        void move(() => {
          flow.back();
        })
    : undefined}
  backDisabled={flow.setup.running}
  leading={flow.step === 'approval' ? leading : undefined}
  {actions}
>
  <!-- The server checks what was entered when the check began. -->
  {#if flow.step === 'server'}
    <form
      id={formId}
      class="flex flex-col gap-4"
      inert={flow.setup.busy}
      onsubmit={(event: SubmitEvent) => {
        event.preventDefault();
        next();
      }}
    >
      <JoinServer {flow} />
    </form>
  {:else if flow.step === 'fingerprint'}
    <JoinFingerprint {flow} />
  {:else if flow.step === 'access'}
    <div class="flex flex-col gap-4" inert={flow.setup.busy}>
      <JoinAccess {flow} {fleet} />
    </div>
  {:else if flow.step === 'approval'}
    <JoinApproval {flow} {helpAfterMs} />
  {:else}
    <JoinConnected {flow} />
  {/if}
  {#if flow.step === 'approval'}
    <SetupState
      setup={flow.setup}
      checking={t(`${KEY}.leave.checking`)}
      running={t(`${KEY}.join.cancel.running`)}
    />
  {:else if flow.step !== 'connected'}
    <SetupState
      setup={flow.setup}
      checking={t(`${KEY}.join.checking`, { address: flow.address })}
      running={t(`${KEY}.join.running`)}
      hidden={flow.step === 'fingerprint' ? ['found'] : []}
      above={flow.address}
      marks={flow.step === 'server'
        ? ['address', 'name', 'messages_port', 'files_port']
        : []}
    />
  {/if}
</StepWizard>

<ConfirmDialog
  bind:open={cancelling}
  title={t(`${KEY}.join.cancel.title`)}
  description={t(`${KEY}.join.cancel.note`, { address: flow.address })}
  confirmLabel={t(`${KEY}.join.cancel`)}
  cancelLabel={t(`${KEY}.join.cancel.keep`)}
  onConfirm={() => void cancel()}
/>
