<!-- Where this server joins and under which name (ADR-20261222-ayn rule 26). -->
<script lang="ts">
  import { translateFor } from '@prusa/connect-ui/i18n';
  import {
    Alert,
    AlertDescription,
    Field,
    Input,
  } from '@prusa/connect-ui/primitives';

  import { APP_NAMESPACE } from '../../i18n';
  import EncryptionFields from './encryption-fields.svelte';
  import type { JoinFlow } from './join-flow.svelte';
  import PortFields from './port-fields.svelte';
  import { nameFaultOf } from './server-name';
  import { refusedFieldOf } from './setup-fault';

  const { flow }: { flow: JoinFlow } = $props();

  const t = translateFor(APP_NAMESPACE);
  const WIZARD = 'app.fractal.network.wizard';
  const KEY = `${WIZARD}.join`;

  const FIELDS = ['address', 'name'] as const;

  const place = $derived(
    flow.link?.procedure?.step === 'connected'
      ? flow.link.node_path
      : undefined,
  );
  const refused = $derived(refusedFieldOf(flow.setup.fault));
  const errorOf = (field: (typeof FIELDS)[number]): string => {
    if (field === refused) return t(`${KEY}.${field}.fault`);
    const name = flow.draft.name.trim();
    const fault = nameFaultOf(name);

    return field === 'address' || name === '' || fault === undefined
      ? ''
      : t(`${KEY}.name.${fault}`);
  };
</script>

{#if place !== undefined}
  <Alert variant="info">
    <AlertDescription>{t(`${KEY}.moves`, { place })}</AlertDescription>
  </Alert>
{/if}
{#each FIELDS as field (field)}
  <Field
    label={t(`${KEY}.${field}`)}
    description={t(`${KEY}.${field}.note`)}
    error={errorOf(field)}
    control={Input}
    controlProps={{
      'data-field': field,
      value: flow.draft[field],
      autocomplete: 'off',
      spellcheck: false,
      placeholder: field === 'address' ? 'hq.example.com' : 'brno',
      oninput: (event: Event & { currentTarget: HTMLInputElement }) => {
        flow.draft[field] = event.currentTarget.value;
        flow.setup.dismiss();
      },
    }}
  />
{/each}
{#if flow.asksPorts}
  <PortFields {flow} />
{/if}
<EncryptionFields {flow} />
{#if flow.installs}
  <p class="text-sm text-muted-foreground">{t(`${WIZARD}.installs`)}</p>
{/if}
