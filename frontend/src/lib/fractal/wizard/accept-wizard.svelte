<!--
  Lets other servers connect under this one (ADR-20261222-ayn rules 24 and
  25). It goes on until the first server asks and is approved here.
-->
<script lang="ts">
  import type { Link } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import { Button, StepWizard } from '@prusa/connect-ui/primitives';
  import { onDestroy, onMount, untrack } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import { PATHS } from '../../routes';
  import AcceptApprove from './accept-approve.svelte';
  import AcceptCheck from './accept-check.svelte';
  import AcceptConnect from './accept-connect.svelte';
  import { ACCEPT_STEPS, type AcceptFlow } from './accept-flow.svelte';
  import AcceptServer from './accept-server.svelte';
  import { moveStep } from './move';
  import NextButton from './next-button.svelte';
  import SetupState from './setup-state.svelte';

  const { begin, link }: { begin: () => AcceptFlow; link: Link } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard';
  const formId = $props.id();

  const flow = untrack(() => begin());
  let heading = $state<HTMLElement>();

  // A server that lets everybody in has nothing to approve.
  const letsIn = $derived(flow.asksFirst === false);
  const open = $derived(flow.step === 'approve' && letsIn);

  const move = (act: () => void | Promise<void>): Promise<void> =>
    moveStep({ step: () => flow.step, heading: () => heading }, act);
  const next = (): void => {
    void move(() => flow.next());
  };

  // A reload comes back to the step it left, after the same check.
  onMount(() => {
    void move(() => flow.resume());
  });
  $effect(() => {
    flow.keep();
  });

  // The server finishes an operation that runs. Only the check is dropped.
  onDestroy(() => {
    flow.close();
  });
</script>

{#snippet leading()}
  <Button
    variant="ghost"
    onclick={() =>
      void move(() => {
        flow.change();
      })}
  >
    {t(`${KEY}.change`)}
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
  {:else if flow.step === 'check'}
    <NextButton
      setup={flow.setup}
      label={t(`${KEY}.accept.finish.label`)}
      onnext={next}
    />
  {:else if flow.step === 'connect'}
    <NextButton setup={flow.setup} label={t(`${KEY}.next`)} onnext={next} />
  {:else}
    <Button variant={flow.waiting.length > 0 ? 'secondary' : 'default'}>
      {#snippet child({ props })}
        <a {...props} href={PATHS.fractal}>{t(`${KEY}.done`)}</a>
      {/snippet}
    </Button>
  {/if}
{/snippet}

<StepWizard
  label={t(`${KEY}.accept.steps.label`)}
  steps={ACCEPT_STEPS.map((id) => {
    const key = `${KEY}.accept.step.${id}${id === 'approve' && letsIn ? '.open' : ''}`;

    return { id, label: t(key), description: t(`${key}.caption`) };
  })}
  current={flow.step}
  title={t(`${KEY}.accept.${flow.step}.title${open ? '.open' : ''}`)}
  lead={flow.setup.unanswered
    ? undefined
    : t(`${KEY}.accept.${flow.step}.lead${open ? '.open' : ''}`)}
  bind:heading
  onback={flow.step === 'check' || flow.step === 'approve'
    ? () =>
        void move(() => {
          flow.back();
        })
    : undefined}
  backDisabled={flow.setup.running}
  leading={flow.step === 'connect' ? leading : undefined}
  {actions}
>
  {#if flow.step === 'server'}
    <!-- The server checks what was entered when the check began. -->
    <form
      id={formId}
      class="flex flex-col gap-4"
      inert={flow.setup.busy}
      onsubmit={(event: SubmitEvent) => {
        event.preventDefault();
        next();
      }}
    >
      <AcceptServer {flow} />
    </form>
  {:else if flow.step === 'check'}
    <AcceptCheck {flow} />
  {:else if flow.step === 'connect'}
    <AcceptConnect {flow} />
  {:else}
    <AcceptApprove {flow} {link} {heading} />
  {/if}
  {#if flow.step === 'server' || flow.step === 'check'}
    <SetupState
      setup={flow.setup}
      checking={t(`${KEY}.accept.checking`)}
      running={t(`${KEY}.accept.running`)}
      marks={flow.step === 'server' ? ['address'] : []}
    />
  {/if}
</StepWizard>
