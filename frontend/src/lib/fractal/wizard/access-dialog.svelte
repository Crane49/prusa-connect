<!--
  Changes what the server above may do with the printers of this one
  (ADR-20261222-ayn rule 20, ADR-20261222-34r rules 30 and 35).
-->
<script lang="ts">
  import type { Fleet } from '@prusa/connect-ui/data';
  import { formatList, translateFor } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    ConfirmDialog,
    toast,
  } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import AccessChoice from './access-choice.svelte';
  import type { AccessFlow } from './access-flow.svelte';
  import { aboveNameOf } from './names';
  import SetupState from './setup-state.svelte';

  const {
    flow,
    fleet,
    onclose,
  }: {
    flow: AccessFlow;
    fleet: Pick<Fleet, 'devices' | 'loaded' | 'error' | 'load'>;
    onclose: () => void;
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard.changeAccess';

  const access = $derived(flow.draft.access);
  const question = $derived(
    t('app.fractal.network.wizard.access.question', {
      above: aboveNameOf(flow.setup.link),
    }),
  );

  // A choice of all printers switches on only those no earlier choice did
  // (ADR-20261222-34r rule 30).
  const switched = $derived(
    access === 'all' && flow.before !== 'view' ? 'kept' : 'again',
  );

  const save = async (): Promise<void> => {
    if (!(await flow.save())) return;
    toast.success(t(`${KEY}.done`));
    onclose();
  };
</script>

<ConfirmDialog
  bind:open={() => true, () => undefined}
  onOpenChange={(open: boolean) => {
    if (open || flow.setup.running) return;
    flow.setup.dismiss();
    onclose();
  }}
  variant="confirm"
  title={question}
  description={t(`${KEY}.note`)}
  confirmLabel={t(`${KEY}.confirm`)}
  confirmDisabled={!flow.canSave}
  onConfirm={() => void save()}
>
  <!-- The server checks what was chosen when the check began. -->
  <div class="flex flex-col gap-4" inert={flow.setup.busy}>
    <AccessChoice {flow} {fleet} {question} />
  </div>
  {#if access !== 'view'}
    <p class="text-sm">{t(`${KEY}.${switched}`)}</p>
    {#if !flow.connected}
      <Alert variant="info">
        <AlertDescription>{t(`${KEY}.later`)}</AlertDescription>
      </Alert>
    {/if}
  {/if}
  {#if flow.resets.length > 0}
    <Alert variant="warning">
      <AlertTitle>{t('app.fractal.network.wizard.resets.title')}</AlertTitle>
      <AlertDescription>
        {t(`${KEY}.resets.note`, {
          settings: formatList(flow.resets, 'conjunction'),
        })}
      </AlertDescription>
    </Alert>
  {/if}
  <SetupState
    setup={flow.setup}
    checking={t(`${KEY}.checking`)}
    running={t(`${KEY}.running`)}
  />
</ConfirmDialog>
