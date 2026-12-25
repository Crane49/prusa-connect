<!--
  How the connection is encrypted (ADR-20261222-34r rule 19). The section is
  closed and says what is chosen, because the certificates the servers create
  themselves suit almost everyone.
-->
<script lang="ts">
  import type { LinkSetup } from '@prusa/connect-ui/data';
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    AlertTitle,
    Checkbox,
    ChoiceCards,
    Collapsible,
    CollapsibleContent,
    CollapsibleTrigger,
    Field,
    Input,
    Label,
  } from '@prusa/connect-ui/primitives';
  import { untrack } from 'svelte';

  import { APP_NAMESPACE } from '../../i18n';
  import type { EncryptionChoice, EncryptionDraft } from './encryption';
  import EncryptionChange from './encryption-change.svelte';
  import { refusedFieldOf } from './setup-fault';

  const {
    flow,
  }: {
    flow: {
      readonly draft: { readonly encryption: EncryptionDraft };
      readonly setup: LinkSetup;
    };
  } = $props();

  const t = translateFor(APP_NAMESPACE);
  const KEY = 'app.fractal.network.wizard.encryption';

  const draft = $derived(flow.draft.encryption);

  const CHOICES = [
    'auto',
    'files',
    'off',
  ] as const satisfies readonly EncryptionChoice[];
  const FILES = [
    { id: 'certificate', example: '/etc/prusa/link.crt' },
    { id: 'key', example: '/etc/prusa/link.key' },
    { id: 'authority', example: '/etc/prusa/ca.crt' },
  ] as const;

  let open = $state(
    untrack(() => draft.choice === 'files' || draft.choice === 'off'),
  );

  const choose = (choice: EncryptionChoice): void => {
    draft.choice = choice;
    // Agreeing once is not agreeing the next time the choice comes back.
    draft.cleartextAccepted = false;
    flow.setup.dismiss();
  };
</script>

<Collapsible bind:open>
  <CollapsibleTrigger variant="row">
    <span class="flex min-w-0 flex-wrap gap-x-2">
      {t(`${KEY}.title`)}
      <span class="font-normal text-muted-foreground">
        {t(`${KEY}.${draft.choice}`)}
      </span>
    </span>
  </CollapsibleTrigger>
  <CollapsibleContent>
    <div class="flex flex-col gap-4 pt-3">
      <ChoiceCards
        label={t(`${KEY}.title`)}
        value={draft.choice}
        options={CHOICES.map((value) => ({
          value,
          title: t(`${KEY}.${value}`),
          note: t(`${KEY}.${value}.note`),
          badge: value === draft.current ? t(`${KEY}.current`) : undefined,
        }))}
        onchange={choose}
      />
      {#if draft.current !== undefined && draft.choice !== draft.current}
        <EncryptionChange />
      {/if}

      {#if draft.choice === 'files'}
        {#if draft.current === 'files'}
          <p class="text-sm">{t(`${KEY}.files.current`)}</p>
        {/if}
        {#each FILES as file (file.id)}
          <Field
            label={t(`${KEY}.files.${file.id}`)}
            error={refusedFieldOf(flow.setup.fault) === `tls_files.${file.id}`
              ? t(`${KEY}.files.fault`)
              : ''}
            control={Input}
            controlProps={{
              value: draft[file.id],
              autocomplete: 'off',
              spellcheck: false,
              placeholder: file.example,
              oninput: (event: Event & { currentTarget: HTMLInputElement }) => {
                draft[file.id] = event.currentTarget.value;
                flow.setup.dismiss();
              },
            }}
          />
        {/each}
      {:else if draft.choice === 'off'}
        <Alert variant="warning">
          <AlertTitle>{t(`${KEY}.off.risk.title`)}</AlertTitle>
          <AlertDescription>{t(`${KEY}.off.risk`)}</AlertDescription>
        </Alert>
        {#if draft.current !== 'off'}
          <Label variant="option">
            <Checkbox bind:checked={draft.cleartextAccepted} />
            {t(`${KEY}.off.accept.label`)}
          </Label>
        {/if}
      {/if}
    </div>
  </CollapsibleContent>
</Collapsible>
